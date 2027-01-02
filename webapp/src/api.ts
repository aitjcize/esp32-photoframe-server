import axios from 'axios';

export const api = axios.create({
  baseURL: import.meta.env.VITE_API_BASE_URL || 'api',
});

api.interceptors.request.use((config) => {
  const token = localStorage.getItem('token');
  if (token) {
    config.headers.Authorization = `Bearer ${token}`;
  }
  return config;
});

api.interceptors.response.use(
  (response) => response,
  (error) => {
    if (error.response && error.response.status === 401) {
      // A refused login is a wrong username or password, not an expired
      // session: the login form shows it.
      if (/(^|\/)auth\/login$/.test(error.config?.url || '')) {
        return Promise.reject(error);
      }

      // The connection endpoints also answer 401 for an expired NAS session,
      // which says nothing about the dashboard login. The dashboard's own
      // token failures are the auth middleware's, and only those log out.
      const message = String(error.response.data?.error || '');
      const dashboardToken = /authentication token/i.test(message);
      if (
        !dashboardToken &&
        error.config.url &&
        error.config.url.includes('connections/')
      ) {
        return Promise.reject(error);
      }

      // Clear token and redirect to login if 401 received
      // Avoid redirect loop if already on login page
      if (!window.location.pathname.endsWith('/login')) {
        localStorage.removeItem('token');
        window.location.href = 'login';
      }
    }
    return Promise.reject(error);
  }
);

export const getSettings = async () => {
  const response = await api.get('settings');
  return response.data;
};

// Secret settings are write-only: an empty value keeps the stored one, and
// `clear` names those to remove.
export const updateSettings = async (
  settings: Record<string, string>,
  clear: string[] = []
) => {
  const response = await api.post('settings', { settings, clear });
  return response.data;
};

export const getStatus = async () => {
  const response = await api.get('status');
  return response.data;
};

// Devices
export interface Device {
  id: number;
  name: string;
  host: string;
  width: number;
  height: number;
  orientation: string;

  enable_collage: boolean;
  show_date?: boolean;
  show_photo_date?: boolean;
  show_weather?: boolean;
  weather_lat?: number;
  weather_lon?: number;
  ai_provider?: string;
  ai_model?: string;
  ai_prompt?: string;
  image_urls?: string[];
  layout?: string;
  display_mode?: string;
  background_color?: string;
  // How the frame makes its pictures, in JSON
  device_processing_settings?: string;
  battery_level?: number;
  bt_wake_ready?: boolean;
  // The frame's own ID; empty until the server has learned it.
  frame_id?: string;
  // Whether a password is stored for a frame whose own HTTP API is
  // protected. The password itself is never returned.
  http_password_set?: boolean;
  // The frame refused the server's last request for want of the right
  // password, so nothing the server does with it works until the user
  // enters the frame's password. auth_failed_at is when the refusals
  // started; it stays put while they last.
  auth_required?: boolean;
  auth_failed_at?: string | null;
  battery_reported_at?: string;
  // When the picture at devices/:id/picture was sent; absent without one
  picture_at?: string;
  firmware_version?: string;
  // Whether the frame is up; absent when its firmware doesn't report it
  online?: boolean;
  // When the server last heard from it
  seen_at?: string | null;
  show_calendar?: boolean;
  calendar_id?: string;
  // The Google Calendar connection calendar_id belongs to; null means the
  // first connected account.
  calendar_connection_id?: number | null;
  date_format?: string;
  // Calendar events the layout shows; 0 means the layout's own default.
  max_calendar_events?: number;
  // How the frame steps through its photos: 'random', 'oldest_first' or
  // 'newest_first'.
  rotation_order?: string;
  source?: string;
  // The connection of `source` the frame draws from; null means every
  // connection of that source.
  image_connection_id?: number | null;
  // The page it shows with the source 'page', kept with another one
  page_id?: number | null;
  // Schedules of the frame that draw from their own source on this server
  schedule_bindings?: ScheduleBinding[];
  // Its own and those of its schedules, also of pages it no longer shows
  page_setups?: PageSetup[] | null;
  board_name?: string;
  // Display color model reported by the device: "gc16" (16-level grayscale),
  // "gc4" (4-level grayscale), "bw" (black and white), "spectra6" (6-color),
  // "bwry" (black, white, red and yellow),
  // "skip-dithering" (a panel that dithers on its own and gets full color),
  // or undefined for legacy firmware (treated as color).
  display_type?: string;
  created_at: string;
  model?: any;
}

export const listDevices = async () => {
  const response = await api.get('devices');
  return response.data;
};

export const addDevice = async (params: {
  host: string;

  enable_collage: boolean;
  show_date: boolean;
  show_photo_date?: boolean;
  show_weather: boolean;
  weather_lat: number;
  weather_lon: number;
  layout?: string;
  display_mode?: string;
  show_calendar?: boolean;
  calendar_id?: string;
  calendar_connection_id?: number | null;
  date_format?: string;
  max_calendar_events?: number;
  // Only needed when the frame requires a password on its own HTTP API.
  http_password?: string;
}) => {
  const response = await api.post('devices', params);
  return response.data;
};

// What the server reports after storing (or forgetting) a frame password.
// verified: the frame confirmed it. When it could not -- asleep, locked out,
// not asking for a password right now -- the password is stored anyway and
// warning says why; it is checked on the frame's next wake. A password the
// frame rejects is not stored: the request fails with a 409 carrying
// FRAME_AUTH_REQUIRED_CODE (see utils/frameAuth.ts).
export interface StoredFramePassword {
  http_password_set: boolean;
  verified: boolean;
  auth_required: boolean;
  auth_failed_at: string | null;
  warning?: string;
}

// Stores (or clears, with "") the password a frame requires on its own HTTP
// API, after the server checks it against the frame. Write-only: the server
// reports only http_password_set.
export const setDeviceHttpPassword = async (
  id: number,
  httpPassword: string
): Promise<StoredFramePassword> => {
  const response = await api.put(`/devices/${id}/http-password`, {
    http_password: httpPassword,
  });
  return response.data;
};

// Changes the password on the frame itself (unlike setDeviceHttpPassword,
// which only records one the frame already has). The server signs in to the
// frame with the stored password, sets the new one there and then stores it.
// "" turns the frame's password off. On failure nothing is changed.
// host is the one the user sees; the server refuses if the saved host has
// since been changed elsewhere, rather than change another frame.
export const changeFramePassword = async (
  id: number,
  password: string,
  host: string
): Promise<{
  http_password_set: boolean;
  verified: boolean;
  // The refusal flag after the change: cleared, the old password being
  // gone with whatever it was refused for.
  auth_required: boolean;
  auth_failed_at: string | null;
  warning?: string;
}> => {
  const response = await api.post(`/devices/${id}/frame-password`, {
    password,
    host,
  });
  return response.data;
};

// Updates server-owned + shared fields only. Dimensions / board name come
// from refreshDevice(); device-side config (including the shared copy of
// name + orientation) is synced via updateDeviceConfig().
export const updateDevice = async (
  id: number,
  name: string,
  host: string,
  orientation: string,
  enableCollage: boolean,
  showDate: boolean,
  showPhotoDate: boolean,
  showWeather: boolean,
  weatherLat: number,
  weatherLon: number,
  aiProvider?: string,
  aiModel?: string,
  aiPrompt?: string,
  layout?: string,
  displayMode?: string,
  showCalendar?: boolean,
  calendarId?: string,
  dateFormat?: string,
  source?: string,
  backgroundColor?: string,
  calendarConnectionId?: number | null,
  imageConnectionId?: number | null,
  maxCalendarEvents?: number,
  rotationOrder?: string,
  imageUrls?: string[],
  pageId?: number | null,
  spots?: Spots
) => {
  const response = await api.put(`/devices/${id}`, {
    name,
    host,
    orientation,
    enable_collage: enableCollage,
    show_date: showDate,
    show_photo_date: showPhotoDate,
    show_weather: showWeather,
    weather_lat: weatherLat,
    weather_lon: weatherLon,
    ai_provider: aiProvider || '',
    ai_model: aiModel || '',
    ai_prompt: aiPrompt || '',
    layout: layout || 'photo_overlay',
    display_mode: displayMode || 'cover',
    show_calendar: showCalendar || false,
    calendar_id: calendarId || '',
    date_format: dateFormat || '',
    source: source || '',
    image_connection_id: imageConnectionId ?? null,
    background_color: backgroundColor || '',
    calendar_connection_id: calendarConnectionId ?? null,
    // Left out when not given, so the server keeps the stored count.
    ...(maxCalendarEvents !== undefined && {
      max_calendar_events: maxCalendarEvents,
    }),
    ...(rotationOrder !== undefined && { rotation_order: rotationOrder }),
    ...(imageUrls && { image_urls: imageUrls }),
    ...(pageId !== undefined && { page_id: pageId }),
    ...(spots && { page_spots: spots }),
  });
  return response.data;
};

// Pulls live state (dimensions, board name, config, processing settings,
// palette) from the device. Requires the device to be online.
export const refreshDevice = async (id: number) => {
  const response = await api.post(`/devices/${id}/refresh`);
  return response.data;
};

// Whether frames can be woken through Home Assistant; rejects with the reason.
export const checkHomeAssistant = async () => {
  await api.post('home-assistant/check');
};

export const wakeDevice = async (id: number) => {
  const response = await api.post(`/devices/${id}/wake`);
  return response.data;
};

export const deleteDevice = async (id: number) => {
  const response = await api.delete(`/devices/${id}`);
  return response.data;
};

export const pushToDevice = async (deviceID: number, imageID: number) => {
  const response = await api.post(`/devices/${deviceID}/push`, {
    image_id: imageID,
  });
  return response.data;
};

// A widget on a page, with what was entered for it
export interface PageItem {
  // For a frame's setup to refer to; the server gives new items theirs
  id?: string;
  zone: string;
  widget: string;
  // Of a card on a dashboard: '', 'short', 'wide', 'tall' or 'large', and its
  // color, '' for the widget's own
  size?: string;
  color?: string;
  // Of a card's text and what stands out there, '' for what suits its color
  text_color?: string;
  accent_color?: string;
  // Of its text in HTML, 1 without it
  scale?: number;
  settings: Record<string, any>;
  // A placeholder in HTML: each frame has the widget it likes there, and
  // widget is '' if the page has none to start with
  open?: boolean;
  label?: string;
}
// What a frame can show in place of a photo; any number of them can share one
export interface Page {
  id: number;
  name: string;
  layout: string;
  items: PageItem[];
  // Of the layout 'html', which the items are in
  html?: string;
  // The settings the page has as a whole, and what is chosen for them: one of
  // HTML has that in it, as their defaults
  form?: WidgetSetting[];
  settings?: Record<string, any>;
  // The frames that show it; unfinished when one lacks something a widget
  // needs, which is left out there
  devices?: { id: number; name: string; unfinished?: boolean }[];
}
// What a frame has in one place of a page: another widget ('none' for an empty
// place), and settings in place of the page's
export interface Spot {
  widget?: string;
  settings?: Record<string, any>;
}
// By the id of the item, and '*' for the page's own settings
export type Spots = Record<string, Spot>;
// What a frame, or one of its schedules, has on a page it showed so far
export interface PageSetup {
  schedule_id: string;
  page_id: number;
  spots: Spots;
}
// A page of HTML without items has those in it
export type PageContent = Pick<Page, 'layout' | 'html' | 'settings'> &
  Partial<Pick<Page, 'items'>>;
// Where the photos on a page come from: what a frame has for its own
export interface PhotoChoice {
  source: string;
  connection_id?: number | null;
  album_ids?: number[];
  rotation_order?: string;
  // Two photos that fill the space together
  collage?: boolean;
  ai_provider?: string;
  ai_model?: string;
  ai_prompt?: string;
  image_urls?: string[];
}
// Where an item is on the page, in the frame's pixels
export interface PageBox {
  item: number;
  x: number;
  y: number;
  width: number;
  height: number;
  // What it says
  text: string;
  // It doesn't fit there
  cut?: boolean;
}

// One thing to enter for a widget; type decides the field (WidgetForm.vue)
export interface WidgetSetting {
  key: string;
  type: string;
  label: string;
  hint?: string;
  required?: boolean;
  default?: any;
  options?: string[];
  min?: number;
  max?: number;
  // Of a number: picked from a list, with 0 called Automatic
  auto?: boolean;
  // The kinds of space it is for, if not all, and the switch it goes with
  sizes?: string[];
  with?: string;
  // Of a Home Assistant entity: the kinds to pick from, and whether several
  domain?: string[];
  multiple?: boolean;
}
export interface Widget {
  id: string;
  name: string;
  description: string;
  // What its picture in lists is of, such as chart
  icon?: string;
  // The kinds of space it is made for
  sizes: string[];
  // Of its card, when it isn't white
  color?: string;
  // What its accent_color is that of, such as Chart, if it has any
  accent?: string;
  // It covers its card, leaving nothing to color
  edge?: boolean;
  settings: WidgetSetting[];
  // Where it is from, if it didn't come with the server
  from?: WidgetOrigin['from'];
}
export interface PageLayout {
  id: string;
  photo: boolean;
  zones: string[];
  // The kind of space each zone is
  sizes: Record<string, string>;
  // What there is to set for a page of it as a whole
  settings?: WidgetSetting[];
}

export const getWidgets = async (): Promise<{
  widgets: Widget[];
  layouts: PageLayout[];
  home_assistant?: boolean;
}> => (await api.get('widgets')).data;

// Widgets people add to the server.
export interface WidgetOrigin {
  from: 'github' | 'zip' | 'copy' | 'folder' | 'agent';
  // The one it is a copy of
  of?: string;
  repo?: string;
  ref?: string;
  folder?: string;
  commit?: string;
}
export interface AddedWidget extends Widget {
  version: string;
  origin: WidgetOrigin;
  // What it gets to see, in words
  reads: string[];
  // The names of the pages it is on
  pages: string[];
}
export interface WidgetPicture {
  size: string;
  // A JPEG in base64
  image: string;
  problems?: string[];
}
export interface LookedAtWidget {
  widget: Widget & { version: string };
  reads: string[];
  origin: WidgetOrigin;
  // The one it would replace
  installed?: AddedWidget;
  broken?: boolean; // That one can't be used
  pictures?: WidgetPicture[];
}
// A zip, or an address on GitHub with the commit that was looked at
export type WidgetFrom = { file: File } | { url: string; commit?: string };

const sendWidget = async (
  what: string,
  from: WidgetFrom,
  flag: { draw?: boolean; replace?: boolean }
) => {
  if (!('file' in from))
    return (await api.post(`widgets/${what}`, { ...from, ...flag })).data;
  const form = new FormData();
  form.append('file', from.file);
  for (const [name, on] of Object.entries(flag)) form.append(name, String(on));
  return (await api.post(`widgets/${what}`, form)).data;
};

export const getAddedWidgets = async (): Promise<{
  widgets: AddedWidget[];
  broken: { id: string; error: string }[];
}> => (await api.get('widgets/installed')).data;

// What it is, without installing it. Its code runs only to draw it.
export const lookAtWidget = (
  from: WidgetFrom,
  draw = false
): Promise<LookedAtWidget> => sendWidget('look', from, { draw });

export const installWidget = (
  from: WidgetFrom,
  replace = false
): Promise<AddedWidget> => sendWidget('install', from, { replace });

export const copyWidget = async (
  of: string,
  id: string,
  name: string
): Promise<AddedWidget> =>
  (await api.post(`widgets/${of}/copy`, { id, name })).data;

export const getWidgetZip = async (id: string): Promise<Blob> =>
  (await api.get(`widgets/${id}/zip`, { responseType: 'blob' })).data;

export const getWidgetPictures = async (id: string): Promise<WidgetPicture[]> =>
  (await api.get(`widgets/${id}/pictures`)).data;

// Whether GitHub has a newer one, and its commit
export const getWidgetUpdate = async (
  id: string
): Promise<{ commit: string; newer: boolean }> =>
  (await api.get(`widgets/${id}/update`)).data;

export const removeWidget = async (id: string) => {
  await api.delete(`widgets/${id}`);
};

export const getPages = async (): Promise<Page[]> =>
  (await api.get('pages')).data ?? [];

// Adds a page, or changes the one with that id.
export const savePage = async ({
  id,
  ...page
}: PageContent & { name: string; id?: number }): Promise<Page> =>
  (await (id ? api.put(`pages/${id}`, page) : api.post('pages', page))).data;

// A page as HTML, to change it freely from there
export const pageAsHtml = async (page: PageContent): Promise<string> =>
  (await api.post('pages/html', page)).data.html;

export const deletePage = async (id: number) => {
  await api.delete(`pages/${id}`);
};

// Has the frame show a page now.
export const showPage = async (deviceId: number, pageId: number) => {
  await api.post(`devices/${deviceId}/push`, { page_id: pageId });
};

export interface HomeEntity {
  id: string;
  name: string;
}
// What there is in Home Assistant of these kinds, or of all.
export const getHomeEntities = async (
  domains: string[] = []
): Promise<{ connected: boolean; entities: HomeEntity[] }> =>
  (
    await api.get('home-assistant/entities', {
      params: domains.length ? { domain: domains.join(',') } : {},
    })
  ).data;

// What AI Generation makes, and with what
export interface AiSettings {
  provider: string;
  model: string;
  prompt: string;
}

// One schedule's own photo source (the frame's rotate_schedules id).
export interface ScheduleBinding {
  schedule_id: string;
  source: string;
  image_connection_id: number | null;
  rotation_order: string;
  // null for what the frame is set to
  collage?: boolean | null;
  // What AI Generation makes for it; all '' when that is the frame's
  ai_provider?: string;
  ai_model?: string;
  ai_prompt?: string;
  // Its own web addresses; empty when those are the frame's
  image_urls?: string[];
  // Its page with the source 'page', kept with another one
  page_id?: number | null;
}

// Binds a schedule to a source, or back to the frame's settings with ''.
// Without ai, imageUrls or collage it keeps what it has of its own; an empty
// one clears that.
export const setScheduleBinding = async (
  deviceId: number,
  scheduleId: string,
  source: string,
  imageConnectionId: number | null = null,
  rotationOrder = 'random',
  ai?: AiSettings,
  imageUrls?: string[],
  pageId?: number | null,
  spots?: Spots,
  collage?: boolean
) => {
  const response = await api.put(
    `/devices/${deviceId}/schedules/${scheduleId}`,
    {
      source,
      image_connection_id: imageConnectionId,
      rotation_order: rotationOrder,
      ...(ai && {
        ai_provider: ai.provider,
        ai_model: ai.model,
        ai_prompt: ai.prompt,
      }),
      ...(imageUrls && { image_urls: imageUrls }),
      ...(pageId !== undefined && { page_id: pageId }),
      ...(spots && { page_spots: spots }),
      ...(collage !== undefined && { collage }),
    }
  );
  return response.data;
};

export const getScheduleAlbums = async (
  deviceId: number,
  scheduleId: string,
  source: string
): Promise<number[]> => {
  const response = await api.get(
    `/devices/${deviceId}/schedules/${scheduleId}/albums?source=${source}`
  );
  return response.data?.album_ids || [];
};

export const setScheduleAlbums = async (
  deviceId: number,
  scheduleId: string,
  source: string,
  albumIds: number[]
) => {
  await api.put(`/devices/${deviceId}/schedules/${scheduleId}/albums`, {
    source,
    album_ids: albumIds,
  });
};

export const getDeviceConfig = async (id: number) => {
  const response = await api.get(`/devices/${id}/config`);
  return response.data;
};

export const updateDeviceConfig = async (
  id: number,
  config: Record<string, unknown>
) => {
  const response = await api.put(`/devices/${id}/config`, config);
  return response.data;
};

export const listPhotos = async (
  source?: string,
  limit?: number,
  offset?: number
) => {
  const params: any = {};
  if (source) params.source = source;
  if (limit) params.limit = limit;
  if (offset) params.offset = offset;
  const response = await api.get('gallery/photos', { params });
  return response.data;
};

export const deletePhoto = async (id: number) => {
  const response = await api.delete(`/gallery/photos/${id}`);
  return response.data;
};

export const updateAccount = async (
  oldPassword: string,
  newUsername?: string,
  newPassword?: string
) => {
  const response = await api.post('auth/account', {
    old_password: oldPassword,
    new_username: newUsername,
    new_password: newPassword,
  });
  return response.data;
};

export const listSessions = async () => {
  const response = await api.get('auth/sessions');
  return response.data;
};

export const revokeSession = async (id: number) => {
  const response = await api.delete(`/auth/sessions/${id}`);
  return response.data;
};

// Regenerate the JWT signing secret. Invalidates ALL tokens (the caller is
// signed out and every device token must be regenerated).
export const rotateJWTSecret = async () => {
  const response = await api.post('auth/rotate-secret');
  return response.data;
};

export interface WeatherPlace {
  name: string;
  region: string;
  country: string;
  lat: number;
  lon: number;
}

// The towns called something like name, the likeliest first.
export const findPlaces = async (name: string): Promise<WeatherPlace[]> =>
  (await api.get('weather/places', { params: { q: name } })).data ?? [];

// A frame's size and layout settings, saved or not, named as in Device.
export type LayoutSettings = Pick<
  Device,
  | 'width'
  | 'height'
  | 'orientation'
  | 'layout'
  | 'display_mode'
  | 'background_color'
  | 'show_date'
  | 'show_photo_date'
  | 'date_format'
  | 'show_weather'
  | 'show_calendar'
  | 'max_calendar_events'
  | 'display_type'
>;

// The HTML the server would make the frame's picture from, without the photo.
export const previewLayout = async (
  settings: LayoutSettings,
  // Base64, for cover to keep its faces in view
  photo?: string
): Promise<{
  html: string;
  width: number;
  height: number;
}> => (await api.post('layout-preview', { ...settings, photo })).data;

// A page as a frame would show it. Without fresh, old tells that it was drawn
// a while ago.
export const previewPage = async (
  settings: LayoutSettings,
  page: PageContent,
  fresh: boolean
): Promise<{
  image: string; // A JPEG in base64
  width: number;
  height: number;
  boxes: PageBox[]; // Those below others first
  items?: PageItem[]; // What the boxes are of, on a page of HTML
  unseen?: string[]; // The ids of those that take no space there
  old: boolean;
}> => (await api.post('layout-preview', { ...settings, page, fresh })).data;

// What a photo sent to a frame that shows a page would look like there; page is
// '' if the frame would show it by itself. The photo is one on the server, or a
// JPEG in base64.
export const previewPush = async (
  deviceID: number,
  photo: { image_id: number } | { photo: string },
  fresh: boolean
): Promise<{ page: string; image?: string; old?: boolean }> =>
  (await api.post(`devices/${deviceID}/push/preview`, { ...photo, fresh }))
    .data;

// Has the server make a picture with its API key. It keeps none.
export const createPicture = async (request: {
  provider: string;
  model: string;
  prompt: string;
  orientation: string;
}): Promise<Blob> => {
  try {
    return (await api.post('ai/generate', request, { responseType: 'blob' }))
      .data;
  } catch (e: any) {
    // What went wrong comes as the picture would
    if (e?.response?.data instanceof Blob) {
      try {
        e.response.data = JSON.parse(await e.response.data.text());
      } catch {
        // Not from the server itself
      }
    }
    throw e;
  }
};

// Where cover crops a photo (JPEG in base64) to a shape: the share of
// what is cut off that is cut off at the left and at the top.
export const cropPosition = async (
  photo: string,
  width: number,
  height: number
): Promise<{ x: number; y: number }> =>
  (await api.post('crop-position', { photo, width, height })).data;
