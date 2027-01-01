// The frame's schedules (rotate_schedules): each a card of the schedule
// builder with a stable id, its own source settings and, on this server, its
// own photo source binding.

import type { AiSettings, Spots } from '../api';
import {
  cardFromCron,
  compileCard,
  inQuietWindow,
  isValidCron,
  matches,
  newCard,
  parseCron,
  type CronRule,
  type QuietHours,
  type ScheduleCard,
} from './cron';

// The frame's limit on cron rules across all schedules.
export const MAX_SCHEDULE_RULES = 7;

export type ScheduleSource = 'storage' | 'url';
export type ScheduleOrder = 'random' | 'sequential';

// Where pictures come from, as the owner picks it: this server has a choice
// of its own, though the frame knows it as a URL.
export type RotationSource = ScheduleSource | 'server';
export const rotationSourceItems = (
  withServer: boolean
): { value: RotationSource; title: string }[] => [
  { value: 'storage', title: 'Frame storage' },
  { value: 'url', title: 'URL' },
  ...(withServer ? [{ value: 'server' as const, title: 'This server' }] : []),
];

// A schedule's photo source on this server: key is a device source key
// (deviceSettings.ts). album_ids, the
// selection of key's source, is null until loaded, so a save leaves it alone;
// albums keeps each source's selection seen so far.
export interface ScheduleBindingDraft {
  key: string;
  rotation_order: string;
  collage: boolean;
  album_ids: number[] | null;
  albums: Record<string, number[] | null>;
  // What AI Generation makes for it; null for what the frame is set to
  ai: AiSettings | null;
  // Its web addresses, one on each line; null for the frame's
  addresses: string | null;
  // The page it shows with the key 'page'
  page_id: number | null;
  // What it has on that and the others it showed, by page
  setups: Record<number, Spots>;
}

// Where a schedule's pictures come from, as the frame keeps them.
export interface ScheduleSettings {
  source: ScheduleSource;
  order: ScheduleOrder;
  url: string;
  access_token: string;
  http_header_key: string;
  http_header_value: string;
  save_downloaded_images: boolean;
  manage_config: boolean;
}

export interface ScheduleItem extends ScheduleSettings {
  // 8 lowercase hex digits; '' on firmware without rotate_schedules
  id: string;
  cron: string[];
  binding: ScheduleBindingDraft;
  // The schedule as the frame reported it, with the fields this page
  // doesn't know
  raw: Record<string, any>;
}

// What the frame gives a schedule that doesn't set them.
export const SCHEDULE_DEFAULTS: ScheduleSettings = {
  source: 'storage',
  order: 'random',
  url: '',
  access_token: '',
  http_header_key: '',
  http_header_value: '',
  save_downloaded_images: false,
  manage_config: false,
};
const SETTING_KEYS = Object.keys(
  SCHEDULE_DEFAULTS
) as (keyof ScheduleSettings)[];

// The device-wide field of older firmware that each setting replaces.
const LEGACY_KEYS: Record<keyof ScheduleSettings, string | null> = {
  source: 'rotation_mode',
  order: 'sd_rotation_mode',
  url: 'image_url',
  access_token: 'access_token',
  http_header_key: 'http_header_key',
  http_header_value: 'http_header_value',
  save_downloaded_images: 'save_downloaded_images',
  manage_config: null,
};

const VALID: Partial<Record<keyof ScheduleSettings, readonly string[]>> = {
  source: ['storage', 'url'],
  order: ['random', 'sequential'],
};

function settingFrom(key: keyof ScheduleSettings, ...candidates: any[]): any {
  for (const v of candidates) {
    if (typeof v !== typeof SCHEDULE_DEFAULTS[key]) continue;
    if (VALID[key] && !VALID[key]!.includes(v)) continue;
    return v;
  }
  return SCHEDULE_DEFAULTS[key];
}

// A new schedule's: the whole gallery
export const emptyBinding = (): ScheduleBindingDraft => ({
  key: 'gallery',
  rotation_order: 'random',
  collage: false,
  album_ids: [],
  albums: {},
  ai: null,
  addresses: null,
  page_id: null,
  setups: {},
});

export const copyBinding = (b: ScheduleBindingDraft): ScheduleBindingDraft => ({
  ...b,
  album_ids: b.album_ids && [...b.album_ids],
  albums: Object.fromEntries(
    Object.entries(b.albums || {}).map(([k, v]) => [k, v && [...v]])
  ),
  ai: b.ai && { ...b.ai },
  // Replaced by a change, never changed inside
  setups: { ...b.setups },
});

// A fresh id, so a binding can be saved before the frame has seen the schedule.
export function newScheduleId(): string {
  const bytes = new Uint8Array(4);
  crypto.getRandomValues(bytes);
  return Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('');
}

// A new schedule; with `from`, its settings copied, so a token needn't be
// typed again. Its photo source on this server starts as the gallery.
export function newSchedule(
  withId: boolean,
  from?: ScheduleItem
): ScheduleItem {
  const settings: ScheduleSettings = { ...SCHEDULE_DEFAULTS };
  if (from) for (const k of SETTING_KEYS) (settings as any)[k] = from[k];
  return {
    ...settings,
    id: withId ? newScheduleId() : '',
    cron: compileCard(newCard()),
    binding: emptyBinding(),
    raw: {},
  };
}

// The frame's rotate_schedules, or null when its firmware predates them. A
// setting a schedule lacks shows the device-wide one, else the default.
export function schedulesFromConfig(cfg: any): ScheduleItem[] | null {
  if (!Array.isArray(cfg?.rotate_schedules)) return null;
  const items: ScheduleItem[] = cfg.rotate_schedules.map((s: any) => {
    const raw = s && typeof s === 'object' ? { ...s } : {};
    const item = {
      id: typeof raw.id === 'string' ? raw.id : '',
      cron: Array.isArray(raw.cron) ? raw.cron.map(String) : [],
      binding: emptyBinding(),
      raw,
    } as ScheduleItem;
    for (const k of SETTING_KEYS) {
      const legacy = LEGACY_KEYS[k];
      (item as any)[k] = settingFrom(
        k,
        raw[k],
        legacy ? cfg[legacy] : undefined
      );
    }
    return item;
  });
  // Shown as the frame decides it: on only if every URL schedule on the
  // server is (schedules_may_manage)
  for (const item of items) {
    const server = serverOf(item.url);
    const fetching = items.filter(
      (s) => s.source === 'url' && serverOf(s.url) === server
    );
    if (server && fetching.length) {
      item.manage_config = fetching.every((s) => s.manage_config);
    }
  }
  return items;
}

// The firmware's url_same_server(): scheme, host and port; '' for no URL
export const serverOf = (url: string) =>
  (/^[a-z]+:\/\/[^/?#]*/i.exec((url || '').trim())?.[0] || '').toLowerCase();

// manage_config belongs to a server: `item`'s applies to every schedule on it
export function shareManageConfig(
  items: ScheduleItem[],
  item: ScheduleItem
): ScheduleItem[] {
  const server = serverOf(item.url);
  if (!server) return items;
  return items.map((s) =>
    serverOf(s.url) === server ? { ...s, manage_config: item.manage_config } : s
  );
}

// Firmware with only rotate_cron: one schedule per rule.
export function schedulesFromCron(exprs: string[]): ScheduleItem[] {
  return exprs.map((e) => ({ ...newSchedule(false), cron: [e] }));
}

// What the frame stores: no bindings, which live on this server. A setting
// the frame didn't report goes only when it is not the default, so one this
// page never saw is left as the frame has it.
export function schedulesForFrame(items: ScheduleItem[]) {
  return items.map((s) => {
    const out: Record<string, any> = { ...s.raw, id: s.id, cron: s.cron };
    for (const k of SETTING_KEYS) {
      const v = typeof s[k] === 'string' ? (s[k] as string).trim() : s[k];
      if (k in s.raw || v !== SCHEDULE_DEFAULTS[k]) out[k] = v;
    }
    return out;
  });
}

export const flattenCron = (items: ScheduleItem[]) =>
  items.flatMap((s) => s.cron);

// The builder card for a schedule. Several rules come from specific times at
// different minutes; any other mix stays a raw card.
export function cardFromSchedule(cron: string[]): ScheduleCard {
  if (cron.length === 1) return cardFromCron(cron[0]);
  const cards = cron.map(cardFromCron);
  const sameDays = (c: ScheduleCard) =>
    JSON.stringify(c.days) === JSON.stringify(cards[0].days);
  if (
    cards.length > 1 &&
    cards.every((c) => c.raw === null && c.mode === 'times' && sameDays(c))
  ) {
    return { ...cards[0], times: cards.flatMap((c) => c.times).sort() };
  }
  const card = newCard();
  card.raw = cron.join('\n');
  return card;
}

export const scheduleValid = (s: ScheduleItem) =>
  s.cron.length > 0 && s.cron.every(isValidCron);

// Whether an image URL is this server's, by the backend's rules
// (serverImageURL): /image or /image/<source>, under the configured base URL
// or, without one, on the host the browser reached the dashboard at.
export function isServerImageUrl(
  url: string,
  configuredBase: string,
  browserHost: string
): boolean {
  const u = parseUrl(url.trim());
  if (
    !u ||
    !['http:', 'https:'].includes(u.protocol) ||
    !u.host ||
    u.username ||
    u.password ||
    u.search ||
    u.hash
  ) {
    return false;
  }
  const path = decodedPath(u.pathname);
  if (path === null) return false;
  const base = configuredBase.trim().replace(/\/+$/, '');
  if (base) {
    const b = parseUrl(base);
    const basePath = b && decodedPath(b.pathname.replace(/\/+$/, ''));
    if (!b || basePath === null) return false;
    if (
      u.protocol !== b.protocol ||
      u.hostname !== b.hostname ||
      effectivePort(u) !== effectivePort(b)
    ) {
      return false;
    }
    return (
      path.startsWith(basePath) && isImagePath(path.slice(basePath.length))
    );
  }
  return isImagePath(path) && u.hostname === browserHost.toLowerCase();
}

// The URL's port, the scheme's default when it names none.
const effectivePort = (u: URL) =>
  u.port || (u.protocol === 'https:' ? '443' : '80');

function parseUrl(raw: string): URL | null {
  try {
    return new URL(raw);
  } catch {
    return null;
  }
}

// The path as the backend sees it, with %-escapes decoded.
function decodedPath(pathname: string): string | null {
  try {
    return decodeURIComponent(pathname);
  } catch {
    return null;
  }
}

const isImagePath = (path: string) => /^\/image(\/[^/]+)?$/.test(path);

// Whether the schedule's rotations fetch from this server.
export function fetchesFromServer(
  s: Pick<ScheduleItem, 'source' | 'url'>,
  isServerUrl: (url: string) => boolean
): boolean {
  return s.source === 'url' && isServerUrl(s.url);
}

const WEEK_MIN = 7 * 24 * 60;

function compiled(items: { cron: string[] }[]) {
  return items.map((s) =>
    s.cron.map(parseCron).filter((r): r is CronRule => r !== null)
  );
}

// The next runs, each with the schedule that has it (the first of those that
// share a minute, as on the frame).
export function nextScheduleRuns(
  items: { cron: string[] }[],
  from: Date = new Date(),
  count = 4,
  sleep: QuietHours | null = null
): { at: Date; index: number }[] {
  const rules = compiled(items);
  const start = Math.ceil((from.getTime() + 1) / 60000) * 60000;
  const out: { at: Date; index: number }[] = [];
  for (let i = 0; i < WEEK_MIN && out.length < count; i++) {
    const d = new Date(start + i * 60000);
    const index = rules.findIndex((rs) => rs.some((r) => matches(r, d)));
    if (index < 0 || inQuietWindow(d, sleep)) continue;
    out.push({ at: d, index });
  }
  return out;
}

// The first minute in a week where two schedules that show different things
// (by label) both rotate; the first schedule wins it.
export function scheduleConflict(
  items: { cron: string[]; label: string }[],
  from: Date = new Date()
): { first: number; second: number; at: Date } | null {
  const rules = compiled(items);
  const start = Math.ceil((from.getTime() + 1) / 60000) * 60000;
  for (let i = 0; i < WEEK_MIN; i++) {
    const d = new Date(start + i * 60000);
    const hit = rules
      .map((rs, idx) => (rs.some((r) => matches(r, d)) ? idx : -1))
      .filter((idx) => idx >= 0);
    const second = hit.find((idx) => items[idx].label !== items[hit[0]].label);
    if (second !== undefined) return { first: hit[0], second, at: d };
  }
  return null;
}
