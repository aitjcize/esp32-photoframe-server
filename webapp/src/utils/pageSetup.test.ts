import { describe, expect, it } from 'vitest';
import type {
  Page,
  PageItem,
  PageLayout,
  PageSetup,
  Spots,
  Widget,
} from '../api';
import {
  NO_WIDGET,
  firstSpots,
  knownPlace,
  onPage,
  settingsFor,
  setupsOf,
  spotWith,
  stillThere,
  unfinishedOn,
} from './pageSetup';
import { PHOTO } from './pages';

const layouts: PageLayout[] = [
  {
    id: 'side_panel',
    photo: true,
    zones: ['photo', 'start', 'body'],
    sizes: { photo: 'photo', start: 'panel', body: 'panel' },
  },
  {
    id: 'dashboard',
    photo: false,
    zones: ['cards'],
    sizes: { cards: 'card' },
  },
];
const widget = (id: string, sizes: string[], ...settings: any[]): Widget => ({
  id,
  name: id,
  description: '',
  sizes,
  settings: settings.map((s) => ({ label: s.key, ...s })),
});
const widgets = [
  widget(PHOTO, ['photo', 'card'], {
    key: 'photos',
    type: 'photos',
    required: true,
  }),
  widget('date', ['panel', 'card'], { key: 'format', type: 'date_format' }),
  widget('weather', ['panel', 'card'], {
    key: 'place',
    type: 'place',
    required: true,
  }),
  widget(
    'calendar',
    ['panel', 'card'],
    { key: 'calendar', type: 'calendar' },
    { key: 'max', type: 'number', default: 4 }
  ),
  widget('value', ['card', 'panel'], {
    key: 'entity',
    type: 'ha_entity',
    required: true,
  }),
  widget('camera', ['card']),
];
const item = (
  id: string,
  zone: string,
  of: string,
  settings = {}
): PageItem => ({
  id,
  zone,
  widget: of,
  settings,
});
const page: Page = {
  id: 1,
  name: 'Day',
  layout: 'side_panel',
  items: [
    item('p', 'photo', PHOTO),
    item('d', 'start', 'date', { format: '2006' }),
    item('w', 'start', 'weather'),
    item('c', 'body', 'calendar', { max: 2 }),
    item('v', 'body', 'value'),
  ],
};
const shown = (spots: Spots) =>
  onPage(page, spots, widgets, layouts).map((i) => [
    i.id,
    i.widget,
    i.settings,
  ]);

describe('a page as a frame has it', () => {
  it('has the settings of the frame over those of the page', () => {
    expect(
      shown({
        d: { settings: { format: '' } },
        w: { widget: NO_WIDGET },
        c: { settings: { calendar: { id: 'x' } } },
        v: { widget: 'date', settings: { format: '01' } },
        gone: { widget: 'date' },
      })
    ).toEqual([
      ['p', PHOTO, {}],
      ['d', 'date', { format: '' }],
      ['c', 'calendar', { max: 2, calendar: { id: 'x' } }],
      ['v', 'date', { format: '01' }],
    ]);
  });

  it("keeps the page's widget where another doesn't suit", () => {
    expect(
      shown({ p: { widget: NO_WIDGET }, d: { widget: 'camera' } }).slice(0, 2)
    ).toEqual([
      ['p', PHOTO, {}],
      ['d', 'date', { format: '2006' }],
    ]);
  });

  it('keeps what a frame has for what is still on a page', () => {
    const at = (id: string, widget: string, open = false) =>
      ({ id, zone: 'cards', widget, open }) as PageItem;
    const own = { settings: { entity: 'sensor.a' } };
    const off = { widget: NO_WIDGET };
    const put = { widget: 'core/ha-todo' };
    const was = [at('a', 'x'), at('b', 'x'), at('c', 'x')];
    const now = [at('a', 'x'), at('b', 'y'), at('c', 'y')];
    for (const id of ['d', 'e']) {
      was.push(at(id, 'x', true));
      now.push(at(id, 'y', true));
    }
    const kept = stillThere(
      { a: own, b: own, c: off, d: off, e: put, f: own },
      was,
      now
    );
    expect(Object.keys(kept)).toEqual(['a', 'd', 'e', 'f']);
  });

  it('stores only what differs from the page', () => {
    const [, date] = page.items;
    expect(spotWith(date, 'date', { format: '2006' })).toEqual({
      settings: {},
    });
    expect(spotWith(date, 'date', { format: '' })).toEqual({
      settings: { format: '' },
    });
    expect(spotWith(date, 'value', { entity: 'a' })).toEqual({
      widget: 'value',
      settings: { entity: 'a' },
    });
  });

  it('starts with what is known of the frame', () => {
    const photos = { source: 'immich', album_ids: [7] };
    const place = { lat: 1, lon: 2 };
    const calendar = { id: '', connection_id: 8 };
    expect(firstSpots(page, widgets, { photos, place, calendar })).toEqual({
      p: { settings: { photos } },
      w: { settings: { place } },
      c: { settings: { calendar } },
    });
    const none = firstSpots(page, widgets, {});
    expect(none).toEqual({
      p: { settings: { photos: { source: 'gallery' } } },
      w: { widget: NO_WIDGET },
      c: { widget: NO_WIDGET },
    });
    expect(unfinishedOn(page, none, widgets, layouts).map((i) => i.id)).toEqual(
      ['v']
    );
    // Not the default of 4, for that of the page to still reach the frame
    expect(settingsFor(widgets[3], { calendar })).toEqual({ calendar });
    // Without Home Assistant nothing of it is left to choose
    expect(firstSpots(page, widgets, {}, false)).toEqual({
      ...none,
      v: { widget: NO_WIDGET },
    });
  });

  it('finds the setups of a schedule, and a place for the weather', () => {
    const place = { lat: 1, lon: 2 };
    const setups: PageSetup[] = [
      { schedule_id: '', page_id: 1, spots: { w: { settings: { place } } } },
      { schedule_id: 'aa', page_id: 1, spots: {} },
    ];
    expect(setupsOf(setups, '')).toEqual({ 1: setups[0].spots });
    expect(setupsOf(null, '')).toEqual({});
    expect(knownPlace([{}, { page_setups: setups }])).toEqual(place);
    expect(knownPlace([{ weather_lat: 3, weather_lon: 4 }])).toEqual({
      lat: 3,
      lon: 4,
    });
    expect(knownPlace([{ page_setups: null }])).toBeUndefined();
  });
});
