// Pure helpers of the device dialog and device list in Settings.vue, kept
// apart from the component so they can be tested on their own.
import {
  CONNECTION_SOURCES,
  SOURCE_ICONS,
  SOURCE_LABELS,
  connectionSubtitle,
  type Connection,
} from '../stores/connections';

// Whether a frame's reported display_type is a grayscale panel: "gc16", "gc4"
// (the firmware names gray panels "gc" + their level count) or "bw" (black
// and white, two levels). Such a frame hides the color-only controls and
// defaults to the grayscale preset.
export const isGrayscaleDisplay = (displayType?: string | null) =>
  !!displayType && (displayType.startsWith('gc') || displayType === 'bw');

type Color = { r: number; g: number; b: number };
const INKS = ['black', 'white', 'yellow', 'red', 'blue', 'green'];

// The inks of a color panel.
export const inksOf = (displayType?: string | null) =>
  displayType === 'bwry' ? INKS.slice(0, 4) : INKS;

// The palette with the inks the panel lacks made equal to black, as the frame
// keeps it: the converter then never picks them.
export const withoutMissingInks = (
  palette: Record<string, Color>,
  displayType?: string | null
): Record<string, Color> =>
  displayType === 'bwry'
    ? { ...palette, blue: { ...palette.black }, green: { ...palette.black } }
    : { ...palette };

// The colors a frame starts with (main/color_palette.c in the firmware).
export const defaultPaletteOf = (
  displayType?: string | null
): Record<string, Color> =>
  displayType === 'bwry'
    ? withoutMissingInks(
        {
          black: { r: 18, g: 20, b: 18 },
          white: { r: 205, g: 206, b: 198 },
          yellow: { r: 202, g: 174, b: 62 },
          red: { r: 164, g: 63, b: 55 },
        },
        displayType
      )
    : {
        black: { r: 2, g: 2, b: 2 },
        white: { r: 190, g: 200, b: 200 },
        yellow: { r: 205, g: 202, b: 0 },
        red: { r: 135, g: 19, b: 0 },
        blue: { r: 5, g: 64, b: 158 },
        green: { r: 39, g: 102, b: 60 },
      };

// Whether a frame shows all of a photo or fills its panel with it, and with
// what around it. What the frame has set goes before the server's own, older
// setting, as in the backend's image.go.
export const scalingOf = (device: {
  device_processing_settings?: string;
  display_mode?: string;
  background_color?: string;
}) => {
  let own: Record<string, any> = {};
  try {
    own = parseStoredJSON(device.device_processing_settings);
  } catch {
    // As if it had none
  }
  return {
    whole: (own.scaleMode || device.display_mode) === 'fit',
    background: own.backgroundColor || device.background_color || 'white',
  };
};

// How a board's picture is turned when the frame hangs as it is meant to:
// BOARD_HAL_DISPLAY_ROTATION_DEG in the firmware's board_*.h.
const UPSIDE_DOWN_PANELS = [
  'waveshare_photopainter_73',
  'paperlesspaper_openpaper7',
];
export const usualRotation = (board?: string) =>
  board && UPSIDE_DOWN_PANELS.includes(board) ? 180 : 0;

// Whether it is flipped from that; firmware takes no other angle. Without the
// board there is no telling.
export const isUpsideDown = (degrees: unknown, board?: string) =>
  !!board && degrees === 180 - usualRotation(board);

// The device's mDNS hostname for a device name. Matches the firmware's
// sanitize_hostname: lowercase, non-alnum → hyphen, no
// leading/trailing/consecutive hyphens.
export function deviceNameToHostname(name: string): string {
  let result = '';
  let lastWasHyphen = false;
  for (const c of name) {
    if (/[a-zA-Z0-9]/.test(c)) {
      result += c.toLowerCase();
      lastWasHyphen = false;
    } else if (!lastWasHyphen && result.length > 0) {
      result += '-';
      lastWasHyphen = true;
    }
  }
  // Remove trailing hyphen
  if (result.endsWith('-')) result = result.slice(0, -1);
  return result || 'photoframe';
}

export const batteryIcon = (level: number) => {
  if (level >= 95) return 'mdi-battery';
  if (level <= 5) return 'mdi-battery-outline';
  return `mdi-battery-${Math.max(1, Math.round(level / 10)) * 10}`;
};

export const formatReportedAt = (iso?: string) => {
  if (!iso) return 'unknown';
  const d = new Date(iso);
  return isNaN(d.getTime()) ? 'unknown' : d.toLocaleString();
};

// How long ago, in words: "2 hours ago", "yesterday"
export const formatAgo = (iso: string, now = Date.now()) => {
  const seconds = (new Date(iso).getTime() - now) / 1000;
  if (isNaN(seconds)) return 'unknown';
  if (seconds > -60) return 'just now';
  const format = new Intl.RelativeTimeFormat('en', { numeric: 'auto' });
  for (const [unit, size] of [
    ['day', 86400],
    ['hour', 3600],
  ] as const) {
    if (seconds <= -size) return format.format(Math.ceil(seconds / size), unit);
  }
  return format.format(Math.ceil(seconds / 60), 'minute');
};

// As the frame takes a status update URL: empty, or an http(s) address
export const statusUrlRule = (v: string | null) =>
  /^\s*(https?:\/\/[!-"$-.0->@-~][!-~]*)?\s*$/i.test(v || '') ||
  'Must start with http:// or https://';

// The frame's own web page: the host as given when it carries a scheme.
export const deviceURL = (host: string) =>
  /^https?:\/\//.test(host) ? host : `http://${host}`;

// Panel orientations, named with the panel's dimensions (the defaults are
// the common 800x480 panel's).
export const orientationOptions = (width?: number, height?: number) => {
  const w = width || 800;
  const h = height || 480;
  const wide = Math.max(w, h);
  const narrow = Math.min(w, h);
  return [
    { title: `Landscape (${wide}×${narrow})`, value: 'landscape' },
    { title: `Portrait (${narrow}×${wide})`, value: 'portrait' },
  ];
};

// "HH:MM" for minutes since midnight, as the sleep schedule fields show it.
export const minutesToHHMM = (min: number) =>
  `${String(Math.floor(min / 60)).padStart(2, '0')}:${String(min % 60).padStart(2, '0')}`;

// Minutes since midnight for "HH:MM"; missing parts count as 0.
export const hhmmToMinutes = (hhmm: string) => {
  const [h, m] = (hhmm || '0:0').split(':').map(Number);
  return (h || 0) * 60 + (m || 0);
};

// How a date can be written, as Go does it; '' is each layout's own way
export const DATE_FORMATS = [
  { label: 'Mon, Jan 02 (Default)', value: '' },
  { label: 'Monday, January 02, 2006', value: 'Monday, January 02, 2006' },
  { label: 'DD/MM/YYYY', value: '02/01/2006' },
  { label: 'MM/DD/YYYY', value: '01/02/2006' },
  { label: 'DD.MM.YYYY', value: '02.01.2006' },
  { label: 'DD-MM-YYYY', value: '02-01-2006' },
  { label: 'YYYY-MM-DD', value: '2006-01-02' },
  { label: 'YYYY.MM.DD', value: '2006.01.02' },
];

export const getLayoutPreviewSvg = (layout: string, orientation: string) => {
  const isPortrait = orientation === 'portrait';
  const w = isPortrait ? 50 : 80;
  const h = isPortrait ? 70 : 50;
  const stroke = '#888';
  const photoFill = '#4a90d9';
  const infoFill = '#333';
  switch (layout) {
    case 'photo_info': {
      const photoH = Math.round(h * 0.6);
      return `<svg width="${w}" height="${h}" viewBox="0 0 ${w} ${h}">
        <rect width="${w}" height="${photoH}" fill="${photoFill}" rx="3"/>
        <rect y="${photoH}" width="${w}" height="${h - photoH}" fill="${infoFill}" rx="3"/>
        <line x1="4" y1="${photoH + 8}" x2="${w * 0.6}" y2="${photoH + 8}" stroke="#aaa" stroke-width="1.5"/>
        <line x1="4" y1="${photoH + 14}" x2="${w * 0.4}" y2="${photoH + 14}" stroke="#666" stroke-width="1"/>
      </svg>`;
    }
    case 'photo_overlay':
      return `<svg width="${w}" height="${h}" viewBox="0 0 ${w} ${h}">
        <rect width="${w}" height="${h}" fill="${photoFill}" rx="3"/>
        <defs><linearGradient id="og" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0%" stop-color="transparent"/>
          <stop offset="100%" stop-color="rgba(0,0,0,0.7)"/>
        </linearGradient></defs>
        <rect y="${h * 0.5}" width="${w}" height="${h * 0.5}" fill="url(#og)" rx="3"/>
        <line x1="6" y1="${h - 12}" x2="${w * 0.55}" y2="${h - 12}" stroke="#fff" stroke-width="1.5" opacity="0.8"/>
        <line x1="6" y1="${h - 6}" x2="${w * 0.35}" y2="${h - 6}" stroke="#fff" stroke-width="1" opacity="0.5"/>
      </svg>`;
    case 'side_panel': {
      const photoW = Math.round(w * 0.65);
      return `<svg width="${w}" height="${h}" viewBox="0 0 ${w} ${h}">
        <rect width="${photoW}" height="${h}" fill="${photoFill}" rx="3"/>
        <rect x="${photoW}" width="${w - photoW}" height="${h}" fill="${infoFill}" rx="3"/>
        <line x1="${photoW + 3}" y1="10" x2="${w - 4}" y2="10" stroke="#aaa" stroke-width="1.5"/>
        <line x1="${photoW + 3}" y1="18" x2="${w - 6}" y2="18" stroke="#666" stroke-width="1"/>
        <line x1="${photoW + 3}" y1="24" x2="${w - 8}" y2="24" stroke="#666" stroke-width="1"/>
      </svg>`;
    }
    case 'dashboard': {
      const cardW = (w - 12) / 2;
      const cardH = (h - 22) / 2;
      const cards = [0, 1, 2, 3].map(
        (i) =>
          `<rect x="${4 + (i % 2) * (cardW + 4)}" y="${14 + (i >> 1) * (cardH + 4)}" width="${cardW}" height="${cardH}" fill="none" stroke="#888" rx="2"/>`
      );
      return `<svg width="${w}" height="${h}" viewBox="0 0 ${w} ${h}">
        <rect x="0.5" y="0.5" width="${w - 1}" height="${h - 1}" fill="#fff" stroke="${stroke}" rx="3"/>
        <line x1="5" y1="8" x2="${w * 0.5}" y2="8" stroke="${infoFill}" stroke-width="2"/>
        ${cards.join('')}
      </svg>`;
    }
    default:
      return `<svg width="${w}" height="${h}"><rect width="${w}" height="${h}" fill="${stroke}" rx="3"/></svg>`;
  }
};

export const aiModelOptionsForProvider = (provider: string | undefined) => {
  if (provider === 'openai') {
    return [
      { title: 'GPT Image 2.6 Flare (fast)', value: 'gpt-image-2.6-flare' },
      {
        title: 'GPT Image 2.6 Sunburst (detail)',
        value: 'gpt-image-2.6-sunburst',
      },
      { title: 'GPT Image 2.5 Flare', value: 'gpt-image-2.5-flare' },
    ];
  } else if (provider === 'google') {
    return [
      { title: 'Nano Banana 3', value: 'gemini-nano-banana-3' },
      { title: 'Nano Banana 2.1', value: 'gemini-nano-banana-2.1' },
      {
        title: 'Gemini 3.1 Flash Lite Image',
        value: 'gemini-3.1-flash-lite-image',
      },
      { title: 'Gemini 3 Pro Image', value: 'gemini-3-pro-image' },
    ];
  }
  return [];
};

export const AI_PROVIDERS = [
  { title: 'OpenAI', value: 'openai' },
  { title: 'Google Gemini', value: 'google' },
];

// The model a provider starts on when the user switches to it.
export const defaultAiModel = (provider: string | undefined) => {
  if (provider === 'openai') return 'gpt-image-2.6-flare';
  if (provider === 'google') return 'gemini-nano-banana-3';
  return '';
};

// A settings blob the server stores as a JSON string ("{}" when empty), or
// already parsed; {} for anything empty.
export const parseStoredJSON = (v: any) =>
  (typeof v === 'string' && v !== '{}' ? JSON.parse(v) : v) || {};

// The URL a frame fetches its images from: the admin-configured device-facing
// base when set, else the one derived from the browser's location.
export const imageUrlFor = (
  configuredBase: string,
  derivedBase: string,
  source?: string
) => {
  const origin =
    (configuredBase || '').trim().replace(/\/+$/, '') || derivedBase;
  return `${origin}/image${source ? '/' + source : ''}`;
};

// The processing preset whose values the settings match, comparing only the
// keys a preset sets (numbers within 1e-3: the device keeps floats as
// float32), or 'custom'.
export const matchingPreset = (
  processing: Record<string, any>,
  presets: Record<string, Record<string, any>>,
  keys: readonly string[]
): string => {
  for (const [name, preset] of Object.entries(presets)) {
    const matches = keys.every((k) => {
      if (!(k in preset)) return true; // Skip keys not in this preset
      const pv = preset[k];
      const dv = processing[k];
      if (typeof pv === 'number' && typeof dv === 'number') {
        return Math.abs(pv - dv) < 1e-3;
      }
      return pv === dv;
    });
    if (matches) return name;
  }
  return 'custom';
};

// What the frame draws from, as one dropdown value: a built-in source by
// name, one connection ('conn:<id>'), or every connection of a provider
// ('any:<source>'). The device record stores it as source +
// image_connection_id (null = any).
export const deviceSourceKeyFor = (
  source: string,
  connectionId: number | null | undefined,
  connections: readonly Connection[]
) => {
  if (!CONNECTION_SOURCES.includes(source as any)) return source;
  // A binding to a connection this dashboard no longer knows (deleted
  // since the device list loaded) counts as unbound.
  if (connectionId && connections.some((c) => c.id === connectionId)) {
    return `conn:${connectionId}`;
  }
  // Unbound on a provider with one connection: that connection, which is
  // what the frame draws from anyway and what the dropdown can show.
  const conns = connections.filter((c) => c.source === source);
  if (conns.length === 1) return `conn:${conns[0].id}`;
  return `any:${source}`;
};

// The source type a key stands for ('' for an unknown connection).
export const sourceOfKey = (
  key: string,
  connections: readonly Connection[]
) => {
  if (key.startsWith('conn:')) {
    const id = Number(key.slice(5));
    return connections.find((c) => c.id === id)?.source || '';
  }
  if (key.startsWith('any:')) return key.slice(4);
  return key;
};

// The connection a key names, or null for a built-in or 'any'.
export const connectionIdOfKey = (key: string) =>
  key.startsWith('conn:') ? Number(key.slice(5)) || null : null;

export type DeviceSourceItem = {
  value: string;
  title: string;
  subtitle?: string;
  icon?: string;
  group?: string;
  notConnected?: boolean;
  type?: 'subheader' | 'divider';
};

export const PAGE_SOURCE: DeviceSourceItem = {
  value: 'page',
  title: 'Page',
  subtitle: 'One of the pages you made, with widgets and photos',
  icon: 'mdi-view-dashboard',
};
export const BUILT_IN_DEVICE_SOURCES: DeviceSourceItem[] = [
  { value: 'gallery', title: 'Gallery', icon: 'mdi-image-multiple' },
  { value: 'url_proxy', title: 'Web addresses', icon: 'mdi-link-variant' },
  { value: 'ai_generation', title: 'AI generation', icon: 'mdi-creation' },
  {
    value: 'fractal',
    title: 'Fractal (Mandelbrot zoom)',
    icon: 'mdi-infinity',
  },
  {
    value: 'dla',
    title: 'DLA (diffusion-limited aggregation)',
    icon: 'mdi-snowflake',
  },
];

export const sourceTitle = (source: string) =>
  BUILT_IN_DEVICE_SOURCES.find((s) => s.value === source)?.title ??
  SOURCE_LABELS[source as keyof typeof SOURCE_LABELS] ??
  source;

// Built-ins first, then one group per provider that has connections. A
// provider with several also offers 'Any', which is what a frame bound
// before connections were plural still has.
export const deviceSourceItems = (
  connections: readonly Connection[],
  currentKey: string,
  // Without for the photos on a page
  withPage = true
): DeviceSourceItem[] => {
  const out: DeviceSourceItem[] = [
    ...(withPage ? [PAGE_SOURCE] : []),
    { type: 'subheader', title: 'Built-in', value: '' },
    ...BUILT_IN_DEVICE_SOURCES,
  ];
  for (const source of CONNECTION_SOURCES) {
    const conns = connections.filter((c) => c.source === source);
    const current = currentKey === `any:${source}`;
    if (conns.length === 0 && !current) continue;
    const label = SOURCE_LABELS[source];
    out.push({ type: 'divider', title: '', value: '' });
    out.push({ type: 'subheader', title: label, value: '' });
    for (const c of conns) {
      out.push({
        value: `conn:${c.id}`,
        title: c.name,
        subtitle: connectionSubtitle(c),
        icon: SOURCE_ICONS[source],
        group: label,
        notConnected: !c.connected,
      });
    }
    if (conns.length > 1 || current) {
      out.push({
        value: `any:${source}`,
        title: conns.length
          ? `Any ${label} connection`
          : `${label} (no connection yet)`,
        subtitle: conns.length
          ? `Photos of all ${conns.length} connections`
          : 'Add one with + above the photos',
        icon: SOURCE_ICONS[source],
        group: label,
      });
    }
  }
  return out;
};

// Synced (persisted) albums of a source available for per-device binding.
// Items use the internal album row id (number) as the value. A frame bound
// to one connection (bound) sees that connection's albums (its selections on
// the others are kept, unseen, for when it switches back); one on 'Any'
// sees every connection's, each name prefixed with the connection's when
// there are several (so two servers' "Family" albums can be told apart).
export const albumOptionsForDevice = (
  albums: any[],
  selected: number[],
  bound: number | null,
  several: boolean
) =>
  (albums || [])
    .filter((a: any) => a.sync_enabled || selected.includes(a.id))
    .filter((a: any) => !bound || a.connection_id === bound)
    .map((a: any) => ({
      id: a.id,
      name:
        (several && a.connection_name
          ? `${a.connection_name} · ${a.name}`
          : a.name) + (a.sync_enabled ? '' : ' (not synced)'),
    }));

// Sources that step through synced photos in an order of the owner's choice
export const ORDERED_SOURCES = [
  'gallery',
  'immich',
  'nextcloud_memories',
  'synology_photos',
  'google_photos',
  'unsplash',
  'pexels',
];
export const ROTATION_ORDERS = [
  { value: 'random', title: 'Random' },
  { value: 'oldest_first', title: 'Oldest first' },
  { value: 'newest_first', title: 'Newest first' },
];
