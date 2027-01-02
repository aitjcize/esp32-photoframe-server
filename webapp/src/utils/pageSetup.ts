// What a frame has on a page: the page says how it looks and what is where, a
// setup which photos, calendar, … are there, or what else is in a place.
import type {
  Page,
  PageItem,
  PageLayout,
  PageSetup,
  PhotoChoice,
  Spot,
  Spots,
  Widget,
  WidgetSetting,
} from '../api';
import {
  MAX_PAGE_PHOTOS,
  PHOTO,
  chosenOf,
  formOf,
  missingSettings,
  needsHome,
  photosOn,
  widgetsFor,
} from './pages';

// The widget of a place left empty
export const NO_WIDGET = 'none';

// The spot for the page's own settings
export const WHOLE_PAGE = '*';

const layoutOf = (page: Page, layouts: PageLayout[]) =>
  layouts.find((l) => l.id === page.layout);

// An item as the frame has it, undefined where it left the place empty. Like
// the server, it has the page's own where the other widget doesn't suit.
export const onSpot = (
  page: Page,
  item: PageItem,
  spot: Spot | undefined,
  widgets: Widget[],
  layouts: PageLayout[]
): PageItem | undefined => {
  const other = spot?.widget && spot.widget !== item.widget && spot.widget;
  if (other && item.zone !== 'photo') {
    if (other === NO_WIDGET) return undefined;
    const layout = layoutOf(page, layouts);
    const suits = layout && widgetsFor(widgets, layout, item.zone);
    if (!suits?.some((w) => w.id === other)) return item;
    return { ...item, widget: other, settings: { ...spot!.settings } };
  }
  return { ...item, settings: { ...item.settings, ...spot?.settings } };
};

export const onPage = (
  page: Page,
  spots: Spots,
  widgets: Widget[],
  layouts: PageLayout[]
): PageItem[] =>
  page.items.flatMap(
    (item) => onSpot(page, item, spots[item.id ?? ''], widgets, layouts) ?? []
  );

// What is chosen for the page as a whole, as the frame has it
export const pageSettings = (
  page: Page,
  spots: Spots,
  layouts: PageLayout[]
): Record<string, any> =>
  chosenOf(formOf(page, layouts), spots[WHOLE_PAGE]?.settings, page.settings);
// The spots with other settings of the page, as far as they differ from it
export const withPageSettings = (
  page: Page,
  spots: Spots,
  layouts: PageLayout[],
  settings: Record<string, any>
): Spots => {
  const { [WHOLE_PAGE]: _, ...others } = spots;
  const own = pageSettings(page, {}, layouts);
  const changed = Object.entries(settings).filter(
    ([key, value]) => value !== own[key]
  );
  return changed.length
    ? { ...others, [WHOLE_PAGE]: { settings: Object.fromEntries(changed) } }
    : others;
};

// The spot for an item that is to have these settings: only what differs from
// the page, so a change of the page still reaches the frame.
export const spotWith = (
  item: PageItem,
  widget: string,
  settings: Record<string, any>
): Spot => {
  if (widget !== item.widget) return { widget, settings };
  const same = (key: string) =>
    JSON.stringify(settings[key] ?? '') ===
    JSON.stringify(item.settings[key] ?? '');
  return {
    settings: Object.fromEntries(
      Object.entries(settings).filter(([key]) => !same(key))
    ),
  };
};

// What a placeholder can have on the frame, with the photos there can be
export const choicesFor = (
  page: Page,
  item: PageItem,
  shown: PageItem[],
  widgets: Widget[],
  layouts: PageLayout[]
): Widget[] => {
  const layout = layoutOf(page, layouts);
  const full =
    photosOn(shown.filter((one) => one.id !== item.id)) >= MAX_PAGE_PHOTOS;
  return layout
    ? widgetsFor(widgets, layout, item.zone).filter(
        (w) => w.id !== PHOTO || !full
      )
    : [];
};

// What is known of a frame, for a page it hasn't shown yet
export interface FrameData {
  photos?: PhotoChoice;
  place?: { lat: number; lon: number; name?: string };
  calendar?: { id: string; connection_id: number };
  // The widgets there were on its photos before there were pages, if any
  had?: string[];
}
const known = (s: WidgetSetting, data: FrameData) => {
  if (s.type === 'photos') return data.photos ?? { source: 'gallery' };
  if (s.type === 'place') return data.place;
  return s.type === 'calendar' ? data.calendar : undefined;
};

// The same of what a frame has on a page, for another page to go on with
export const dataOn = (items: PageItem[], widgets: Widget[]): FrameData => {
  const found: FrameData = {};
  for (const item of items) {
    const widget = widgets.find((w) => w.id === item.widget);
    for (const s of widget?.settings ?? []) {
      const value = item.settings[s.key];
      if (!value || missingSettings({ ...widget!, settings: [s] }, item).length)
        continue;
      if (s.type === 'photos') found.photos ??= value;
      if (s.type === 'place') found.place ??= value;
      if (s.type === 'calendar') found.calendar ??= value;
    }
  }
  return found;
};

// The settings of a widget put on a page for a frame. Without the defaults: the
// server has them, and the page may get others.
export const settingsFor = (
  widget: Widget,
  data: FrameData
): Record<string, any> =>
  Object.fromEntries(
    widget.settings
      .map((s) => [s.key, known(s, data)])
      .filter(([, value]) => value !== undefined)
  );

// A first setup. Weather and events are left out as long as there is no place
// or calendar for them, and what is of Home Assistant without one (home); what
// to show of it is up to the owner.
export const firstSpots = (
  page: Page,
  widgets: Widget[],
  data: FrameData,
  home = true
): Spots =>
  Object.fromEntries(
    page.items.flatMap((item): [string, Spot][] => {
      const widget = widgets.find((w) => w.id === item.widget);
      if (!widget || !item.id) return []; // Also of an empty placeholder
      const off =
        (!home && needsHome(widget)) ||
        widget.settings.some(
          (s) =>
            ['place', 'calendar'].includes(s.type) &&
            known(s, data) === undefined
        );
      if (off) return [[item.id, { widget: NO_WIDGET }]];
      const settings = settingsFor(widget, data);
      return Object.keys(settings).length ? [[item.id, { settings }]] : [];
    })
  );

// A setup of the page that puts widgets on a photo, for photos shown without
// one: as it was there the last time, or else as those photos were.
export const spotsOnPhoto = (
  page: Page,
  last: Spots | undefined,
  widgets: Widget[],
  data: FrameData,
  home = true
): Spots => {
  const first = firstSpots(page, widgets, data, home);
  const spots = { ...first, ...last };
  for (const { id, widget } of page.items) {
    if (!id) continue;
    if (widget === PHOTO) spots[id] = first[id];
    else if (!last && data.had && !data.had.includes(widget))
      spots[id] = { widget: NO_WIDGET };
  }
  return spots;
};

// The items that are still without something they need
export const unfinishedOn = (
  page: Page,
  spots: Spots,
  widgets: Widget[],
  layouts: PageLayout[]
): PageItem[] =>
  onPage(page, spots, widgets, layouts).filter((item) => {
    const widget = widgets.find((w) => w.id === item.widget);
    return !!widget && missingSettings(widget, item).length > 0;
  });

// The setups of a frame ('') or a schedule, by page
export const setupsOf = (
  all: PageSetup[] | null | undefined,
  schedule: string
): Record<number, Spots> =>
  Object.fromEntries(
    (all ?? [])
      .filter((s) => s.schedule_id === schedule)
      .map((s) => [s.page_id, s.spots ?? {}])
  );

// The place and calendar a frame is likely to want: its own from before there
// were pages, or what is on a page already.
export const knownPlace = (
  devices: {
    weather_lat?: number;
    weather_lon?: number;
    page_setups?: PageSetup[] | null;
  }[]
): FrameData['place'] => {
  for (const d of devices) {
    if (d.weather_lat && d.weather_lon) {
      return { lat: d.weather_lat, lon: d.weather_lon };
    }
    for (const setup of d.page_setups ?? []) {
      for (const spot of Object.values(setup.spots ?? {})) {
        const place = spot.settings?.place;
        if (place?.lat && place?.lon) return place;
      }
    }
  }
  return undefined;
};

// What a frame has on a page that was changed: without what it had for widgets
// that others took the place of, as the server does too. What it has in a
// placeholder itself stays.
export const stillThere = (
  spots: Spots,
  was: PageItem[],
  now: PageItem[]
): Spots =>
  Object.fromEntries(
    Object.entries(spots).filter(([id, spot]) => {
      const before = was.find((i) => i.id === id);
      const item = now.find((i) => i.id === id);
      if (!before || !item || before.widget === item.widget) return true;
      return !!spot.widget && (item.open || spot.widget !== NO_WIDGET);
    })
  );
