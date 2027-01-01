// What the Pages tab does to a page, apart from how it looks.
import { isGrayscaleDisplay } from './deviceSettings';
import type {
  Device,
  LayoutSettings,
  Page,
  PageContent,
  PageItem,
  PageLayout,
  PhotoChoice,
  Widget,
  WidgetSetting,
} from '../api';
import { sourceTitle } from './deviceSettings';
import { addressProblem } from './webAddresses';

// The server's limits on widgets, and on photos, on a page
export const MAX_PAGE_ITEMS = 12;
export const MAX_PAGE_PHOTOS = 4;

export const PHOTO = 'core/photo';

// A page of its owner's own HTML
export const HTML_LAYOUT = 'html';

export const zoneTitle = (layout: string, zone: string) => {
  if (zone === 'photo') return 'Photo';
  if (zone === 'cards') return 'Cards';
  if (zone === 'body') return 'Panel, below';
  if (layout === 'side_panel') return 'Panel';
  if (layout === 'photo_overlay') {
    return zone === 'start' ? 'Bottom left' : 'Bottom right';
  }
  if (layout === 'dashboard') {
    return zone === 'start'
      ? 'Above the cards, left'
      : 'Above the cards, right';
  }
  return zone === 'start' ? 'Panel' : 'Panel, right on a portrait frame';
};

export const CARD_SIZES = [
  { title: 'Short', value: 'short' },
  { title: 'Small', value: '' },
  { title: 'Wide', value: 'wide' },
  { title: 'Tall', value: 'tall' },
  { title: 'Large', value: 'large' },
];
export const CARD_COLORS = [
  { title: 'White', value: 'white', paint: '#ffffff' },
  { title: 'Black', value: 'black', paint: '#000000' },
  { title: 'Red', value: 'red', paint: '#b3260e' },
  { title: 'Orange', value: 'orange', paint: '#e8954a' },
  { title: 'Yellow', value: 'yellow', paint: '#ffec30' },
  { title: 'Blue', value: 'blue', paint: '#2a4db0' },
  { title: 'Green', value: 'green', paint: '#3d8a4a' },
];

const named = (...names: string[]) =>
  CARD_COLORS.filter((one) => names.includes(one.value));
export const grayHex = (level: number) =>
  `#${level.toString(16).padStart(2, '0').repeat(3)}`;
const grays = (...levels: number[]) => [
  ...named('white'),
  ...levels.map((level) => ({
    title: `Gray ${Math.round(level / 2.55)}%`,
    value: grayHex(level),
    paint: grayHex(level),
  })),
  ...named('black'),
];
// The converter makes each of these of one shade or ink alone there
const CLEAN: Record<string, typeof CARD_COLORS> = {
  gc16: grays(219, 173, 134, 99, 56),
  gc4: grays(134, 56),
  bw: grays(),
  bwry: named('white', 'black', 'red', 'yellow'),
};
// The colors to offer for what is seen on a panel
export const colorsFor = (displayType?: string | null) =>
  CLEAN[displayType ?? ''] ??
  (isGrayscaleDisplay(displayType) ? CLEAN.gc16! : CARD_COLORS);

// What a card's color looks like: one of those, or any as #rrggbb
export const cardPaint = (color: string) =>
  CARD_COLORS.find((one) => one.value === color)?.paint ?? color;
// How light #rrggbb is in gray, as previews show it
export const grayOf = (paint: string) => {
  const [r, g, b] = [1, 3, 5].map((at) =>
    parseInt(paint.slice(at, at + 2), 16)
  ) as [number, number, number];
  return Math.round(0.2126 * r + 0.7152 * g + 0.0722 * b);
};
// Those a panel makes of dots
export const isMixed = (color: string, displayType?: string | null) => {
  const clean = colorsFor(displayType);
  if (clean === CLEAN.gc16) return false; // All its grays are as good
  return color === 'orange' || !clean.some((one) => one.value === color);
};
// What can be read on it; the server goes by the same
export const onPaint = (paint: string) =>
  lightOf(paint) < 0.18 ? '#ffffff' : '#000000';
const lightOf = (paint: string) => {
  const [r, g, b] = [1, 3, 5].map(
    (at) => (parseInt(paint.slice(at, at + 2), 16) / 255) ** 2.2
  ) as [number, number, number];
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
};
// Whether text in one of these can hardly be read on the other
export const isFaint = (text: string, paint: string) => {
  const [a, b] = [lightOf(text) + 0.05, lightOf(paint) + 0.05];
  return Math.max(a, b) / Math.min(a, b) < 2.5;
};
// What only a card has
export const NO_CARD = {
  size: '',
  color: '',
  text_color: '',
  accent_color: '',
};

// By the names the server lets a widget pick from
export const ICONS: Record<string, string> = {
  bolt: 'mdi-lightning-bolt',
  calendar: 'mdi-calendar-text',
  camera: 'mdi-camera-outline',
  car: 'mdi-car',
  chart: 'mdi-chart-line',
  checklist: 'mdi-format-list-checks',
  clock: 'mdi-clock-outline',
  day: 'mdi-calendar-today',
  gauge: 'mdi-gauge',
  home: 'mdi-home-outline',
  list: 'mdi-format-list-bulleted',
  mail: 'mdi-email-outline',
  money: 'mdi-cash',
  music: 'mdi-music-note',
  news: 'mdi-newspaper',
  person: 'mdi-account-outline',
  picture: 'mdi-image',
  plant: 'mdi-sprout',
  quote: 'mdi-format-quote-close',
  sport: 'mdi-soccer',
  star: 'mdi-star-outline',
  train: 'mdi-train',
  video: 'mdi-cctv',
  water: 'mdi-water-outline',
  weather: 'mdi-weather-partly-cloudy',
};
export const widgetIcon = (widget?: Widget) =>
  ICONS[widget?.icon ?? ''] ?? 'mdi-puzzle';

// The widgets made for the space a zone is
export const widgetsFor = (
  widgets: Widget[],
  layout: PageLayout,
  zone: string
) => widgets.filter((w) => w.sizes.includes(layout.sizes[zone]));

export const photosOn = (items: PageItem[]) =>
  items.filter((item) => item.widget === PHOTO).length;

// The widgets that can still be added, each with the zone it goes to: the
// largest it is made for
export const addable = (
  widgets: Widget[],
  layout: PageLayout,
  items: PageItem[]
): { widget: Widget; zone: string }[] => {
  if (items.length >= MAX_PAGE_ITEMS) return [];
  return widgets.flatMap((widget) => {
    if (widget.id === PHOTO && photosOn(items) >= MAX_PAGE_PHOTOS) return [];
    const zone = ['cards', 'body', 'end', 'start'].find(
      (z) => layout.zones.includes(z) && widget.sizes.includes(layout.sizes[z])
    );
    return zone ? [{ widget, zone }] : [];
  });
};

// Whether it shows something of Home Assistant
export const needsHome = (widget: Widget) =>
  widget.settings.some((s) => s.type === 'ha_entity');
export const CONNECT_HOME = {
  title: 'Connect Home Assistant',
  about: 'To show its charts, values, calendars, to-do lists and cameras',
};

// What each frame has of its own on a page: a page has only how it looks
const OF_FRAME = ['photos', 'place', 'calendar', 'ha_entity'];
export const isOfFrame = (s: WidgetSetting) => OF_FRAME.includes(s.type);
// With only what does something in a space of this size
export const sized = (widget: Widget, size: string): Widget => ({
  ...widget,
  settings: widget.settings.filter((s) => !s.sizes || s.sizes.includes(size)),
});
export const lookOf = (widget: Widget, size: string): Widget => ({
  ...widget,
  settings: sized(widget, size).settings.filter((s) => !isOfFrame(s)),
});

// What a new widget starts with
export const defaultSettings = (widget: Widget): Record<string, any> =>
  Object.fromEntries(
    widget.settings
      .filter((s) => s.default !== undefined)
      .map((s) => [s.key, s.default])
  );

// What an item shows, in a word or two
export const itemAbout = (
  { settings }: PageItem,
  widget?: Widget
): string | undefined => {
  const what = settings.title || settings.entity || settings.entities;
  if (what) return Array.isArray(what) ? what.join(', ') : what;
  const source = widget?.id === PHOTO && settings.photos?.source;
  return source ? sourceTitle(source) : undefined;
};

const missing = (value: unknown) =>
  value === undefined ||
  value === null ||
  value === '' ||
  (Array.isArray(value) && !value.length);

// Photos that are made or fetched need to know what, or from where
const missingPhotos = (choice?: PhotoChoice) =>
  !choice?.source ||
  (choice.source === 'ai_generation' && !choice.ai_prompt?.trim()) ||
  (choice.source === 'url_proxy' &&
    !!addressProblem((choice.image_urls ?? []).join('\n')));

// The settings a widget can't do without, still to be entered
export const missingSettings = (widget: Widget, item: PageItem) =>
  widget.settings.filter(
    (s) =>
      s.required &&
      (s.type === 'photos'
        ? missingPhotos(item.settings[s.key])
        : missing(item.settings[s.key]))
  );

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

// Moves the item at index to where another of its zone is, which makes room.
export const moveTo = <T extends PageItem>(
  items: T[],
  index: number,
  to: number
): T[] => {
  if (index === to || !items[index] || items[index].zone !== items[to]?.zone) {
    return items;
  }
  const next = [...items];
  next.splice(to, 0, ...next.splice(index, 1));
  return next;
};

// What there is to set for a page as a whole, and what is chosen: its HTML can
// have changed since
export const formOf = (page: Edited, layouts: PageLayout[]): WidgetSetting[] =>
  (page.layout === HTML_LAYOUT
    ? page.form
    : layouts.find((l) => l.id === page.layout)?.settings) ?? [];
type Edited = Pick<Page, 'layout' | 'form' | 'settings'>;
export const chosenOf = (
  form: WidgetSetting[],
  ...settings: (Record<string, any> | undefined)[]
): Record<string, any> =>
  Object.fromEntries(
    form.map((s) => [
      s.key,
      settings.map((one) => one?.[s.key]).find((value) => fits(s, value)) ??
        s.default,
    ])
  );
const fits = (s: WidgetSetting, value: unknown) =>
  s.options ? s.options.includes(value as string) : typeof value === 'boolean';

// Something each frame can choose for a page of HTML, whose CSS goes by it
export const SETTING_TAG = `<setting id="heading" type="choice" label="Heading" options="Small, Large"></setting>
`;

// The text that puts a widget, or a placeholder, on a page of HTML
export const tagFor = (widget?: Widget) => {
  if (!widget) return '<placeholder label="Any widget"></placeholder>';
  const form = widget.sizes.includes('card')
    ? ''
    : ` form="${widget.sizes[0]}"`;
  return `<widget type="${widget.id}"${form}></widget>`;
};

// Where the nth of those is in the HTML, from and to
export const tagAt = (
  html: string,
  n: number
): [number, number] | undefined => {
  const blank = (text: string) => ' '.repeat(text.length);
  const seen = html
    .replace(/<!--[\s\S]*?-->/g, blank)
    .replace(/<style[\s\S]*?<\/style>/gi, blank);
  const tags = seen.matchAll(
    /<(widget|placeholder)\b(?:"[^"]*"|'[^']*'|[^>"'])*>/gi
  );
  const tag = [...tags][n];
  return tag && [tag.index, tag.index + tag[0].length];
};

// The panels a page can be looked at on: those of the frames, or else a common
// one, landscape and portrait.
export type Panel = { key: string; title: string; settings: LayoutSettings };
const common = (orientation: string): Panel => ({
  key: orientation,
  title:
    orientation === 'portrait' ? 'Any portrait frame' : 'Any landscape frame',
  settings: { width: 800, height: 480, orientation, display_type: 'spectra6' },
});
export const panelsOf = (devices: Device[]): Panel[] => [
  ...devices
    .filter((d) => d.width && d.height)
    .map((d) => ({
      key: String(d.id),
      title: d.name,
      settings: {
        width: d.width,
        height: d.height,
        orientation: d.orientation,
        display_type: d.display_type,
      },
    })),
  common('landscape'),
  common('portrait'),
];
// The one to start with: a frame that shows the page, or else the first
export const panelFor = (
  panels: Panel[],
  devices: { id: number }[] = []
): Panel =>
  panels.find((p) => devices.some((d) => String(d.id) === p.key)) ?? panels[0];

// What a new page can start from.
export type PageTemplate = PageContent & { title: string; about: string };
const item = (zone: string, id: string, size = ''): PageItem => ({
  zone,
  widget: `core/${id}`,
  size,
  settings: {},
});
export const PAGE_TEMPLATES: PageTemplate[] = [
  {
    title: 'Day at a glance',
    about: 'A large photo, with what matters today on cards',
    layout: 'dashboard',
    items: [
      item('cards', 'photo', 'large'),
      item('cards', 'date', 'short'),
      {
        ...item('cards', 'weather', 'short'),
        color: '#cce4fb',
        accent_color: 'blue',
      },
      {
        ...item('cards', 'calendar', 'short'),
        color: '#fcdcd2',
        accent_color: 'red',
        settings: { max: 3 },
      },
      {
        ...item('cards', 'ha-chart', 'short'),
        color: '#dbefda',
        accent_color: 'green',
        settings: { hours: 24 },
      },
    ],
  },
  {
    title: 'Photo with info panel',
    about: 'The date and what is on today, next to a photo',
    layout: 'side_panel',
    items: [
      item('photo', 'photo'),
      item('start', 'date'),
      item('start', 'photo-date'),
      item('start', 'weather'),
      item('body', 'calendar'),
    ],
  },
  {
    title: 'Photo with info overlay',
    about: 'The date, the weather and what is on today in its corners',
    layout: 'photo_overlay',
    items: [
      item('photo', 'photo'),
      item('start', 'date'),
      item('start', 'photo-date'),
      { ...item('start', 'calendar'), settings: { max: 3 } },
      item('end', 'weather'),
    ],
  },
  {
    title: 'Four photos',
    about: 'Four at a time, also from different sources',
    layout: 'dashboard',
    items: [1, 2, 3, 4].map(() => item('cards', 'photo')),
  },
  {
    title: 'Empty page',
    about: 'Add the widgets you want',
    layout: 'dashboard',
    items: [],
  },
  {
    title: 'Your own HTML',
    about: 'Write how it looks, with placeholders each frame fills',
    layout: HTML_LAYOUT,
    html: `<style>
  main {
    height: 100vh;
    padding: var(--padding);
    display: grid;
    gap: var(--padding);
    grid-template: auto minmax(0, 1fr) / 3fr 2fr;
  }
  h1 {
    grid-column: 1 / -1;
    font-size: var(--heading-size);
    color: var(--blue);
  }
  @media (orientation: portrait) {
    main {
      grid-template: auto 3fr 2fr / minmax(0, 1fr);
    }
  }
</style>
<main>
  <h1>Hello</h1>
  <widget id="photo" type="core/photo"></widget>
  <placeholder id="side" label="Beside the photo"></placeholder>
</main>
`,
  },
];

// The page that puts widgets on a photo: ours, or else another like it
const ON_PHOTO = PAGE_TEMPLATES.find((t) => t.layout === 'photo_overlay')!;
export const onPhotoIn = (pages: Page[]): Page | undefined => {
  const those = pages.filter(
    (p) =>
      p.layout === ON_PHOTO.layout &&
      p.items.length > 1 &&
      p.items.some((i) => i.widget === PHOTO)
  );
  return those.find((p) => p.name === ON_PHOTO.title) ?? those[0];
};
export const newOnPhoto = (offered: Widget[]) => {
  const { title, layout, items } = templatesWith(offered).find(
    (t) => t.title === ON_PHOTO.title
  )!;
  return { name: title, layout, items };
};

// Those to start from with the widgets there are
export const templatesWith = (offered: Widget[]): PageTemplate[] =>
  PAGE_TEMPLATES.map((template) => ({
    ...template,
    items: template.items?.filter((i) =>
      offered.some((w) => w.id === i.widget)
    ),
  }));
