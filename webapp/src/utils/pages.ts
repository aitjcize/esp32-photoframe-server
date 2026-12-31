// What the page editor does to a page, apart from how it looks.
import type { Device, FramePage, PageItem, PageLayout, Widget } from '../api';
import { ALL_LAYOUT_OPTIONS, MAX_CALENDAR_EVENTS } from './deviceSettings';

// The server's limit on widgets on a page
export const MAX_PAGE_ITEMS = 12;

export const STANDARD_PAGE = 'Standard photo page';

export const pageLayoutsFor = (orientation: string, current?: string) => [
  { title: 'Dashboard', value: 'dashboard' },
  ...ALL_LAYOUT_OPTIONS.filter(
    (o) => o.orientations.includes(orientation) || o.value === current
  ).map(({ title, value }) => ({ title, value })),
];

export const zoneTitle = (layout: string, zone: string) => {
  if (zone === 'cards') return 'Cards';
  if (zone === 'body') return 'Below the heading';
  if (layout === 'side_panel') return 'Heading';
  if (layout === 'photo_overlay') {
    return zone === 'start' ? 'Bottom left' : 'Bottom right';
  }
  return zone === 'start' ? 'Heading, left' : 'Heading, right';
};

export const CARD_SIZES = [
  { title: 'Normal', value: '' },
  { title: 'Wide', value: 'wide' },
  { title: 'Tall', value: 'tall' },
  { title: 'Large', value: 'large' },
];

// The widgets made for the space a zone is
export const widgetsFor = (
  widgets: Widget[],
  layout: PageLayout,
  zone: string
) => widgets.filter((w) => w.sizes.includes(layout.sizes[zone]));

// What a new widget starts with
export const defaultSettings = (widget: Widget) =>
  Object.fromEntries(
    widget.settings
      .filter((s) => s.default !== undefined)
      .map((s) => [s.key, s.default])
  );

const missing = (value: unknown) =>
  value === undefined ||
  value === null ||
  value === '' ||
  (Array.isArray(value) && !value.length);

// The settings a widget can't do without, still to be entered
export const missingSettings = (widget: Widget, item: PageItem) =>
  widget.settings.filter((s) => s.required && missing(item.settings[s.key]));

// The widgets moved to another layout: each to its zone there, or else the
// first one it is made for. lost are those with no such zone.
export const fitToLayout = <T extends PageItem>(
  items: T[],
  layout: PageLayout,
  widgets: Widget[]
): { items: T[]; lost: T[] } => {
  const moved: T[] = [];
  const lost: T[] = [];
  for (const item of items) {
    const sizes = widgets.find((w) => w.id === item.widget)?.sizes ?? [];
    const zone = [item.zone, 'body', 'cards', ...layout.zones].find(
      (z) => layout.zones.includes(z) && sizes.includes(layout.sizes[z])
    );
    if (!zone) lost.push(item);
    else moved.push({ ...item, zone, size: zone === 'cards' ? item.size : '' });
  }
  return { items: moved, lost };
};

// Moves the item at index one place up or down among those of its zone.
export const moveItem = <T extends PageItem>(
  items: T[],
  index: number,
  by: -1 | 1
): T[] => {
  let to = index + by;
  while (items[to] && items[to].zone !== items[index].zone) to += by;
  if (!items[to]) return items;
  const next = [...items];
  [next[index], next[to]] = [next[to], next[index]];
  return next;
};

export const pageHasPhoto = (page?: Pick<FramePage, 'layout'>) =>
  page?.layout !== 'dashboard';

// The pages a schedule can have: null is the frame's, 0 the standard one.
export const schedulePageItems = (
  pages: FramePage[],
  framePage: number | null | undefined
) => [
  {
    title: `As the frame (${pages.find((p) => p.id === framePage)?.name ?? STANDARD_PAGE})`,
    value: null as number | null,
  },
  { title: STANDARD_PAGE, value: 0 },
  ...pages.map((p) => ({ title: p.name, value: p.id })),
];

// The page a schedule shows; undefined for the standard one
export const schedulePage = (
  pages: FramePage[],
  own: number | null | undefined,
  framePage: number | null | undefined
) => pages.find((p) => p.id === (own ?? framePage));

// The standard photo page as a page to edit: ClassicPage on the server.
export const standardAsPage = (device: Partial<Device>) => {
  const layout = ['photo_info', 'side_panel'].includes(device.layout ?? '')
    ? device.layout!
    : 'photo_overlay';
  const items: PageItem[] = [];
  const add = (
    shown: boolean | undefined,
    zone: string,
    widget: string,
    settings: Record<string, any>
  ) => {
    if (shown) items.push({ zone, widget, settings });
  };
  const beside = layout === 'side_panel' ? 'start' : 'end';
  const below = layout === 'photo_overlay' ? 'start' : 'body';
  const date = { format: device.date_format || '' };
  add(device.show_date, 'start', 'core/date', date);
  add(device.show_photo_date, 'start', 'core/photo-date', date);
  add(device.show_weather, beside, 'core/weather', {
    // None yet is for the editor to ask for
    ...(device.weather_lat &&
      device.weather_lon && {
        place: { lat: device.weather_lat, lon: device.weather_lon },
      }),
  });
  add(device.show_calendar, below, 'core/calendar', {
    calendar: {
      id: device.calendar_id || '',
      connection_id: device.calendar_connection_id || 0,
    },
    max: Math.min(device.max_calendar_events || 0, MAX_CALENDAR_EVENTS),
  });
  return { name: 'Photo', layout, items };
};
