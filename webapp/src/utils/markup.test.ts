import { describe, expect, it } from 'vitest';
import type { Widget } from '../api';
import { placesIn, settingsIn, tagAt, withDefaults, withPlace } from './markup';

const setting = (key: string, type: string, more: object = {}) => ({
  key,
  type,
  label: key,
  ...more,
});
const widgets = [
  {
    id: 'core/date',
    name: 'Date',
    description: '',
    sizes: ['card', 'overlay'],
    settings: [setting('format', 'date_format')],
  },
  {
    id: 'core/chart',
    name: 'Chart',
    description: '',
    sizes: ['card'],
    settings: [
      setting('title', 'text'),
      setting('hours', 'number', { default: 24 }),
      setting('large', 'switch'),
      setting('dots', 'switch', { default: true }),
      setting('entity', 'ha_entity'),
    ],
  },
] as Widget[];

describe('what is in the HTML of a page', () => {
  it('finds the nth widget, not those that only look like one', () => {
    const html = `<style>/* <widget> */</style><title><widget></title>
<!-- <placeholder> --><widgets></widgets><widget-slot></widget-slot>
<setting id="a"></setting>
<widget type="a" title="1 > 0"/><p></p><Placeholder
  id="b"></placeholder>`;
    const text = (n: number) => {
      const at = tagAt(html, n);
      return at && html.slice(...at);
    };
    expect(text(0)).toBe('<widget type="a" title="1 > 0"/>');
    expect(text(1)).toBe('<Placeholder\n  id="b">');
    expect(text(2)).toBeUndefined();
    expect(text(-1)).toBeUndefined();
  });

  it('takes what starts first: a comment, a style or a tag', () => {
    const count = (html: string) => placesIn(html, widgets).length;
    const tag = '<widget type="core/date"></widget>';
    expect(count(`<style>/* <!-- */</style>${tag}<!-- x -->`)).toBe(1);
    expect(count(`<!-- <style> -->${tag}<style></style>`)).toBe(1);
    expect(count(`<p title="<widget>">${tag}</p>`)).toBe(1);
    expect(count(`${tag}<!-- never ended ${tag}`)).toBe(1);
    expect(count(`<!-->${tag}<!--->${tag}<!-- x -->`)).toBe(2);
    expect(count(`<svg><title/></svg>${tag}`)).toBe(0);
    expect(count(`<style media=all/>${tag}</style>${tag}`)).toBe(1);
    expect(count(`<title-bar>${tag}</title-bar><title>${tag}</title>`)).toBe(1);
  });

  it('reads quotes and letters by name as a browser does', () => {
    const html = `<widget type=core/chart title=O'Brien></widget><p don't>
<widget type="core/chart" title="&deg;C &#x27;a&#39; &amp;deg; <!-- <style>"/>`;
    const items = placesIn(html, widgets);
    expect(items.map((i) => i.settings.title)).toEqual([
      "O'Brien",
      `°C 'a' &deg; <!-- <style>`,
    ]);
    const to = withPlace(
      html,
      1,
      { ...items[1]!, settings: { title: '5 > 4 &deg;' } },
      widgets
    );
    expect(to).toContain('title="5 > 4 &amp;deg;"/>');
    expect(placesIn(to, widgets)[1]!.settings.title).toBe('5 > 4 &deg;');
  });

  it('leaves a tag whole when one of its attributes goes', () => {
    const without = (html: string) =>
      withPlace(
        html,
        0,
        { ...placesIn(html, widgets)[0]!, widget: '', color: '', settings: {} },
        widgets
      );
    expect(without('<placeholder type="core/date"label="A">')).toBe(
      '<placeholder label="A">'
    );
    // The last one counts, but all of them go
    expect(
      without(
        '<placeholder type="core/chart" title="a" color="red" title="b" color="blue">'
      )
    ).toBe('<placeholder>');
  });

  it('reads the widgets and placeholders as the server does', () => {
    const html = `<widget id="c" type="core/chart" color="#FFEEDD" text-color='red'
  title="Attic &amp; &quot;Hall&quot;" hours=48 large dots="false" scale="1.5"></widget>
<placeholder id="p" label="Left card" form="overlay" type="core/date" format="2006"/>
<placeholder></placeholder><widget type="ada/gone" x="1"></widget>`;
    const [chart, left, empty, gone] = placesIn(html, widgets);
    expect(chart).toEqual({
      id: 'c',
      zone: 'cards',
      widget: 'core/chart',
      color: '#ffeedd',
      text_color: 'red',
      accent_color: '',
      scale: 1.5,
      settings: {
        title: 'Attic & "Hall"',
        hours: 48,
        large: true,
        dots: false,
      },
      open: false,
      label: '',
    });
    expect(left).toMatchObject({
      zone: 'overlay',
      widget: 'core/date',
      open: true,
      label: 'Left card',
      settings: { format: '2006' },
    });
    expect(empty).toMatchObject({ widget: '', open: true, scale: 1 });
    expect(gone).toMatchObject({ widget: 'ada/gone', settings: {} });
  });

  it('changes only what is different in the tag of one', () => {
    const html = `<!-- <widget type="core/chart"> -->
<Widget   TYPE='core/chart' class="a  b"
  title='Attic' data-x=1 ></Widget>
<widget type="core/chart" title="Attic"/>`;
    const change = (n: number, to: object, from = html) =>
      withPlace(from, n, { ...placesIn(from, widgets)[n]!, ...to }, widgets);
    expect(change(0, {})).toBe(html);
    expect(change(0, { settings: { title: 'A "B" & C' } })).toBe(
      html.replace(`title='Attic'`, 'title="A &quot;B&quot; &amp; C"')
    );
    // Gone with the space before it
    expect(change(0, { settings: {} })).toBe(
      html.replace(`\n  title='Attic'`, '')
    );
    expect(
      change(1, {
        color: 'blue',
        accent_color: 'red',
        scale: 2,
        settings: { title: 'Attic', hours: 12, large: true, dots: false },
      })
    ).toBe(
      html.replace(
        'title="Attic"/>',
        'title="Attic" color="blue" accent-color="red" scale="2" hours="12" large="true" dots="false"/>'
      )
    );
    const back = '<widget type="core/chart" scale="2" large="true"/>';
    expect(change(0, { scale: 1, settings: { large: false } }, back)).toBe(
      '<widget type="core/chart"/>'
    );
    // What is the frame's own can't be in the HTML
    expect(change(1, { settings: { title: 'Attic', entity: 'a.b' } })).toBe(
      html
    );
    expect(change(7, { color: 'red' })).toBe(html);
  });

  it('puts a new attribute on a line of its own where the others are', () => {
    const html = '<widget\n    id="a"\n    type="core/date"\n  ></widget>';
    const [item] = placesIn(html, widgets);
    expect(withPlace(html, 0, { ...item!, color: 'red' }, widgets)).toBe(
      '<widget\n    id="a"\n    type="core/date"\n    color="red"\n  ></widget>'
    );
    const bare = '<placeholder></placeholder>';
    const [open] = placesIn(bare, widgets);
    expect(withPlace(bare, 0, { ...open!, label: 'Left' }, widgets)).toBe(
      '<placeholder label="Left"></placeholder>'
    );
  });

  it('starts a placeholder with another widget, without what the first had', () => {
    const html =
      '<placeholder id="a" type="core/chart" title="Attic" hours="9" color="red"></placeholder>';
    const [item] = placesIn(html, widgets);
    const to = (widget: string) =>
      withPlace(html, 0, { ...item!, widget, settings: {} }, widgets);
    expect(to('core/date')).toBe(
      '<placeholder id="a" type="core/date" color="red"></placeholder>'
    );
    expect(to('')).toBe('<placeholder id="a" color="red"></placeholder>');
  });

  it('has the settings of the page, and what frames start with', () => {
    const html = `<setting id="look" type="choice" label="Look" hint="Of it" options="Light, Dark ,"></setting>
<setting
  id="large"
  type="switch"
  label="Large"
></setting>
<setting id="half"></setting><setting id="x" type="choice" label="X"></setting>`;
    expect(settingsIn(html)).toEqual([
      {
        key: 'look',
        type: 'choice',
        label: 'Look',
        hint: 'Of it',
        options: ['Light', 'Dark'],
        default: 'Light',
      },
      { key: 'large', type: 'switch', label: 'Large', default: false },
    ]);
    expect(withDefaults(html, { look: 'Light', large: false })).toBe(html);
    const to = withDefaults(html, { look: 'Dark', large: true });
    expect(to).toContain('options="Light, Dark ," default="Dark"></setting>');
    expect(to).toContain('  label="Large"\n  default="true"\n></setting>');
    expect(settingsIn(to).map((s) => s.default)).toEqual(['Dark', true]);

    // The last of several IDs counts
    const b = '<setting id="a" id="b" type="switch" label="B">';
    const a = '<setting id="a" type="switch" label="A"';
    expect(withDefaults(`${b}${a}>`, { a: true })).toBe(
      `${b}${a} default="true">`
    );
  });
});
