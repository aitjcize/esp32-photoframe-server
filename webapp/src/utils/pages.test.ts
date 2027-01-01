import { describe, expect, it } from 'vitest';
import type { Device, PageItem, PageLayout, Widget } from '../api';
import {
  PAGE_TEMPLATES,
  PHOTO,
  addable,
  cardPaint,
  defaultSettings,
  isFaint,
  CARD_COLORS,
  colorsFor,
  grayOf,
  isMixed,
  itemAbout,
  missingSettings,
  lookOf,
  moveItem,
  moveTo,
  templatesWith,
  onPaint,
  panelFor,
  panelsOf,
  tagAt,
  tagFor,
  widgetIcon,
  widgetsFor,
} from './pages';

const dashboard: PageLayout = {
  id: 'dashboard',
  photo: false,
  zones: ['start', 'end', 'cards'],
  sizes: { start: 'strip', end: 'strip', cards: 'card' },
};
const widget = (id: string, sizes: string[]): Widget => ({
  id,
  name: id,
  description: '',
  sizes,
  settings: [],
});
const widgets = [
  widget('date', ['strip', 'overlay', 'panel', 'card']),
  widget('chart', ['panel', 'card']),
];
const all: Widget[] = [
  ...widgets,
  {
    ...widget(PHOTO, ['photo', 'card']),
    settings: [
      { key: 'photos', type: 'photos', label: 'Photos', required: true },
    ],
  },
];
const photo: PageItem = { zone: 'cards', widget: PHOTO, settings: {} };
const item = (id: string, zone: string, size = '') => ({
  zone,
  widget: id,
  size,
  settings: {},
});

describe('pages', () => {
  it('knows what a card looks like', () => {
    expect(cardPaint('blue')).toBe('#2a4db0');
    expect(cardPaint('#8ecae6')).toBe('#8ecae6');
    expect(onPaint('#8ecae6')).toBe('#000000');
    expect(onPaint('#3d004a')).toBe('#ffffff');
    expect(isFaint('#ffffff', '#ffec30')).toBe(true);
    expect(isFaint('#000000', '#ffec30')).toBe(false);
    expect(['blue', 'orange', '#8ecae6'].map((one) => isMixed(one))).toEqual([
      false,
      true,
      true,
    ]);
  });

  it('offers the colors of the panel a page is seen on', () => {
    const values = (type?: string) => colorsFor(type).map((c) => c.value);
    expect(values('spectra6')).toEqual(CARD_COLORS.map((c) => c.value));
    expect(values()).toEqual(values('spectra6'));
    expect(values('bwry')).toEqual(['white', 'black', 'red', 'yellow']);
    expect(values('gc16')).toHaveLength(7);
    expect(values('gc4')).toEqual(['white', '#868686', '#383838', 'black']);
    expect(values('bw')).toEqual(['white', 'black']);
    expect(isMixed('#868686', 'gc4')).toBe(false);
    expect(isMixed('#b2b2b2', 'gc4')).toBe(true);
    expect(isMixed('#b2b2b2', 'gc16')).toBe(false);
    expect(isMixed('#868686', 'bw')).toBe(true);
    expect(isMixed('black', 'bw')).toBe(false);
    expect(isMixed('blue', 'bwry')).toBe(true);
    expect(grayOf('#e8954a')).toBe(161);
  });

  it('offers the widgets made for a zone', () => {
    const ids = (l: PageLayout, zone: string) =>
      widgetsFor(widgets, l, zone).map((w) => w.id);
    expect(ids(dashboard, 'start')).toEqual(['date']);
    expect(ids(dashboard, 'cards')).toEqual(['date', 'chart']);
  });

  it('moves a widget past those of other zones', () => {
    const items = [item('a', 'cards'), item('b', 'start'), item('c', 'cards')];
    const ids = (list: { widget: string }[]) => list.map((i) => i.widget);
    expect(ids(moveItem(items, 0, 1))).toEqual(['c', 'b', 'a']);
    expect(ids(moveItem(items, 1, 1))).toEqual(['a', 'b', 'c']);
    expect(ids(moveItem(items, 0, -1))).toEqual(['a', 'b', 'c']);
  });

  it('starts a page only with widgets there are', () => {
    const widget = (id: string) =>
      ({ id: `core/${id}`, sizes: [], settings: [] }) as any;
    const day = (...ids: string[]) =>
      templatesWith(ids.map(widget))[0]!.items!.map((i) => i.widget);
    expect(day('photo', 'date', 'ha-chart')).toEqual([
      'core/photo',
      'core/date',
      'core/ha-chart',
    ]);
    expect(day('photo', 'date')).toEqual(['core/photo', 'core/date']);
    expect(templatesWith([]).find((t) => t.html)!.items).toBeUndefined();
    // There is less room for events than on a whole card
    const events = (title: string) =>
      templatesWith([widget('calendar')]).find((t) => t.title === title)!
        .items![0]!.settings;
    expect(events('Photo with info overlay')).toEqual({ max: 3 });
    expect(events('Day at a glance')).toEqual({ max: 3 });
    expect(events('Photo with info panel')).toEqual({});
  });

  it('moves an item to where another of its zone is', () => {
    const card = (id: string, zone = 'cards') => ({
      id,
      zone,
      widget: 'core/date',
      settings: {},
    });
    const items = [card('a'), card('b'), card('c'), card('x', 'start')];
    const ids = (from: number, to: number) =>
      moveTo(items, from, to)
        .map((i) => i.id)
        .join('');
    expect(ids(0, 2)).toBe('bcax');
    expect(ids(2, 0)).toBe('cabx');
    expect(ids(1, 1)).toBe('abcx');
    expect(ids(0, 3)).toBe('abcx');
    expect(ids(0, 9)).toBe('abcx');
  });

  it('starts a widget on its defaults and tells what it still needs', () => {
    const chart: Widget = {
      ...widgets[1],
      settings: [
        { key: 'entity', type: 'ha_entity', label: 'Entity', required: true },
        { key: 'hours', type: 'number', label: 'Hours', default: 24 },
        { key: 'on', type: 'switch', label: 'On', default: false },
      ],
    };
    const settings = defaultSettings(chart);
    expect(settings).toEqual({ hours: 24, on: false });
    const missing = (entity: unknown) =>
      missingSettings(chart, {
        ...item('chart', 'cards'),
        settings: { entity },
      }).map((s) => s.key);
    for (const none of [undefined, null, '', []]) {
      expect(missing(none)).toEqual(['entity']);
    }
    expect(missing('sensor.a')).toEqual([]);
  });

  it('has the settings for the space a widget is in', () => {
    const on = (size: string) =>
      lookOf(
        {
          ...all[2],
          settings: [
            { key: 'entity', type: 'ha_entity', label: 'Entity' },
            { key: 'title', type: 'text', label: 'Title' },
            { key: 'taken', type: 'switch', label: 'Taken', sizes: ['card'] },
          ],
        },
        size
      ).settings.map((s) => s.key);
    expect(on('card')).toEqual(['title', 'taken']);
    expect(on('photo')).toEqual(['title']);
  });

  it('has the picture a widget names, whoever made it', () => {
    const of = (icon?: string) =>
      widgetIcon({ ...all[2], id: 'ada/one', icon } as Widget);
    expect(of('gauge')).toBe('mdi-gauge');
    expect(of('moon')).toBe('mdi-puzzle');
    expect(of()).toBe('mdi-puzzle');
    expect(widgetIcon()).toBe('mdi-puzzle');
  });

  it('offers widgets up to the limits of a page', () => {
    const ids = (items: PageItem[]) =>
      addable(all, dashboard, items).map(({ widget, zone }) => [
        widget.id,
        zone,
      ]);
    expect(ids([])).toEqual([
      ['date', 'cards'],
      ['chart', 'cards'],
      [PHOTO, 'cards'],
    ]);
    expect(ids(Array(4).fill(photo))).toHaveLength(2);
    expect(ids(Array(12).fill(item('date', 'cards')))).toEqual([]);
  });

  it('says what an item shows', () => {
    const about = (settings: object, widget?: Widget) =>
      itemAbout({ ...item('x', 'cards'), settings }, widget);
    expect(about({ title: 'Attic', entity: 'sensor.a' })).toBe('Attic');
    expect(about({ entities: ['sensor.a', 'sensor.b'] })).toBe(
      'sensor.a, sensor.b'
    );
    expect(about({ photos: { source: 'gallery' } }, all[2])).toBe('Gallery');
    expect(about({})).toBeUndefined();
  });

  it('knows when photos lack a prompt or an address', () => {
    const lacks = (photos: object | undefined) =>
      missingSettings(all[2], { ...photo, settings: { photos } }).length > 0;
    expect(lacks(undefined)).toBe(true);
    expect(lacks({ source: 'gallery' })).toBe(false);
    expect(lacks({ source: 'ai_generation', ai_prompt: ' ' })).toBe(true);
    expect(lacks({ source: 'ai_generation', ai_prompt: 'A fox' })).toBe(false);
    expect(lacks({ source: 'url_proxy', image_urls: [] })).toBe(true);
    expect(lacks({ source: 'url_proxy', image_urls: ['http://a/b'] })).toBe(
      false
    );
  });

  it('looks at a page on a frame that shows it', () => {
    const frames = [
      { id: 1, name: 'Hall', width: 800, height: 480 },
      { id: 2, name: 'New' },
      { id: 3, name: 'Study', width: 480, height: 800 },
    ] as Device[];
    const panels = panelsOf(frames);
    expect(panels.map((p) => p.title)).toEqual([
      'Hall',
      'Study',
      'Any landscape frame',
      'Any portrait frame',
    ]);
    expect(panelFor(panels, [{ id: 3 }]).title).toBe('Study');
    expect(panelFor(panels, [{ id: 2 }]).title).toBe('Hall');
    expect(panelFor(panelsOf([])).title).toBe('Any landscape frame');
  });
});

describe('widgets in HTML', () => {
  const widget = (id: string, ...sizes: string[]) =>
    ({ id, name: id, description: '', sizes, settings: [] }) as Widget;

  it('writes the tag of a widget in the form it has', () => {
    expect(tagFor(widget('core/date', 'strip', 'card'))).toBe(
      '<widget type="core/date"></widget>'
    );
    expect(tagFor(widget('core/photo-date', 'overlay'))).toBe(
      '<widget type="core/photo-date" form="overlay"></widget>'
    );
    expect(tagFor()).toMatch(/^<placeholder label=".+"><\/placeholder>$/);
  });

  it('finds the nth of them, not those that only look like one', () => {
    const html = `<style>/* <widget> */</style>
<!-- <placeholder> --><widgets></widgets>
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

  it('starts from HTML with a placeholder', () => {
    const own = PAGE_TEMPLATES.find((t) => t.html)!;
    expect(own.items).toBeUndefined();
    expect(own.html).toContain('<placeholder ');
  });
});
