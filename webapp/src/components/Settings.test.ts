import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import Settings from './Settings.vue';
import { useAuthStore } from '../stores/auth';
import { useSnackbar } from '../composables/useSnackbar';
import { useFramePasswordPrompt } from '../composables/useFramePasswordPrompt';
import {
  click,
  fakeBackend,
  findButton,
  flushPromises,
  freshPinia,
  inputByLabel,
  mountWithVuetify,
  typeInto,
} from '../test/helpers';

let wrapper: ReturnType<typeof mountWithVuetify>;
let backend: ReturnType<typeof fakeBackend>;
const { snackbar } = useSnackbar();

beforeEach(() => {
  snackbar.message = '';
  window.history.replaceState({}, '', '/');
  vi.spyOn(console, 'error').mockImplementation(() => {});
});
afterEach(() => {
  wrapper?.unmount();
  backend?.restore();
  useFramePasswordPrompt().reset();
});

const colorFrame = {
  id: 1,
  name: 'Living Room',
  host: '192.168.1.20',
  width: 800,
  height: 480,
  orientation: 'landscape',
  display_type: 'spectra6',
  board_name: 'reTerminal E1002',
  firmware_version: 'v2.21.0',
  battery_level: 64,
  created_at: '',
};
const grayFrame = {
  ...colorFrame,
  id: 2,
  name: 'Study',
  display_type: 'gc16',
  board_name: 'E1001',
};

// As the server answers: the stored settings as JSON, each left out while
// empty.
const deviceConfig = (cfg: Record<string, any>, palette?: any) => ({
  config: cfg,
  ...(palette ? { color_palette: palette } : {}),
});

function routes(over: Record<string, any> = {}) {
  return {
    'GET settings': { data: { has_openai_api_key: true } },
    'POST settings': { data: {} },
    'GET devices': { data: [colorFrame, grayFrame] },
    'GET albums': { data: [] },
    'GET connections': { data: [] },
    'GET gallery/photos': { data: { photos: [], total: 0 } },
    'GET auth/sessions': { data: [] },
    'GET auth/tokens': { data: [] },
    'GET devices/1/config': {
      data: deviceConfig(
        {
          rotate_cron: ['0 */6 *'],
          auto_rotate: true,
          timezone: 'CET-1CEST,M3.5.0,M10.5.0/3',
        },
        { black: { r: 1, g: 2, b: 3 } }
      ),
    },
    'GET devices/2/config': {
      data: deviceConfig(
        { rotate_cron: ['0 */12 *'] },
        { black_y: 0.0120000001, white_y: 0.899999976, gamma: 1.5 }
      ),
    },
    'GET devices/1/albums': { data: { album_ids: [] } },
    'GET devices/2/albums': { data: { album_ids: [] } },
    'PUT devices/1': { data: {} },
    'PUT devices/2': { data: {} },
    'PUT devices/1/config': { data: { push_result: 'synced' } },
    'PUT devices/2/config': { data: { push_result: 'offline' } },
    'PUT devices/1/albums': { data: {} },
    'PUT devices/2/albums': { data: {} },
    ...over,
  };
}

async function mountSettings(over: Record<string, any> = {}) {
  backend = fakeBackend(routes(over));
  const pinia = freshPinia();
  useAuthStore().setToken('tok');
  wrapper = mountWithVuetify(Settings, { pinia });
  await flushPromises();
}

const editButton = (row: number) =>
  document.querySelectorAll('button[title="Edit Device"]')[row] as HTMLElement;
const tab = (name: string) =>
  Array.from(document.querySelectorAll('.v-tab')).find(
    (t) => (t.textContent || '').trim() === name
  ) as HTMLElement | undefined;

describe('Settings device list', () => {
  it('lists the frames with model, version, battery and a grayscale badge', async () => {
    await mountSettings();
    const rows = Array.from(document.querySelectorAll('tbody tr')).map((r) =>
      (r.textContent || '').replace(/\s+/g, ' ').trim()
    );
    expect(rows[0]).toContain('Living Room');
    expect(rows[0]).toContain('reTerminal E1002');
    expect(rows[0]).toContain('v2.21.0');
    expect(rows[0]).toContain('64%');
    expect(rows[0]).not.toContain('Grayscale');
    expect(rows[1]).toContain('Grayscale');
  });

  it('badges a black and white frame as grayscale', async () => {
    await mountSettings({
      'GET devices': {
        data: [colorFrame, { ...grayFrame, id: 3, display_type: 'bw' }],
      },
    });
    const rows = Array.from(document.querySelectorAll('tbody tr')).map(
      (r) => r.textContent || ''
    );
    expect(rows[1]).toContain('Grayscale');
  });

  it('needs a host before adding a frame', async () => {
    await mountSettings();
    await click(findButton('Add Device'));
    await click(findButton('Add', '.v-dialog'));
    expect(snackbar.message).toBe('Host is required');
    expect(backend.calls('POST devices')).toHaveLength(0);
  });

  it('adds a frame with its password and reopens it to edit', async () => {
    await mountSettings({
      'POST devices': { data: { id: 1 } },
    });
    await click(findButton('Add Device'));
    await typeInto(inputByLabel('Device Host / IP'), '192.168.1.20');
    await click(inputByLabel('This frame requires a password'));
    await typeInto(inputByLabel('Frame password'), 'pw');
    await click(findButton('Add', '.v-dialog'));
    expect(backend.calls('POST devices')[0].body).toMatchObject({
      host: '192.168.1.20',
      http_password: 'pw',
      layout: 'photo_overlay',
      display_mode: 'cover',
    });
    expect(snackbar.message).toBe(
      'Device added. Fetched settings from device.'
    );
    expect(tab('General')).toBeTruthy();
  });
});

describe('Settings device dialog', () => {
  it('a color frame offers the palette and saves the six colors', async () => {
    await mountSettings();
    await click(editButton(0));
    expect(tab('Palette')).toBeTruthy();
    expect(tab('Grayscale')).toBeUndefined();
    await click(findButton('Save', '.v-dialog'));
    const put = backend.calls('PUT devices/1/config')[0].body;
    expect(Object.keys(put.color_palette)).toEqual([
      'black',
      'white',
      'yellow',
      'red',
      'blue',
      'green',
    ]);
    expect(put.color_palette.black).toEqual({ r: 1, g: 2, b: 3 });
    expect(put.config).toMatchObject({
      device_name: 'Living Room',
      auto_rotate: true,
      rotate_cron: ['0 */6 *'],
      timezone: 'CET-1CEST,M3.5.0,M10.5.0/3',
    });
    // Cron firmware gets no legacy interval or quiet hours.
    expect(put.config).not.toHaveProperty('rotate_interval');
    expect(put.config).not.toHaveProperty('sleep_schedule_enabled');
    expect(snackbar.message).toBe('Device saved and config pushed to device.');
  });

  it('a grayscale frame offers calibration and saves the luminance endpoints', async () => {
    await mountSettings();
    await click(editButton(1));
    expect(tab('Grayscale')).toBeTruthy();
    expect(tab('Palette')).toBeUndefined();
    await click(tab('Grayscale')!);
    // Stored float32 values show rounded.
    expect(inputByLabel('Black luminance (Y)').value).toBe('0.012');
    expect(inputByLabel('White luminance (Y)').value).toBe('0.9');
    await typeInto(inputByLabel('White luminance (Y)'), '0.7');
    await click(findButton('Save', '.v-dialog'));
    expect(backend.calls('PUT devices/2/config')[0].body.color_palette).toEqual(
      {
        black_y: 0.012,
        white_y: 0.7,
        gamma: 1.5,
      }
    );
    expect(snackbar.message).toBe(
      'Device saved. Device is offline — config will sync on next image fetch.'
    );
  });

  it('a black and white frame gets the grayscale tab, not the palette', async () => {
    await mountSettings({
      'GET devices': {
        data: [colorFrame, { ...grayFrame, display_type: 'bw' }],
      },
    });
    await click(editButton(1));
    expect(tab('Grayscale')).toBeTruthy();
    expect(tab('Palette')).toBeUndefined();
  });

  it('a frame on its own hotspot says it cannot reach the server (#90)', async () => {
    await mountSettings({
      'GET devices/1/config': {
        data: deviceConfig({ rotate_cron: ['0 */6 *'], wifi_mode: 'hotspot' }),
      },
    });
    await click(editButton(0));
    expect(document.body.textContent).toContain(
      "runs its own WiFi hotspot and can't reach this server"
    );
  });

  it('auto rotate off hides the schedule and the image source', async () => {
    await mountSettings({
      'GET devices/1/config': {
        data: deviceConfig({ rotate_cron: ['0 */6 *'], auto_rotate: false }),
      },
    });
    await click(editButton(0));
    await click(tab('Auto Rotate')!);
    expect(document.body.textContent).not.toContain('Schedule 1');
    expect(document.body.textContent).not.toContain('Image source');
    const toggle = inputByLabel('Enable Auto-Rotate');
    await click(toggle);
    expect(document.body.textContent).toContain('Schedule 1');
    expect(document.body.textContent).toContain('Image source');
  });

  it("the time zone's browser and rule buttons sit in its field", async () => {
    await mountSettings({
      'GET devices/1/config': {
        data: deviceConfig({ rotate_cron: ['0 */6 *'] }),
      },
    });
    await click(editButton(0));
    const field = inputByLabel('Time zone').closest('.v-field') as HTMLElement;
    expect(
      field.querySelector('[aria-label="Advanced: POSIX TZ rule"]')
    ).toBeTruthy();
    expect(
      field.querySelector('[aria-label^="Use this browser\'s time zone"]')
    ).toBeTruthy();
    await click(
      field.querySelector(
        '[aria-label="Advanced: POSIX TZ rule"]'
      ) as HTMLElement
    );
    expect(inputByLabel('POSIX TZ rule')).toBeTruthy();

    // Enter on the button is the button's, not the zone list's
    const pencil = field.querySelector(
      '[aria-label="Advanced: POSIX TZ rule"]'
    ) as HTMLElement;
    pencil.dispatchEvent(
      new KeyboardEvent('keydown', { key: 'Enter', bubbles: true })
    );
    await flushPromises();
    expect(document.querySelector('.v-autocomplete--active-menu')).toBeNull();
  });

  it('neither shows nor sends the mirror setting older firmware reports', async () => {
    await mountSettings({
      'GET devices/1/config': {
        data: deviceConfig({
          rotate_cron: ['0 */6 *'],
          display_mirror: true,
          auto_update: false,
        }),
      },
    });
    await click(editButton(0));
    const advanced = Array.from(
      document.querySelectorAll('.v-expansion-panel-title')
    ).find((t) => (t.textContent || '').includes('Advanced')) as HTMLElement;
    await click(advanced);
    // The panel is open: the auto update switch the firmware reports renders.
    expect(document.body.textContent).toContain(
      'Update firmware automatically'
    );
    expect(document.body.textContent).not.toContain('Mirror');
    await click(findButton('Save', '.v-dialog'));
    const config = backend.calls('PUT devices/1/config')[0].body.config;
    expect(config).not.toHaveProperty('display_mirror');
    expect(config).toHaveProperty('auto_update', false);
  });

  it('sends a legacy interval to firmware without cron support', async () => {
    await mountSettings({
      'GET devices/1/config': {
        data: deviceConfig({
          rotate_interval: 3600,
          sleep_schedule_enabled: true,
          sleep_schedule_start: 1320,
          sleep_schedule_end: 360,
        }),
      },
    });
    await click(editButton(0));
    await click(findButton('Save', '.v-dialog'));
    const config = backend.calls('PUT devices/1/config')[0].body.config;
    expect(config.rotate_interval).toBe(3600);
    expect(config).not.toHaveProperty('rotate_cron');
    expect(config).toMatchObject({
      sleep_schedule_enabled: true,
      sleep_schedule_start: 1320,
      sleep_schedule_end: 360,
    });
  });

  it('refuses to save a weather overlay without coordinates', async () => {
    await mountSettings();
    await click(editButton(0));
    await click(tab('Auto Rotate')!);
    await click(inputByLabel('Show Weather'));
    await click(findButton('Save', '.v-dialog'));
    expect(snackbar.message).toBe(
      'Latitude and Longitude are required for weather'
    );
    expect(backend.calls('PUT devices/1')).toHaveLength(0);
  });

  it('asks how many calendar events to show only while the calendar is on', async () => {
    const calendarAccount = {
      id: 5,
      source: 'google_calendar',
      name: 'Home',
      enabled: true,
      connected: true,
      config: {},
      created_at: '',
    };
    await mountSettings({
      'GET devices': { data: [{ ...colorFrame, max_calendar_events: 7 }] },
      'GET connections': { data: [calendarAccount] },
      'GET connections/5/calendars': { data: [] },
    });
    await click(editButton(0));
    await click(tab('Auto Rotate')!);
    const label = 'Calendar events to show';
    expect(() => inputByLabel(label)).toThrow();
    await click(inputByLabel('Show Google Calendar Events'));
    const shown = () =>
      inputByLabel(label)
        .closest('.v-field')!
        .querySelector('.v-select__selection-text')?.textContent;
    expect(shown()).toBe('7');

    const vm = wrapper.vm as any;
    vm.$.setupState.editingDevice.max_calendar_events = 0;
    await flushPromises();
    expect(shown()).toBe('Automatic');
    await click(findButton('Save', '.v-dialog'));
    expect(backend.calls('PUT devices/1')[0].body).toMatchObject({
      show_calendar: true,
      max_calendar_events: 0,
    });
  });

  it('asks for the rotation order of a synced photo source and saves it', async () => {
    await mountSettings({
      'GET devices': {
        data: [
          { ...colorFrame, source: 'gallery', rotation_order: 'newest_first' },
        ],
      },
      'GET devices/1/config': {
        data: deviceConfig({ auto_rotate: true, rotation_mode: 'url' }),
      },
    });
    await click(editButton(0));
    await click(tab('Auto Rotate')!);
    const shown = () =>
      inputByLabel('Rotation order')
        .closest('.v-field')!
        .querySelector('.v-select__selection-text')?.textContent;
    expect(shown()).toBe('By date taken, newest first');

    const vm = wrapper.vm as any;
    vm.$.setupState.editingDevice.rotation_order = 'random';
    await flushPromises();
    expect(shown()).toBe('Random, every photo once before any repeats');
    await click(findButton('Save', '.v-dialog'));
    expect(backend.calls('PUT devices/1')[0].body).toMatchObject({
      source: 'gallery',
      rotation_order: 'random',
    });
  });

  it('has no rotation order for a generated source', async () => {
    await mountSettings({
      'GET devices': { data: [{ ...colorFrame, source: 'fractal' }] },
      'GET devices/1/config': {
        data: deviceConfig({ auto_rotate: true, rotation_mode: 'url' }),
      },
    });
    await click(editButton(0));
    await click(tab('Auto Rotate')!);
    expect(() => inputByLabel('Rotation order')).toThrow();
  });

  it('renaming a .local frame renames its host', async () => {
    await mountSettings({
      'GET devices': { data: [{ ...colorFrame, host: 'living-room.local' }] },
    });
    await click(editButton(0));
    await typeInto(inputByLabel('Device Name'), 'Guest Room 2');
    expect(inputByLabel('Host / IP').value).toBe('guest-room-2.local');
    await click(findButton('Save', '.v-dialog'));
    expect(backend.calls('PUT devices/1')[0].body).toMatchObject({
      name: 'Guest Room 2',
      host: 'guest-room-2.local',
    });
  });

  it('a negative shadow boost (compressed shadows) loads and saves as is', async () => {
    await mountSettings({
      'GET devices/1/config': {
        data: {
          ...deviceConfig({ rotate_cron: ['0 */6 *'] }),
          processing_settings: { toneMode: 'scurve', shadowBoost: -0.5 },
        },
      },
    });
    await click(editButton(0));
    await click(tab('Processing')!);
    const slider = Array.from(document.querySelectorAll('.v-slider')).find(
      (s) => s.querySelector('.v-label')?.textContent?.trim() === 'Shadow Boost'
    )!;
    const thumb = slider.querySelector('[role="slider"]')!;
    expect(thumb.getAttribute('aria-valuemin')).toBe('-1');
    expect(thumb.getAttribute('aria-valuenow')).toBe('-0.5');
    await click(findButton('Save', '.v-dialog'));
    const put = backend.calls('PUT devices/1/config')[0].body;
    expect(put.processing_settings.shadowBoost).toBe(-0.5);
  });

  it('switching the AI provider picks its default model', async () => {
    await mountSettings();
    await click(editButton(0));
    await click(tab('AI Generation')!);
    const vm = wrapper.vm as any;
    vm.$.setupState.editingDevice.ai_provider = 'google';
    await flushPromises();
    vm.$.setupState.editingDevice.ai_provider = 'openai';
    await flushPromises();
    await click(findButton('Save', '.v-dialog'));
    expect(backend.calls('PUT devices/1')[0].body).toMatchObject({
      ai_provider: 'openai',
      ai_model: 'gpt-image-2.6-flare',
    });
  });

  it('removes a frame after confirming', async () => {
    await mountSettings({ 'DELETE devices/2': { data: {} } });
    await click(
      document.querySelectorAll(
        'button[title="Delete Device"]'
      )[1] as HTMLElement
    );
    await click(findButton('Confirm'));
    expect(backend.calls('DELETE devices/2')).toHaveLength(1);
    expect(snackbar.message).toBe('Device removed');
  });
});

describe('Settings secrets', () => {
  it('shows a stored AI key as unchanged and removes it on request', async () => {
    window.location.hash = '#src=ai_generation';
    await mountSettings();
    const key = inputByLabel('OpenAI API Key');
    expect(key.placeholder).toBe('(unchanged)');
    expect(inputByLabel('Google Gemini API Key').placeholder).toBe('');
    const remove = key
      .closest('.v-input')!
      .querySelector('.mdi-delete-outline') as HTMLElement;
    await click(remove);
    await click(findButton('Confirm'));
    const post = backend.calls('POST settings')[0].body;
    expect(post.clear).toEqual(['openai_api_key']);
    expect(snackbar.message).toBe('Key removed');
    expect(inputByLabel('OpenAI API Key').placeholder).toBe('');
  });

  it('sends a typed key once and then forgets it', async () => {
    window.location.hash = '#src=ai_generation';
    await mountSettings();
    await typeInto(inputByLabel('Google Gemini API Key'), 'AIza-new');
    await click(findButton('Save API Keys'));
    expect(backend.calls('POST settings')[0].body.settings.google_api_key).toBe(
      'AIza-new'
    );
    expect(inputByLabel('Google Gemini API Key').value).toBe('');
    expect(inputByLabel('Google Gemini API Key').placeholder).toBe(
      '(unchanged)'
    );
  });
});

describe('Settings URL proxy', () => {
  it('shows the empty-state row once the last source is deleted', async () => {
    window.location.hash = '#src=url';
    // The server lists one source, then (after the delete) none: null.
    let listed = 0;
    await mountSettings({
      'GET gallery/urls': () => ({
        data:
          listed++ === 0
            ? [{ id: 7, url: 'http://cam/snap.jpg', device_ids: null }]
            : null,
      }),
      'DELETE gallery/urls/7': { data: {} },
    });
    expect(document.body.textContent).toContain('http://cam/snap.jpg');
    await click(
      document
        .querySelector('tbody tr .mdi-delete')!
        .closest('button') as HTMLElement
    );
    await click(findButton('Confirm'));
    expect(backend.calls('DELETE gallery/urls/7')).toHaveLength(1);
    expect(backend.calls('GET gallery/urls')).toHaveLength(2);
    expect(document.body.textContent).not.toContain('http://cam/snap.jpg');
    expect(document.body.textContent).toContain('No URL sources added.');
  });
});
