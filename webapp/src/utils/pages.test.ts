import { describe, expect, it } from 'vitest';
import type { FramePage, PageLayout, Widget } from '../api';
import {
  defaultSettings,
  fitToLayout,
  missingSettings,
  moveItem,
  pageHasPhoto,
  pageLayoutsFor,
  schedulePage,
  schedulePageItems,
  standardAsPage,
  widgetsFor,
} from './pages';

const dashboard: PageLayout = {
  id: 'dashboard',
  photo: false,
  zones: ['start', 'end', 'cards'],
  sizes: { start: 'strip', end: 'strip', cards: 'card' },
};
const overlay: PageLayout = {
  id: 'photo_overlay',
  photo: true,
  zones: ['start', 'end'],
  sizes: { start: 'overlay', end: 'overlay' },
};
const panel: PageLayout = {
  id: 'side_panel',
  photo: true,
  zones: ['start', 'body'],
  sizes: { start: 'panel', body: 'panel' },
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
const item = (id: string, zone: string, size = '') => ({
  zone,
  widget: id,
  size,
  settings: {},
});

describe('pages', () => {
  it('offers the layouts for how the frame hangs, and the one it has', () => {
    const values = (...args: Parameters<typeof pageLayoutsFor>) =>
      pageLayoutsFor(...args).map((o) => o.value);
    expect(values('portrait')).toEqual([
      'dashboard',
      'photo_overlay',
      'photo_info',
    ]);
    expect(values('portrait', 'side_panel')).toContain('side_panel');
  });

  it('offers the widgets made for a zone', () => {
    const ids = (l: PageLayout, zone: string) =>
      widgetsFor(widgets, l, zone).map((w) => w.id);
    expect(ids(dashboard, 'start')).toEqual(['date']);
    expect(ids(dashboard, 'cards')).toEqual(['date', 'chart']);
  });

  it('moves the widgets to where they fit on another layout', () => {
    const items = [item('date', 'start'), item('chart', 'cards', 'wide')];
    expect(fitToLayout(items, panel, widgets)).toEqual({
      items: [item('date', 'start'), item('chart', 'body')],
      lost: [],
    });
    expect(fitToLayout(items, overlay, widgets)).toEqual({
      items: [item('date', 'start')],
      lost: [items[1]],
    });
    expect(fitToLayout(items, dashboard, widgets).items).toEqual(items);
  });

  it('moves a widget past those of other zones', () => {
    const items = [item('a', 'cards'), item('b', 'start'), item('c', 'cards')];
    const ids = (list: { widget: string }[]) => list.map((i) => i.widget);
    expect(ids(moveItem(items, 0, 1))).toEqual(['c', 'b', 'a']);
    expect(ids(moveItem(items, 1, 1))).toEqual(['a', 'b', 'c']);
    expect(ids(moveItem(items, 0, -1))).toEqual(['a', 'b', 'c']);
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

  it("gives a schedule the frame's page unless it has its own", () => {
    const pages = [
      { id: 3, name: 'Morning', layout: 'dashboard', items: [] },
      { id: 4, name: 'Evening', layout: 'side_panel', items: [] },
    ] as FramePage[];
    expect(schedulePage(pages, null, 3)?.name).toBe('Morning');
    expect(schedulePage(pages, 4, 3)?.name).toBe('Evening');
    // 0 is the standard one, whatever the frame's is
    expect(schedulePage(pages, 0, 3)).toBeUndefined();
    expect(schedulePage(pages, null, null)).toBeUndefined();
    expect(schedulePageItems(pages, 3)).toEqual([
      { title: 'As the frame (Morning)', value: null },
      { title: 'Standard photo page', value: 0 },
      { title: 'Morning', value: 3 },
      { title: 'Evening', value: 4 },
    ]);
    expect(pageHasPhoto(undefined)).toBe(true);
    expect(pageHasPhoto(pages[0])).toBe(false);
  });

  it('makes a page of the standard one, with what is on it', () => {
    const device = {
      layout: 'side_panel',
      date_format: '02.01.2006',
      show_date: true,
      show_weather: true,
      weather_lat: 25,
      weather_lon: 121,
      show_calendar: true,
      calendar_id: 'team@x',
      calendar_connection_id: 8,
      max_calendar_events: 3,
    };
    const zones = (layout: string) =>
      standardAsPage({ ...device, layout, show_photo_date: true }).items.map(
        (i) => [i.widget, i.zone]
      );
    expect(standardAsPage(device)).toEqual({
      name: 'Photo',
      layout: 'side_panel',
      items: [
        {
          zone: 'start',
          widget: 'core/date',
          settings: { format: '02.01.2006' },
        },
        {
          zone: 'start',
          widget: 'core/weather',
          settings: { place: { lat: 25, lon: 121 } },
        },
        {
          zone: 'body',
          widget: 'core/calendar',
          settings: { calendar: { id: 'team@x', connection_id: 8 }, max: 3 },
        },
      ],
    });
    expect(zones('photo_info').slice(1)).toEqual([
      ['core/photo-date', 'start'],
      ['core/weather', 'end'],
      ['core/calendar', 'body'],
    ]);
    // An overlay has nothing below its heading
    expect(zones('')).toEqual([
      ['core/date', 'start'],
      ['core/photo-date', 'start'],
      ['core/weather', 'end'],
      ['core/calendar', 'start'],
    ]);
    expect(standardAsPage({}).items).toEqual([]);
    // No place yet, and more events than a page can have
    const old = {
      show_weather: true,
      show_calendar: true,
      max_calendar_events: 25,
    };
    const [weather, calendar] = standardAsPage(old).items;
    expect(weather!.settings).toEqual({});
    expect(calendar!.settings.max).toBe(10);
  });
});
