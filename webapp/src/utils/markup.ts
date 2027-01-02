// What can be changed of a page of HTML without writing any: the attributes of
// its widgets, placeholders and settings. All else stays as it is, to the
// letter: the HTML is the page.
import type { PageItem, Widget, WidgetSetting } from '../api';
import { isOfFrame } from './pages';

type Attr = {
  name: string;
  value: string;
  // The space before it, and where it is in the HTML with that
  lead: string;
  from: number;
  to: number;
};
type Tag = { name: string; from: number; to: number; attrs: Attr[] };
const PLACES = ['widget', 'placeholder'];

// The browser knows all the &names;
const decoded = (raw: string) =>
  raw.includes('&')
    ? new DOMParser()
        .parseFromString(
          `<i title="${raw.replace(/"/g, '&quot;')}">`,
          'text/html'
        )
        .querySelector('i')!.title
    : raw;
const encoded = (text: string) =>
  text.replace(/&/g, '&amp;').replace(/"/g, '&quot;');

// A comment, or the start of a tag
const START = /<!--(?:-?>|[^]*?(?:--!?>|$))|<([a-z][^\s/>]*)/gi;
const ATTR =
  /([\s/]*)([^\s/>=][^\s/>=]*)(?:\s*=\s*("[^"]*"|'[^']*'|[^\s>"'][^\s>]*|))?/y;
// What looks like a tag in these is text, for the server also after a <title/>
const TEXT_ONLY = ['style', 'title', 'textarea'];

const tagsIn = (html: string, names: string[]): Tag[] => {
  const tags: Tag[] = [];
  const starts = new RegExp(START);
  for (let start; (start = starts.exec(html)); ) {
    if (!start[1]) continue;
    const name = start[1].toLowerCase();
    const attrs: Attr[] = [];
    let at = starts.lastIndex;
    for (;;) {
      ATTR.lastIndex = at;
      const attr = ATTR.exec(html);
      if (!attr) break;
      const from = at;
      at = ATTR.lastIndex;
      attrs.push({
        name: attr[2]!.toLowerCase(),
        value: decoded((attr[3] ?? '').replace(/^(["'])([^]*)\1$/, '$2')),
        lead: attr[1]!,
        from,
        to: at,
      });
    }
    let end = html.indexOf('>', at) + 1;
    if (!end) break;
    if (names.includes(name))
      tags.push({ name, from: start.index, to: end, attrs });
    if (TEXT_ONLY.includes(name)) {
      const text = html.slice(end).search(new RegExp(`</${name}[\\s/>]`, 'i'));
      if (text < 0) break;
      end += text;
    }
    starts.lastIndex = end;
  }
  return tags;
};

// Where the nth widget or placeholder is in the HTML, from and to
export const tagAt = (
  html: string,
  n: number
): [number, number] | undefined => {
  const tag = tagsIn(html, PLACES)[n];
  return tag && [tag.from, tag.to];
};

// The HTML with other attributes in its nth tag of those, without the ones that
// are undefined. A new one goes on a line of its own if the last one has that.
const withAttrs = (
  html: string,
  names: string[],
  n: number,
  to: Record<string, string | undefined>
) => {
  for (const [name, value] of Object.entries(to)) {
    const tag = tagsIn(html, names)[n];
    if (!tag) return html;
    // The last counts if there are several
    const now = tag.attrs.filter((a) => a.name === name);
    if (value === undefined) {
      for (const { from, to } of now.reverse()) {
        // What comes next can be without a space of its own
        const space = /[\s/>]/.test(html[to] ?? '') ? '' : ' ';
        html = html.slice(0, from) + space + html.slice(to);
      }
      continue;
    }
    const last = tag.attrs.at(-1);
    const end = last?.to ?? tag.from + 1 + tag.name.length;
    const { from, to: until } = now.at(-1) ?? { from: end, to: end };
    const lead = (now.at(-1) ?? last)?.lead.replace(/\//g, '') || ' ';
    html =
      html.slice(0, from) +
      `${lead}${name}="${encoded(value)}"` +
      html.slice(until);
  }
  return html;
};

const ZONES: Record<string, string> = {
  strip: 'strip',
  panel: 'panel',
  overlay: 'overlay',
};
const valueOf = (s: WidgetSetting, text: string) =>
  s.type === 'number'
    ? Number(text)
    : s.type === 'switch'
      ? text !== 'false'
      : text;

// The widgets and placeholders in the HTML, as the server reads them
export const placesIn = (html: string, widgets: Widget[]): PageItem[] =>
  tagsIn(html, PLACES).map((tag) => {
    const has = new Map(tag.attrs.map((a) => [a.name, a.value]));
    const widget = widgets.find((w) => w.id === has.get('type'));
    return {
      id: has.get('id'),
      zone: ZONES[has.get('form') ?? ''] ?? 'cards',
      widget: has.get('type') ?? '',
      color: has.get('color')?.toLowerCase() ?? '',
      text_color: has.get('text-color')?.toLowerCase() ?? '',
      accent_color: has.get('accent-color')?.toLowerCase() ?? '',
      scale: Number(has.get('scale')) || 1,
      settings: Object.fromEntries(
        (widget?.settings ?? [])
          .filter((s) => has.has(s.key))
          .map((s) => [s.key, valueOf(s, has.get(s.key)!)])
      ),
      open: tag.name === 'placeholder',
      label: has.get('label') ?? '',
    };
  });

// The HTML with its nth widget or placeholder like this
export const withPlace = (
  html: string,
  n: number,
  item: PageItem,
  widgets: Widget[]
) => {
  const was = placesIn(html, widgets)[n];
  if (!was) return html;
  const to: Record<string, string | undefined> = {};
  const differs = (a: unknown, b: unknown) =>
    JSON.stringify(a ?? '') !== JSON.stringify(b ?? '');
  const put = (name: string, now: unknown, before: unknown) => {
    if (differs(now, before)) to[name] = now ? `${now}` : undefined;
  };
  put('type', item.widget, was.widget);
  put('label', item.label, was.label);
  put('color', item.color, was.color);
  put('text-color', item.text_color, was.text_color);
  put('accent-color', item.accent_color, was.accent_color);
  if (differs(item.scale, was.scale)) {
    to.scale = item.scale === 1 ? undefined : `${item.scale}`;
  }
  const settingsOf = (id: string) =>
    widgets.find((w) => w.id === id)?.settings ?? [];
  // Another widget starts without the settings of the one before
  const other = item.widget !== was.widget;
  if (other) {
    for (const s of settingsOf(was.widget)) {
      if (s.key in was.settings) to[s.key] = undefined;
    }
  }
  for (const s of other ? [] : settingsOf(item.widget)) {
    const now = item.settings[s.key];
    if (isOfFrame(s) || !differs(now, was.settings[s.key])) continue;
    const none =
      now === undefined ||
      now === null ||
      now === '' ||
      (now === false && !s.default);
    to[s.key] = none ? undefined : `${now}`;
  }
  return withAttrs(html, PLACES, n, to);
};

// The settings of the page itself, each with what frames start with
export const settingsIn = (html: string): WidgetSetting[] =>
  tagsIn(html, ['setting']).flatMap((tag): WidgetSetting[] => {
    const has = new Map(tag.attrs.map((a) => [a.name, a.value.trim()]));
    const [key, label] = [has.get('id'), has.get('label')];
    const type = has.get('type');
    if (!key || !label) return []; // Still being written
    const more = { key, label, hint: has.get('hint') };
    const start = has.get('default');
    if (type === 'switch') {
      return [{ ...more, type, default: start === 'true' }];
    }
    const options = (has.get('options') ?? '')
      .split(',')
      .map((one) => one.trim())
      .filter(Boolean);
    return type === 'choice' && options.length
      ? [{ ...more, type, options, default: start || options[0] }]
      : [];
  });

// The HTML with these for frames to start with
export const withDefaults = (html: string, values: Record<string, any>) => {
  for (const s of settingsIn(html)) {
    const value = values[s.key];
    if (value === undefined || value === s.default) continue;
    const n = tagsIn(html, ['setting']).findIndex(
      (tag) =>
        tag.attrs
          .filter((a) => a.name === 'id')
          .at(-1)
          ?.value.trim() === s.key
    );
    html = withAttrs(html, ['setting'], n, { default: `${value}` });
  }
  return html;
};

// The line that something wrong with the HTML is in, as the server says it, or 0
export const lineIn = (problem: string) =>
  Number(/^line (\d+):/i.exec(problem)?.[1] ?? 0);
