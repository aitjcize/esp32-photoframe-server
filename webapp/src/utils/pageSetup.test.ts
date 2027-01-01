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
  spotsOnPhoto,
  stillThere,
  unfinishedOn,
  WHOLE_PAGE,
  pageSettings,
} from './pageSetup';
import { PHOTO, newOnPhoto, onPhotoIn } from './pages';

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

describe('widgets on photos shown without any', () => {
  const core = ['core/date', 'core/photo-date', 'core/weather'];
  const known = [widgets[0], ...core.map((id) => widget(id, ['overlay']))];
  known[3].settings = [{ key: 'place', type: 'place', label: 'Place' }];
  const spot = (id: string, zone: string, widget = `core/${id}`): PageItem => ({
    id,
    zone,
    widget,
    settings: {},
  });
  const page: Page = {
    id: 4,
    name: 'Photo with info overlay',
    layout: 'photo_overlay',
    items: [
      spot('p', 'photo', PHOTO),
      spot('date', 'start'),
      spot('photo-date', 'start'),
      spot('weather', 'end'),
    ],
  };
  const photos = { source: 'immich', album_ids: [9] };
  const place = { lat: 1, lon: 2 };

  it('starts with what can be shown', () => {
    expect(spotsOnPhoto(page, undefined, known, { photos, place })).toEqual({
      p: { settings: { photos } },
      weather: { settings: { place } },
    });
  });

  it('starts with what there was on them', () => {
    const had = ['core/date'];
    expect(
      spotsOnPhoto(page, undefined, known, { photos, place, had })
    ).toEqual({
      p: { settings: { photos } },
      'photo-date': { widget: NO_WIDGET },
      weather: { widget: NO_WIDGET },
    });
  });

  it('is as it was on the page before, but for the photos', () => {
    const last = {
      p: { settings: { photos: { source: 'gallery' } } },
      date: { widget: NO_WIDGET },
    };
    expect(
      spotsOnPhoto(page, last, known, { photos, had: ['core/date'] })
    ).toEqual({
      p: { settings: { photos } },
      date: { widget: NO_WIDGET },
      // Of a page that was changed since: there is no place to show it for
      weather: { widget: NO_WIDGET },
    });
  });

  it('finds the page for it, or has one to add', () => {
    const other = { ...page, id: 5, name: 'Mine' };
    const bare = { ...page, id: 6, items: page.items.slice(0, 1) };
    const cards = { ...page, id: 7, layout: 'dashboard' };
    expect(onPhotoIn([cards, bare, other, page])?.id).toBe(4);
    expect(onPhotoIn([cards, bare, other])?.id).toBe(5);
    expect(onPhotoIn([cards, bare])).toBeUndefined();
    const added = newOnPhoto(known);
    expect(added).toMatchObject({
      name: 'Photo with info overlay',
      layout: page.layout,
    });
    expect(added.items?.map((i) => i.widget)).toEqual([PHOTO, ...core]);
  });
});

describe('the settings of a page itself', () => {
  const backdrop = {
    key: 'backdrop',
    type: 'choice',
    label: 'Backdrop',
    options: ['None', 'Light', 'Strong'],
    default: 'Light',
  } as any;
  const over = { ...page, settings: { backdrop: 'Strong' } };
  const known = [{ ...layouts[0]!, id: page.layout, settings: [backdrop] }];

  it('are those of the frame, or else of the page', () => {
    const own = (value: unknown) => ({
      [WHOLE_PAGE]: { settings: { backdrop: value } },
    });
    expect(pageSettings(over, {}, known)).toEqual({ backdrop: 'Strong' });
    expect(pageSettings(over, own('None'), known)).toEqual({
      backdrop: 'None',
    });
    // The page's HTML has other options since
    expect(pageSettings(over, own('Gone'), known)).toEqual({
      backdrop: 'Strong',
    });
    expect(pageSettings({ ...over, layout: 'x' }, own('None'), known)).toEqual(
      {}
    );
    const html = { ...over, layout: 'html', settings: {}, form: [backdrop] };
    expect(pageSettings(html, {}, known)).toEqual({ backdrop: 'Light' });
  });
});
