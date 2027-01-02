import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import Settings from './Settings.vue';
import { useAuthStore } from '../stores/auth';
import { newSchedule } from '../utils/schedules';
import { useSnackbar } from '../composables/useSnackbar';
import { useFramePasswordPrompt } from '../composables/useFramePasswordPrompt';
import {
  bodyText,
  click,
  fakeBackend,
  type SeenRequest,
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
// empty. Not yet with the frame, so that Save sends them without an edit.
const deviceConfig = (cfg: Record<string, any>, palette?: any) => ({
  undelivered: true,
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
    'GET devices/1/ota/channel': {
      data: { channel: '', state: 'unsupported' },
    },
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

const openButton = (row: number) =>
  document.querySelectorAll('.frame-tile .open')[row] as HTMLElement;
// Opens the settings of the frame in that row
const edit = async (row: number) => {
  // A dialog that is still closing takes the focus back from the menu
  await vi.waitFor(async () => {
    await click(
      document.querySelectorAll('.frame-tile [aria-label^="More for"]')[row]!
    );
    expect(menuItem('Settings')).toBeTruthy();
  });
  await click(menuItem('Settings'));
};
const tab = (name: string) =>
  Array.from(document.querySelectorAll('.v-tab')).find(
    (t) => (t.textContent || '').trim() === name
  ) as HTMLElement | undefined;

const menuItem = (name: string) =>
  Array.from(document.querySelectorAll('.v-overlay--active .v-list-item')).find(
    (i) => (i.textContent || '').trim() === name
  ) as HTMLElement;

describe('The page', () => {
  const immich = {
    id: 3,
    source: 'immich',
    name: 'Home',
    enabled: true,
    connected: true,
    config: { url: 'http://immich' },
    created_at: '',
  };
  const calendar = { ...immich, id: 5, source: 'google_calendar', name: 'Cal' };
  const withImmich = {
    'GET connections': { data: [immich, calendar] },
    'GET connections/3/sync-status': { data: { running: false } },
    'GET connections/3/count': { data: { count: 0 } },
    'GET connections/3/remote-albums': { data: [] },
  };
  const selected = () =>
    document.querySelector('.v-tab[aria-selected="true"]')?.textContent?.trim();

  it('opens on the frames, with the other tabs beside them', async () => {
    await mountSettings();
    expect(
      Array.from(document.querySelectorAll('.v-tab')).map((t) =>
        t.textContent?.trim()
      )
    ).toEqual(['Frames', 'Photos', 'Pages', 'Create', 'Settings']);
    expect(selected()).toBe('Frames');
    await click(tab('Settings')!);
    expect(document.body.textContent).toContain('Server URL for frames');
    expect(window.location.hash).toBe('#settings');
  });

  it('opens a source, and all of them again on Back', async () => {
    await mountSettings(withImmich);
    await click(tab('Photos')!);
    const box = (key: string) =>
      document.querySelector(`[data-source="${key}"]`) as HTMLElement;
    await click(box('conn:3'));
    expect(window.location.hash).toBe('#photos/conn:3');
    expect(box('conn:3')).toBeNull();
    expect(
      backend
        .calls('GET gallery/photos')
        .some((c) => c.query.connection_id === '3' && c.query.limit === '48')
    ).toBe(true);
    // As the browser does it
    window.location.hash = '#photos';
    window.dispatchEvent(new HashChangeEvent('hashchange'));
    await flushPromises();
    expect(box('conn:3')).not.toBeNull();
  });

  it('shows all sources when the one in the address is gone', async () => {
    window.location.hash = '#photos/conn:9';
    await mountSettings(withImmich);
    expect(document.querySelector('[data-source="gallery"]')).not.toBeNull();
    expect(window.location.hash).toBe('#photos');
  });

  it('opens what a Google sign-in was for', async () => {
    window.history.replaceState({}, '', '/?tab=calendar&connection=5');
    await mountSettings(withImmich);
    expect(selected()).toBe('Settings');
    expect(tab('Calendar')!.getAttribute('aria-selected')).toBe('true');
    expect(window.location.search).toBe('');
    wrapper.unmount();
    backend.restore();

    window.history.replaceState({}, '', '/?source=google&connection=3');
    await mountSettings(withImmich);
    expect(selected()).toBe('Photos');
    expect(window.location.hash).toBe('#photos/conn:3');
    expect(window.location.search).toBe('');
  });

  it('says when the frames could not be read, and tries again', async () => {
    let up = false;
    await mountSettings({
      'GET devices': () =>
        up ? { data: [colorFrame] } : { status: 500, data: {} },
    });
    expect(document.body.textContent).toContain("Couldn't load the frames");
    expect(document.body.textContent).not.toContain('No frames yet');
    up = true;
    await click(findButton('Try again'));
    expect(document.querySelectorAll('.frame-tile')).toHaveLength(1);
    expect(document.body.textContent).not.toContain("Couldn't load");
  });

  it('reads the frames again when they come back into view', async () => {
    await mountSettings();
    expect(backend.calls('GET devices')).toHaveLength(1);
    await click(tab('Photos')!);
    expect(backend.calls('GET devices')).toHaveLength(1);
    await click(tab('Frames')!);
    expect(backend.calls('GET devices')).toHaveLength(2);
    // Not under the dialog, where a frame is being edited
    await edit(0);
    document.dispatchEvent(new Event('visibilitychange'));
    await flushPromises();
    expect(backend.calls('GET devices')).toHaveLength(2);
  });
});

describe('Settings device list', () => {
  it('shows which frames are up, and keeps up with them', async () => {
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] });
    try {
      let online = true;
      const seen_at = new Date(Date.now() - 2 * 3600 * 1000).toISOString();
      await mountSettings({
        'GET devices': () => ({
          data: [
            { ...colorFrame, online, seen_at },
            { ...grayFrame, seen_at },
            { ...grayFrame, id: 3 },
          ],
        }),
      });
      const tiles = () =>
        Array.from(document.querySelectorAll('.frame-tile')).map(
          (t) => t.textContent || ''
        );
      expect(tiles()[0]).toContain('Online');
      expect(tiles()[1]).toContain('Last seen 2 hours ago');
      expect(tiles()[2]).not.toContain('Last seen');
      online = false;
      vi.advanceTimersByTime(10000);
      await flushPromises();
      expect(tiles()[0]).toContain('Last seen 2 hours ago');
      // Nor while one is asked about, or an answer is still to come
      const asked = () => backend.calls('GET devices').length;
      const before = asked();
      const vm = (wrapper.vm as any).$.setupState;
      void vm.removeDevice(1);
      await flushPromises();
      vi.advanceTimersByTime(10000);
      await flushPromises();
      expect(asked()).toBe(before);
      await click(findButton('Cancel', '.v-dialog'));
      vi.advanceTimersByTime(20000);
      await flushPromises();
      expect(asked()).toBe(before + 1);
      // Not while a frame is edited
      await edit(0);
      const calls = backend.calls('GET devices').length;
      vi.advanceTimersByTime(10000);
      await flushPromises();
      expect(backend.calls('GET devices')).toHaveLength(calls);
    } finally {
      vi.useRealTimers();
    }
  });

  it('lists the frames with model, version, battery and a grayscale badge', async () => {
    await mountSettings();
    const rows = Array.from(document.querySelectorAll('.frame-tile')).map((r) =>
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
    const rows = Array.from(document.querySelectorAll('.frame-tile')).map(
      (r) => r.textContent || ''
    );
    expect(rows[1]).toContain('Grayscale');
  });

  it('needs a host before adding a frame', async () => {
    await mountSettings();
    await click(findButton('Add frame'));
    await click(findButton('Add', '.v-dialog'));
    expect(snackbar.message).toBe('Host is required');
    expect(backend.calls('POST devices')).toHaveLength(0);
  });

  it('adds a frame with its password and reopens it to edit', async () => {
    await mountSettings({
      'POST devices': { data: { id: 1 } },
    });
    await click(findButton('Add frame'));
    await typeInto(inputByLabel('Host / IP'), '192.168.1.20');
    await click(inputByLabel('This frame requires a password'));
    await typeInto(inputByLabel('Frame password'), 'pw');
    await click(findButton('Add', '.v-dialog'));
    expect(backend.calls('POST devices')[0].body).toMatchObject({
      host: '192.168.1.20',
      http_password: 'pw',
      layout: 'photo_overlay',
      display_mode: 'cover',
    });
    expect(snackbar.message).toBe('Frame added, with its settings.');
    expect(tab('General')).toBeTruthy();
  });
});

describe('Settings device dialog', () => {
  it('warns about power only while deep sleep is off', async () => {
    await mountSettings();
    await edit(0);
    await click(tab('Power')!);
    expect(document.body.textContent).not.toContain('Power consumption notice');
    (wrapper.vm as any).$.setupState.deviceConfig.deep_sleep_enabled = false;
    await flushPromises();
    expect(document.body.textContent).toContain('Power consumption notice');
  });

  it('a color frame offers the palette and saves the six colors', async () => {
    await mountSettings();
    await edit(0);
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
    expect(snackbar.message).toBe('Frame saved and its settings sent.');
  });

  it('a four-color frame offers four colors and saves blue and green as black', async () => {
    await mountSettings({
      'GET devices': { data: [{ ...colorFrame, display_type: 'bwry' }] },
    });
    await edit(0);
    await click(tab('Palette')!);
    expect(document.body.querySelectorAll('.color-swatch')).toHaveLength(4);
    await click(findButton('Save', '.v-dialog'));
    const { color_palette } = backend.calls('PUT devices/1/config')[0].body;
    const black = { r: 1, g: 2, b: 3 };
    expect(color_palette).toMatchObject({ black, blue: black, green: black });
  });

  it('a grayscale frame offers calibration and saves the luminance endpoints', async () => {
    await mountSettings();
    await edit(1);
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
      'Frame saved. It is offline and gets its settings with its next picture.'
    );
  });

  it('a black and white frame gets the grayscale tab, not the palette', async () => {
    await mountSettings({
      'GET devices': {
        data: [colorFrame, { ...grayFrame, display_type: 'bw' }],
      },
    });
    await edit(1);
    expect(tab('Grayscale')).toBeTruthy();
    expect(tab('Palette')).toBeUndefined();
  });

  it('a frame on its own hotspot says it cannot reach the server (#90)', async () => {
    await mountSettings({
      'GET devices/1/config': {
        data: deviceConfig({ rotate_cron: ['0 */6 *'], wifi_mode: 'hotspot' }),
      },
    });
    await edit(0);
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
    await edit(0);
    await click(tab('Auto rotate')!);
    expect(document.body.textContent).not.toContain('Schedule 1');
    expect(document.body.textContent).not.toContain('Pictures');
    const toggle = inputByLabel('Auto rotate');
    await click(toggle);
    expect(document.body.textContent).toContain('Schedule 1');
    expect(document.body.textContent).toContain('Pictures');
  });

  it("the time zone's browser and rule buttons sit in its field", async () => {
    await mountSettings({
      'GET devices/1/config': {
        data: deviceConfig({ rotate_cron: ['0 */6 *'] }),
      },
    });
    await edit(0);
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

  it('explains how to recheck the original frame when its identity is unverified', async () => {
    await mountSettings({
      'GET devices/1/ota/channel': {
        data: { channel: '', pending: '', state: 'unverified' },
      },
    });
    await edit(0);
    await click(tab('Firmware')!);
    expect(document.body.textContent).toContain(
      'Reopen these settings while the original frame is awake'
    );
    expect(document.body.textContent).not.toContain('Release channel');
  });

  it('keeps channel changes separate from Save and lets the owner cancel a queued change', async () => {
    const status = {
      host: colorFrame.host,
      device_id: 'abc',
      channel: 'stable',
      pending: '',
      state: 'offline',
    };
    await mountSettings({
      'GET devices/1/ota/channel': { data: status },
      'PUT devices/1/ota/channel': { data: { ...status, pending: 'dev' } },
      'DELETE devices/1/ota/channel': {
        data: { ...status, state: 'cancelled' },
      },
    });
    await edit(0);
    await click(tab('Firmware')!);
    const selector = wrapper
      .findComponent({ name: 'ReleaseChannel' })
      .findComponent({ name: 'VSelect' });
    expect(selector.props('modelValue')).toBe('stable');
    expect(document.body.textContent).toContain('use Check and Install');
    expect(backend.calls('GET devices/1/ota/channel')[0].query.host).toBe(
      colorFrame.host
    );
    selector.vm.$emit('update:modelValue', 'dev');
    await flushPromises();
    expect(backend.calls('PUT devices/1/ota/channel')[0].body).toEqual({
      host: colorFrame.host,
      device_id: 'abc',
      channel: 'dev',
    });
    expect(document.body.textContent).toContain('Queued channel: Dev');
    expect(selector.props('modelValue')).toBe('stable');
    await click(findButton('Cancel change', '.v-dialog'));
    expect(backend.calls('DELETE devices/1/ota/channel')[0].body.channel).toBe(
      'dev'
    );
    expect(document.body.textContent).not.toContain('Queued channel');
    await click(findButton('Save', '.v-dialog'));
    const { config } = backend.calls('PUT devices/1/config')[0].body;
    expect(config).not.toHaveProperty('channel');
    expect(config).not.toHaveProperty('ota_channel');
    expect(backend.calls('PUT devices/1/ota/channel')).toHaveLength(1);
  });

  it('says why there is no release channel to choose', async () => {
    await mountSettings({
      'GET devices/1/ota/channel': {
        data: { channel: '', pending: '', state: 'unsupported' },
      },
    });
    await edit(0);
    await click(tab('Firmware')!);
    expect(document.body.textContent).toContain('Current version: v2.21.0');
    expect(document.body.textContent).toContain(
      "This frame's firmware has no release channels."
    );
    // At a host not saved yet there is nothing to ask
    await click(tab('Network')!);
    await typeInto(inputByLabel('Host / IP'), '192.168.1.99');
    await click(tab('Firmware')!);
    expect(document.body.textContent).toContain(
      "Save the frame's new address to see its release channel."
    );
  });

  it('says that a frame that never told its channel is unreachable', async () => {
    await mountSettings({
      'GET devices/1/ota/channel': {
        data: { device_id: '', channel: '', pending: '', state: 'offline' },
      },
    });
    await edit(0);
    await click(tab('Firmware')!);
    expect(document.body.textContent).toContain('Frame unreachable.');
    expect(document.body.textContent).not.toContain('no release channels');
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
    await edit(0);
    await click(tab('Firmware')!);
    // The switch is there as the firmware reports auto_update
    expect(document.body.textContent).toContain(
      'Update firmware automatically'
    );
    expect(document.body.textContent).not.toContain('Mirror');
    expect(document.body.textContent).not.toContain('Release channel');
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
    await edit(0);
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

  it('says what an older app left on the photos, and takes it off', async () => {
    const left = { show_date: true, show_weather: true, show_calendar: true };
    await mountSettings({
      'GET devices': { data: [{ ...colorFrame, ...left }] },
    });
    await edit(0);
    await click(tab('Auto rotate')!);
    expect(bodyText()).toContain(
      'still puts the date, the weather and events on its photos'
    );
    await click(findButton('Remove', '.v-dialog'));
    expect(bodyText()).not.toContain('still puts');
    await click(findButton('Save', '.v-dialog'));
    expect(backend.calls('PUT devices/1')[0].body).toMatchObject({
      show_date: false,
      show_photo_date: false,
      show_weather: false,
      show_calendar: false,
    });
  });

  it('leads from a page to what a frame shows', async () => {
    await mountSettings();
    const vm = (wrapper.vm as any).$.setupState;
    await vm.openRotation(1);
    await flushPromises();
    expect(vm.activeMainTab).toBe('frames');
    expect(window.location.hash).toBe('#frames/1');
    expect(bodyText()).toContain('What this frame shows');
    expect(vm.showEditDeviceDialog).toBe(false);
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
    await edit(0);
    await click(tab('Auto rotate')!);
    const shown = () =>
      inputByLabel('Order')
        .closest('.v-field')!
        .querySelector('.v-select__selection-text')?.textContent;
    expect(shown()).toBe('Newest first');

    const vm = wrapper.vm as any;
    vm.$.setupState.editingDevice.rotation_order = 'random';
    await flushPromises();
    expect(shown()).toBe('Random');
    await click(inputByLabel('Collage'));
    await click(findButton('Save', '.v-dialog'));
    expect(backend.calls('PUT devices/1')[0].body).toMatchObject({
      source: 'gallery',
      rotation_order: 'random',
      enable_collage: true,
    });
  });

  it('has older firmware fetch from this server, a URL or neither', async () => {
    await mountSettings({
      'GET devices/1/config': {
        data: deviceConfig({
          auto_rotate: true,
          rotation_mode: 'url',
          image_url: 'https://x/pic.png',
        }),
      },
    });
    await edit(0);
    await click(tab('Auto rotate')!);
    const vm = (wrapper.vm as any).$.setupState;
    expect(vm.deviceRotationSource).toBe('url');
    expect(inputByLabel('Image URL').value).toBe('https://x/pic.png');
    vm.deviceRotationSource = 'storage';
    await flushPromises();
    expect(() => inputByLabel('Image URL')).toThrow();
    vm.deviceRotationSource = 'server';
    await flushPromises();
    expect(() => inputByLabel('Image URL')).toThrow();
    expect(inputByLabel('Source on this server')).toBeTruthy();
    await click(findButton('Save', '.v-dialog'));
    expect(backend.calls('PUT devices/1/config')[0].body.config).toMatchObject({
      rotation_mode: 'url',
      image_url: expect.stringMatching(/\/image$/),
    });
  });

  it('has no rotation order for a generated source', async () => {
    await mountSettings({
      'GET devices': { data: [{ ...colorFrame, source: 'fractal' }] },
      'GET devices/1/config': {
        data: deviceConfig({ auto_rotate: true, rotation_mode: 'url' }),
      },
    });
    await edit(0);
    await click(tab('Auto rotate')!);
    expect(() => inputByLabel('Order')).toThrow();
  });

  it('edits the Home Assistant URL of a frame that has one', async () => {
    await mountSettings({
      'GET devices/1/config': {
        data: deviceConfig({ ha_url: 'http://old.local:8123' }),
      },
    });
    await edit(0);
    await click(tab('Network')!);
    expect(inputByLabel('Home Assistant URL').value).toBe(
      'http://old.local:8123'
    );
    await typeInto(
      inputByLabel('Home Assistant URL'),
      ' http://ha.local:8123/ '
    );
    await click(findButton('Save', '.v-dialog'));
    expect(backend.calls('PUT devices/1/config')[0].body.config).toHaveProperty(
      'ha_url',
      'http://ha.local:8123'
    );
  });

  it('leaves the Home Assistant URL out for a frame that reports none', async () => {
    await mountSettings({
      'GET devices/1/config': { data: deviceConfig({}) },
    });
    await edit(0);
    await click(tab('Network')!);
    expect(() => inputByLabel('Home Assistant URL')).toThrow();
    await click(findButton('Save', '.v-dialog'));
    expect(
      backend.calls('PUT devices/1/config')[0].body.config
    ).not.toHaveProperty('ha_url');
  });

  it('edits the status update URL of a frame that has one', async () => {
    let config: Record<string, unknown> = { status_url: 'http://old/x' };
    await mountSettings({
      'GET devices/1/config': () => ({ data: deviceConfig(config) }),
    });
    const saved = async () => {
      await click(findButton('Save', '.v-dialog'));
      return backend.calls('PUT devices/1/config').at(-1)!.body.config;
    };
    await edit(0);
    await click(tab('Network')!);
    expect(inputByLabel('Status update URL').value).toBe('http://old/x');
    await typeInto(inputByLabel('Status update URL'), ' http://nas/x ');
    expect(await saved()).toHaveProperty('status_url', 'http://nas/x');

    // Refused before anything is saved
    await edit(0);
    await click(tab('Network')!);
    await typeInto(inputByLabel('Status update URL'), 'nas/x');
    const puts = () =>
      backend.calls('PUT devices/1').length +
      backend.calls('PUT devices/1/config').length;
    const before = puts();
    await click(findButton('Save', '.v-dialog'));
    expect(puts()).toBe(before);
    expect(document.body.textContent).toContain('Must start with http://');
    await typeInto(inputByLabel('Status update URL'), 'http://old/x');

    // Unchanged, it is left out: the server may have filled it in since
    expect(await saved()).not.toHaveProperty('status_url');

    config = {};
    await edit(0);
    await click(tab('Network')!);
    expect(() => inputByLabel('Status update URL')).toThrow();
    expect(await saved()).not.toHaveProperty('status_url');
  });

  it('switches Bluetooth wake of a frame that has it', async () => {
    await mountSettings({
      'GET devices/1/config': {
        data: deviceConfig({ bt_wake_enabled: true }),
      },
    });
    await edit(0);
    await click(tab('Power')!);
    expect(inputByLabel('Bluetooth wake').checked).toBe(true);
    await click(inputByLabel('Bluetooth wake'));
    await click(findButton('Save', '.v-dialog'));
    expect(backend.calls('PUT devices/1/config')[0].body.config).toHaveProperty(
      'bt_wake_enabled',
      false
    );
  });

  it('leaves Bluetooth wake out for a frame that reports none', async () => {
    await mountSettings({
      'GET devices/1/config': { data: deviceConfig({}) },
    });
    await edit(0);
    await click(tab('Power')!);
    expect(() => inputByLabel('Bluetooth wake')).toThrow();
    await click(findButton('Save', '.v-dialog'));
    expect(
      backend.calls('PUT devices/1/config')[0].body.config
    ).not.toHaveProperty('bt_wake_enabled');
  });

  it("never saves one frame's settings to another that failed to load", async () => {
    let broken = true;
    await mountSettings({
      'GET devices': {
        data: [colorFrame, { ...colorFrame, id: 2, name: 'Unreadable' }],
      },
      'GET devices/1/config': {
        data: deviceConfig({ ha_url: 'http://one.local:8123' }),
      },
      'GET devices/2/config': () =>
        broken
          ? { status: 500, data: { error: 'boom' } }
          : { data: deviceConfig({ ha_url: 'http://two.local:8123' }) },
    });
    await edit(0);
    await click(findButton('Cancel', '.v-dialog'));
    await edit(1);
    expect(document.body.textContent).toContain(
      "Couldn't load this frame's settings"
    );
    const saveButton = findButton('Save', '.v-dialog') as HTMLButtonElement;
    expect(saveButton.disabled).toBe(true);
    await (wrapper.vm as any).$.setupState.saveDevice();
    expect(backend.calls('PUT devices/2/config')).toHaveLength(0);

    broken = false;
    await click(findButton('Try again', '.v-dialog'));
    expect(document.body.textContent).not.toContain(
      "Couldn't load this frame's settings"
    );
    await click(findButton('Save', '.v-dialog'));
    expect(backend.calls('PUT devices/2/config')[0].body.config).toHaveProperty(
      'ha_url',
      'http://two.local:8123'
    );
  });

  it('a frame with nothing saved gets defaults, not the last frame edited', async () => {
    await mountSettings({
      'GET devices': {
        data: [colorFrame, { ...colorFrame, id: 2, name: 'New' }],
      },
      'GET devices/1/config': {
        data: {
          ...deviceConfig({}),
          processing_settings: { exposure: 1.7 },
          color_palette: { black: { r: 99, g: 98, b: 97 } },
        },
      },
      'GET devices/2/config': { data: { undelivered: true } },
    });
    await edit(0);
    await click(findButton('Cancel', '.v-dialog'));
    await edit(1);
    await click(findButton('Save', '.v-dialog'));
    const body = backend.calls('PUT devices/2/config')[0].body;
    expect(body.processing_settings.exposure).toBe(1);
    expect(body.color_palette.black).toEqual({ r: 2, g: 2, b: 2 });
  });

  it('a frame that has not said what it is gets no colors made up for it', async () => {
    await mountSettings({
      'GET devices': { data: [{ ...colorFrame, display_type: '' }] },
      'GET devices/1/config': { data: { undelivered: true } },
    });
    await edit(0);
    await click(findButton('Save', '.v-dialog'));
    const put = () => backend.calls('PUT devices/1/config').at(-1)!.body;
    expect(put()).not.toHaveProperty('color_palette');

    // Colors set by hand are kept
    await edit(0);
    (wrapper.vm as any).$.setupState.devicePalette.red = { r: 9, g: 8, b: 7 };
    await click(findButton('Save', '.v-dialog'));
    expect(put().color_palette.red).toEqual({ r: 9, g: 8, b: 7 });
  });

  describe('Save', () => {
    const saveOff = () =>
      (findButton('Save', '.v-dialog') as HTMLButtonElement).disabled;
    // With the frame, so only an edit is left to save
    const delivered = (cfg: Record<string, any>, over = {}) => ({
      'GET devices/1/config': {
        data: {
          ...deviceConfig(cfg),
          undelivered: undefined,
          processing_settings: { exposure: 1.2 },
          ...over,
        },
      },
    });
    const state = () => (wrapper.vm as any).$.setupState;

    it('waits for a change, whichever tabs are looked at', async () => {
      await mountSettings(
        delivered({ rotate_cron: ['0 */6 *'], auto_update: false })
      );
      await edit(0);
      const tabs = Array.from(
        document.querySelectorAll('.v-dialog .v-tab')
      ) as HTMLElement[];
      expect(tabs.map((t) => t.textContent?.trim()).at(-1)).toBe('Firmware');
      for (const t of tabs) {
        await click(t);
        expect(saveOff(), t.textContent!).toBe(true);
      }
      const update = inputByLabel('Update firmware automatically');
      await click(update);
      expect(saveOff()).toBe(false);
      await click(update);
      expect(saveOff()).toBe(true);
      await click(update);
      await click(findButton('Save', '.v-dialog'));
      expect(
        backend.calls('PUT devices/1/config')[0].body.config.auto_update
      ).toBe(true);
    });

    it.each<[string, (s: any) => void]>([
      ['the name', (s) => (s.editingDevice.name = 'Hall')],
      ['the date', (s) => (s.editingDevice.show_date = true)],
      ['the place', (s) => (s.editingDevice.weather_lat = 25)],
      ['a password', (s) => (s.deviceHttpPassword = 'pw')],
      ['a rule', (s) => (s.deviceConfig.rotate_schedules[0].cron = ['0 9 *'])],
      ['the picture style', (s) => (s.deviceProcessing.scaleMode = 'fit')],
      ['a color', (s) => (s.devicePalette.red.r = 7)],
      ['the albums', (s) => (s.deviceGalleryAlbumIds = [3])],
      ['the source', (s) => (s.deviceSourceKey = 'ai_generation')],
    ])('works after a change to %s', async (_, change) => {
      await mountSettings(delivered({ rotate_cron: ['0 */6 *'] }));
      await edit(0);
      expect(saveOff()).toBe(true);
      change(state());
      await flushPromises();
      expect(saveOff()).toBe(false);
    });

    it('sends again what the frame never got', async () => {
      await mountSettings(delivered({}, { undelivered: true }));
      await edit(0);
      expect(saveOff()).toBe(false);
      await click(findButton('Save', '.v-dialog'));
      expect(backend.calls('PUT devices/1/config')).toHaveLength(1);
    });

    it('counts what is edited while the rest still loads', async () => {
      let release!: () => void;
      const pending = new Promise<void>((r) => (release = r));
      await mountSettings({
        ...delivered({ rotate_cron: ['0 */6 *'] }),
        'GET devices/1/albums': async () => {
          await pending;
          return { data: { album_ids: [7] } };
        },
      });
      await edit(0);
      await typeInto(inputByLabel('Frame name'), 'Hall');
      release();
      await flushPromises();
      expect(saveOff()).toBe(false);
      await typeInto(inputByLabel('Frame name'), colorFrame.name);
      expect(saveOff()).toBe(true);
    });

    it('sees a turn on a frame that never told its angle', async () => {
      await mountSettings({
        ...delivered({ rotate_cron: ['0 */6 *'] }),
        'GET devices': {
          data: [{ ...colorFrame, board_name: 'waveshare_photopainter_73' }],
        },
      });
      await edit(0);
      expect(saveOff()).toBe(true);
      state().upsideDown = true;
      await flushPromises();
      expect(state().deviceConfig.display_rotation_deg).toBe(0);
      expect(saveOff()).toBe(false);
    });

    it("gives an older frame this server's new address", async () => {
      const at = (image_url: string) =>
        delivered({
          rotate_cron: ['0 */6 *'],
          rotation_mode: 'url',
          image_url,
        });
      const devices = { data: [{ ...colorFrame, source: 'gallery' }] };
      await mountSettings({
        ...at('http://old/image'),
        'GET devices': devices,
      });
      await edit(0);
      expect(saveOff()).toBe(false);
      const now = state().getImageUrl();
      wrapper.unmount();
      backend.restore();
      await mountSettings({ ...at(now), 'GET devices': devices });
      await edit(0);
      expect(saveOff()).toBe(true);
    });

    it('still has the albums to save after a sync from the frame', async () => {
      await mountSettings({
        ...delivered({ rotate_cron: ['0 */6 *'] }),
        'POST devices/1/refresh': { data: {} },
      });
      await edit(0);
      state().deviceConfig.timezone = 'JST-9';
      await state().syncFromDevice();
      await flushPromises();
      expect(snackbar.message).toBe('Settings synced from the frame');
      expect(saveOff()).toBe(true);
      state().deviceGalleryAlbumIds = [3];
      await state().syncFromDevice();
      await flushPromises();
      expect(saveOff()).toBe(false);
    });
  });

  it('a load left over from an earlier opening does not hold up Save', async () => {
    await mountSettings();
    await edit(0);
    await (wrapper.vm as any).$.setupState.loadDeviceConfig(2, 0);
    await flushPromises();
    const saveButton = findButton('Save', '.v-dialog') as HTMLButtonElement;
    expect(saveButton.disabled).toBe(false);
  });

  it('a new grayscale frame gets no S-curve of the last frame edited', async () => {
    await mountSettings({
      'GET devices/1/config': {
        data: {
          ...deviceConfig({}),
          processing_settings: { toneMode: 'scurve', strength: 0.9 },
        },
      },
      'GET devices/2/config': { data: { undelivered: true } },
    });
    await edit(0);
    await click(findButton('Cancel', '.v-dialog'));
    await edit(1);
    await click(findButton('Save', '.v-dialog'));
    expect(
      backend.calls('PUT devices/2/config')[0].body.processing_settings.strength
    ).toBe(0.5);
  });

  it('says which network settings are on the frame, linking to its saved address', async () => {
    await mountSettings({
      'GET devices': { data: [{ ...colorFrame, host: 'living-room.local' }] },
    });
    await edit(0);
    await click(tab('Network')!);
    expect(document.body.textContent).toContain('WiFi, static IP, DNS and NTP');
    await typeInto(inputByLabel('Host / IP'), 'elsewhere.local');
    const link = Array.from(document.querySelectorAll('.v-dialog a')).find(
      (a) => a.textContent === 'its web page'
    );
    expect(link?.getAttribute('href')).toBe('http://living-room.local');
  });

  it('renaming a .local frame renames its host', async () => {
    await mountSettings({
      'GET devices': { data: [{ ...colorFrame, host: 'living-room.local' }] },
    });
    await edit(0);
    await typeInto(inputByLabel('Frame name'), 'Guest Room 2');
    await click(tab('Network')!);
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
    await edit(0);
    await click(tab('Image processing')!);
    const slider = Array.from(document.querySelectorAll('.v-slider')).find(
      (s) => s.querySelector('.v-label')?.textContent?.trim() === 'Shadow boost'
    )!;
    const thumb = slider.querySelector('[role="slider"]')!;
    expect(thumb.getAttribute('aria-valuemin')).toBe('-1');
    expect(thumb.getAttribute('aria-valuenow')).toBe('-0.5');
    await click(findButton('Save', '.v-dialog'));
    const put = backend.calls('PUT devices/1/config')[0].body;
    expect(put.processing_settings.shadowBoost).toBe(-0.5);
  });

  it.each([
    ['reTerminal E1002', 180],
    ['waveshare_photopainter_73', 0],
  ])('turns a %s upside down', async (board_name, flipped) => {
    await mountSettings({
      'GET devices': { data: [{ ...colorFrame, board_name }] },
    });
    await edit(0);
    expect(inputByLabel('Upside down').checked).toBe(false);
    await click(findButton('Save'));
    await edit(0);
    await click(inputByLabel('Upside down'));
    await click(findButton('Save'));
    expect(
      backend
        .calls('PUT devices/1/config')
        .map((c) => c.body.config.display_rotation_deg)
    ).toEqual([undefined, flipped]);
  });

  it('switching the AI provider picks its default model', async () => {
    await mountSettings();
    await edit(0);
    await click(tab('AI generation')!);
    const provider = wrapper
      .findComponent({ name: 'AiFields' })
      .findComponent({ name: 'VSelect' });
    provider.vm.$emit('update:modelValue', 'google');
    await flushPromises();
    provider.vm.$emit('update:modelValue', 'openai');
    await flushPromises();
    await click(findButton('Save', '.v-dialog'));
    expect(backend.calls('PUT devices/1')[0].body).toMatchObject({
      ai_provider: 'openai',
      ai_model: 'gpt-image-2.6-flare',
    });
  });

  it("keeps a frame's AI model when another service's frame was open before", async () => {
    const ai = (ai_provider: string, ai_model: string) => ({
      ai_provider,
      ai_model,
      ai_prompt: 'A fox',
    });
    await mountSettings({
      'GET devices': {
        data: [
          { ...colorFrame, ...ai('openai', 'gpt-image-2.6-sunburst') },
          { ...grayFrame, ...ai('google', 'gemini-3-pro-image') },
        ],
      },
    });
    await edit(0);
    await click(findButton('Cancel', '.v-dialog'));
    await edit(1);
    await click(findButton('Save', '.v-dialog'));
    expect(backend.calls('PUT devices/2')[0].body).toMatchObject(
      ai('google', 'gemini-3-pro-image')
    );
  });

  it('removes a frame after confirming', async () => {
    await mountSettings({ 'DELETE devices/2': { data: {} } });
    await click(
      document.querySelector('[aria-label="More for Study"]') as HTMLElement
    );
    await click(menuItem('Remove'));
    await click(findButton('Confirm'));
    expect(backend.calls('DELETE devices/2')).toHaveLength(1);
    expect(snackbar.message).toBe('Frame removed');
  });
});

describe('Settings secrets', () => {
  it('shows a stored AI key as unchanged and removes it on request', async () => {
    window.location.hash = '#src=ai_generation';
    await mountSettings();
    const key = inputByLabel('OpenAI API key');
    expect(key.placeholder).toBe('(unchanged)');
    expect(inputByLabel('Google Gemini API key').placeholder).toBe('');
    const remove = key
      .closest('.v-input')!
      .querySelector('.mdi-delete-outline') as HTMLElement;
    await click(remove);
    await click(findButton('Confirm'));
    const post = backend.calls('POST settings')[0].body;
    expect(post.clear).toEqual(['openai_api_key']);
    expect(snackbar.message).toBe('Key removed');
    expect(inputByLabel('OpenAI API key').placeholder).toBe('');
  });

  it('sends a typed key once and then forgets it', async () => {
    window.location.hash = '#src=ai_generation';
    await mountSettings();
    await typeInto(inputByLabel('Google Gemini API key'), 'AIza-new');
    await click(findButton('Save API keys'));
    expect(backend.calls('POST settings')[0].body.settings.google_api_key).toBe(
      'AIza-new'
    );
    expect(inputByLabel('Google Gemini API key').value).toBe('');
    expect(inputByLabel('Google Gemini API key').placeholder).toBe(
      '(unchanged)'
    );
  });
});

describe('Settings frame schedules', () => {
  // As the frame reports them: every setting in each schedule
  const serverUrl = `http://${window.location.hostname}:9607/image`;
  const morning = {
    id: '0a1b2c3d',
    cron: ['0 8 *'],
    source: 'url',
    order: 'random',
    url: serverUrl,
    access_token: 'device-token',
    http_header_key: '',
    http_header_value: '',
    save_downloaded_images: true,
    manage_config: true,
  };
  const rest = {
    id: 'e4f5a6b7',
    cron: ['0 */6 *'],
    source: 'storage',
    order: 'sequential',
    url: '',
    access_token: '',
    http_header_key: '',
    http_header_value: '',
    save_downloaded_images: false,
    manage_config: false,
  };
  const boundFrame = {
    ...colorFrame,
    source: 'fractal',
    schedule_bindings: [
      {
        schedule_id: morning.id,
        source: 'gallery',
        image_connection_id: null,
        rotation_order: 'newest_first',
      },
    ],
  };
  const scheduleRoutes = (cfg: Record<string, any> = {}) => ({
    'GET devices': { data: [boundFrame] },
    'GET albums': {
      data: [{ id: 7, name: 'Trips', source: 'gallery', sync_enabled: true }],
    },
    'GET devices/1/config': {
      data: deviceConfig({
        auto_rotate: true,
        // The device-wide copies the frame reports of its first schedule
        rotation_mode: 'url',
        image_url: serverUrl,
        save_downloaded_images: true,
        rotate_cron: ['0 8 *', '0 */6 *'],
        rotate_schedules: [morning, rest],
        ...cfg,
      }),
    },
    'GET devices/1/schedules/0a1b2c3d/albums': { data: { album_ids: [7] } },
    'PUT devices/1/schedules/0a1b2c3d': { data: {} },
    'PUT devices/1/schedules/0a1b2c3d/albums': { data: {} },
    'PUT devices/1/schedules/e4f5a6b7': { data: {} },
    'PUT devices/1/schedules/e4f5a6b7/albums': { data: {} },
  });
  const schedules = () =>
    (wrapper.vm as any).$.setupState.deviceConfig.rotate_schedules;
  const indexOf = (method: string, path: string) =>
    backend.seen.findIndex((r) => r.method === method && r.path === path);
  const savedConfig = () =>
    backend.calls('PUT devices/1/config')[0].body.config;

  it("starts a frame without a source on Gallery, not the last frame's", async () => {
    const fresh = { ...colorFrame, id: 2, name: 'Hall', source: '' };
    await mountSettings({
      ...scheduleRoutes(),
      'GET devices': { data: [boundFrame, fresh] },
      'GET devices/2/config': {
        data: deviceConfig({
          auto_rotate: true,
          rotate_cron: ['0 8 *'],
          rotate_schedules: [morning],
        }),
      },
      'PUT devices/2/config': { data: {} },
      'PUT devices/2': { data: {} },
    });
    await edit(0);
    expect((wrapper.vm as any).$.setupState.deviceSourceKey).toBe('fractal');
    await click(findButton('Cancel', '.v-dialog'));
    await edit(1);
    expect((wrapper.vm as any).$.setupState.deviceSourceKey).toBe('gallery');
  });

  it('sends rotate_schedules, without the device-wide source settings', async () => {
    await mountSettings(scheduleRoutes());
    await edit(0);
    await click(findButton('Save', '.v-dialog'));
    const config = savedConfig();
    expect(config.rotate_schedules).toEqual([morning, rest]);
    for (const k of [
      'rotate_cron',
      'rotation_mode',
      'image_url',
      'save_downloaded_images',
      'access_token',
    ]) {
      expect(config).not.toHaveProperty(k);
    }
  });

  it('sets the source per schedule, not in an image source card', async () => {
    await mountSettings(scheduleRoutes());
    await edit(0);
    await click(tab('Auto rotate')!);
    expect(() => inputByLabel('Source')).toThrow();
    // Each schedule picks its own; there is no frame-wide one to pick
    expect(() => inputByLabel('Source on this server')).toThrow();

    await click(document.querySelector('button[title="Edit schedule 2"]')!);
    expect(inputByLabel('Order')).toBeTruthy();
    await click(findButton('Cancel', '.v-dialog'));

    schedules()[0].source = 'storage';
    await flushPromises();
    await click(findButton('Save', '.v-dialog'));
    // Kept for the frame until it has the edit; the server clears it then
    expect(backend.calls('PUT devices/1')[0].body.source).toBe('fractal');
  });

  it.each([
    [undefined, true],
    [false, false],
  ])(
    'has the collage of the frame until a schedule has its own: %s',
    async (own, shown) => {
      const bound = {
        ...boundFrame.schedule_bindings[0],
        collage: own ?? null,
      };
      await mountSettings({
        ...scheduleRoutes(),
        'GET devices': {
          data: [
            { ...boundFrame, enable_collage: true, schedule_bindings: [bound] },
          ],
        },
      });
      await edit(0);
      expect(schedules()[0].binding.collage).toBe(shown);
    }
  );

  it("loads a schedule's photo source and saves it after the config", async () => {
    await mountSettings(scheduleRoutes());
    await edit(0);
    expect(schedules()[0].binding).toEqual({
      key: 'gallery',
      rotation_order: 'newest_first',
      collage: false,
      album_ids: [7],
      albums: { gallery: [7] },
      ai: null,
      addresses: null,
      page_id: null,
      setups: {},
    });
    await click(tab('Auto rotate')!);
    expect(document.body.textContent).toContain(
      'Rotate at 8:00 AM, every day · Gallery'
    );

    await click(findButton('Save', '.v-dialog'));
    expect(backend.calls('PUT devices/1/schedules/0a1b2c3d')[0].body).toEqual({
      source: 'gallery',
      image_connection_id: null,
      rotation_order: 'newest_first',
      collage: false,
    });
    expect(
      backend.calls('PUT devices/1/schedules/0a1b2c3d/albums')[0].body
    ).toEqual({ source: 'gallery', album_ids: [7] });
    expect(indexOf('PUT', 'devices/1/config')).toBeLessThan(
      indexOf('PUT', 'devices/1/schedules/0a1b2c3d')
    );
    // The storage schedule: nothing to bind or clear.
    expect(backend.calls('PUT devices/1/schedules/e4f5a6b7')).toEqual([]);
    expect(backend.calls('PUT devices/1')[0].body.source).toBe('fractal');
  });

  describe('pages', () => {
    const value = {
      id: 'core/ha-value',
      name: 'Value',
      description: '',
      sizes: ['card'],
      settings: [
        { key: 'entity', type: 'ha_entity', label: 'Entity', required: true },
      ],
    };
    const layouts = [
      {
        id: 'dashboard',
        photo: false,
        zones: ['cards'],
        sizes: { cards: 'card' },
      },
    ];
    const items = [
      { id: 'a', zone: 'cards', widget: 'core/ha-value', settings: {} },
    ];
    const pages = [
      { id: 3, name: 'Morning', layout: 'dashboard', items, devices: [] },
      { id: 4, name: 'Empty', layout: 'dashboard', items: [], devices: [] },
    ];
    const on = (entity: string) => ({ a: { settings: { entity } } });
    const open = async (device: object, binding: object = {}) => {
      const bound = { ...boundFrame.schedule_bindings[0], ...binding };
      await mountSettings({
        ...scheduleRoutes(),
        'GET devices': {
          data: [{ ...boundFrame, schedule_bindings: [bound], ...device }],
        },
        'GET pages': { data: pages },
        'GET widgets': { data: { widgets: [value], layouts } },
      });
      await edit(0);
      await flushPromises();
    };
    const setup = (schedule_id: string, page_id: number, entity: string) => ({
      schedule_id,
      page_id,
      spots: on(entity),
    });
    const summary = () =>
      document.querySelector('.schedule-summary')!.textContent!.trim();
    const save = () => click(findButton('Save', '.v-dialog'));
    const sent = () =>
      backend.calls('PUT devices/1/schedules/0a1b2c3d').at(-1)!.body;

    it('shows the page of a schedule, and sends what is on it only when changed', async () => {
      await open(
        { page_setups: [setup('0a1b2c3d', 3, 'sensor.a'), setup('', 3, 'x')] },
        { source: 'page', page_id: 3 }
      );
      await click(tab('Auto rotate')!);
      expect(summary()).toMatch(/· Morning$/);
      const { binding } = schedules()[0];
      expect(binding.setups).toEqual({ 3: on('sensor.a') });
      await save();
      expect(sent()).toMatchObject({ source: 'page', page_id: 3 });
      expect(sent()).not.toHaveProperty('page_spots');

      await edit(0);
      await flushPromises();
      const again = schedules()[0].binding;
      again.setups = { ...again.setups, 3: on('sensor.b') };
      await flushPromises();
      await save();
      expect(sent().page_spots).toEqual(on('sensor.b'));
    });

    it('saves a setting emptied on a frame', async () => {
      const titled = (title: string) => ({
        a: { settings: { entity: 'sensor.a', title } },
      });
      await open(
        {
          page_setups: [
            { schedule_id: '0a1b2c3d', page_id: 3, spots: on('sensor.a') },
          ],
        },
        { source: 'page', page_id: 3 }
      );
      const state = (wrapper.vm as any).$.setupState;
      state.saveDue = '';
      await flushPromises();
      expect(findButton('Save', '.v-dialog').disabled).toBe(true);
      // The page has a title, and this frame none
      const { binding } = schedules()[0];
      binding.setups = { 3: titled('') };
      await flushPromises();
      expect(findButton('Save', '.v-dialog').disabled).toBe(false);
      await save();
      expect(sent().page_spots).toEqual(titled(''));
    });

    it('takes what is on the page from the server on a sync', async () => {
      const frame = {
        ...boundFrame,
        source: 'page',
        page_id: 3,
        page_setups: [setup('', 3, 'sensor.a')],
      };
      await mountSettings({
        'GET devices': { data: [frame] },
        'GET devices/1/config': {
          data: deviceConfig({ auto_rotate: true, rotation_mode: 'url' }),
        },
        'POST devices/1/refresh': { data: frame },
        'GET pages': { data: pages },
        'GET widgets': { data: { widgets: [value], layouts } },
      });
      await edit(0);
      await flushPromises();
      const state = (wrapper.vm as any).$.setupState;
      state.deviceSetups = { 3: on('sensor.b') };
      await flushPromises();
      await click(findButton('Sync from frame', '.v-dialog'));
      await flushPromises();
      expect(state.deviceSetups).toEqual({ 3: on('sensor.a') });
      state.saveDue = '';
      await flushPromises();
      expect(findButton('Save', '.v-dialog').disabled).toBe(true);
    });

    it('is done with a schedule once its page has all it needs', async () => {
      await open({}, { source: 'page', page_id: 3 });
      await click(tab('Auto rotate')!);
      await click(document.querySelector('button[title="Edit schedule 1"]')!);
      expect(bodyText()).toContain('Entity: to be chosen');
      expect(findButton('Done').disabled).toBe(true);
      wrapper
        .findComponent({ name: 'PageSetup' })
        .vm.$emit('update:setups', { 3: on('sensor.a') });
      await flushPromises();
      expect(findButton('Done').disabled).toBe(false);
      await click(findButton('Done'));
      await save();
      expect(sent().page_spots).toEqual(on('sensor.a'));
    });

    it('gives a schedule without a source the page of the frame', async () => {
      await open({
        source: 'page',
        page_id: 3,
        schedule_bindings: [],
        page_setups: [setup('', 3, 'sensor.a')],
      });
      expect(schedules()[0].binding).toMatchObject({
        key: 'page',
        page_id: 3,
        setups: { 3: on('sensor.a') },
      });
      await save();
      expect(sent().page_spots).toEqual(on('sensor.a'));
      expect(backend.calls('PUT devices/1')[0].body).not.toHaveProperty(
        'page_spots'
      );
    });

    it('shows on a frame without schedules what was its photo source', async () => {
      await mountSettings({
        'GET devices': {
          data: [
            {
              ...colorFrame,
              source: 'gallery',
              rotation_order: 'oldest_first',
            },
          ],
        },
        'GET devices/1/albums': { data: { album_ids: [7] } },
        'GET devices/1/config': {
          data: deviceConfig({ auto_rotate: true, rotation_mode: 'url' }),
        },
        'GET pages': { data: pages },
        'GET widgets': { data: { widgets: [value], layouts } },
      });
      await edit(0);
      await flushPromises();
      const state = (wrapper.vm as any).$.setupState;
      state.useThisServer = true;
      state.deviceSourceKey = 'page';
      await click(tab('Auto rotate')!);
      await flushPromises();
      const page = wrapper.findComponent({ name: 'PageSetup' });
      expect(page.props('data').photos).toEqual({
        source: 'gallery',
        connection_id: null,
        album_ids: [7],
        rotation_order: 'oldest_first',
        collage: false,
      });
      await save();
      expect(snackbar.message).toBe('Choose a page');
      page.vm.$emit('update:pageId', 3);
      page.vm.$emit('update:setups', { 3: {} });
      await flushPromises();
      await save();
      expect(snackbar.message).toBe(
        'Something on the page is still to be chosen'
      );
      expect(backend.calls('PUT devices/1')).toHaveLength(0);
      page.vm.$emit('update:setups', { 3: on('sensor.a') });
      await flushPromises();
      await save();
      expect(backend.calls('PUT devices/1')[0].body).toMatchObject({
        source: 'page',
        page_id: 3,
        page_spots: on('sensor.a'),
      });
    });
  });

  describe('web addresses', () => {
    const open = async (own: string[], frame: string[]) => {
      const binding = {
        ...boundFrame.schedule_bindings[0],
        source: 'url_proxy',
        image_urls: own,
      };
      await mountSettings({
        ...scheduleRoutes(),
        'GET devices': {
          data: [
            { ...boundFrame, image_urls: frame, schedule_bindings: [binding] },
          ],
        },
      });
      await edit(0);
      await click(tab('Auto rotate')!);
      await click(document.querySelector('button[title="Edit schedule 1"]')!);
    };
    const field = () => inputByLabel('Addresses');
    const doneButton = () =>
      findButton('Done', '.v-dialog') as HTMLButtonElement;
    const save = async () => {
      await click(doneButton());
      await click(findButton('Save', '.v-dialog'));
      return backend.calls('PUT devices/1/schedules/0a1b2c3d')[0].body;
    };

    it("are the frame's until changed for the schedule", async () => {
      await open([], ['http://cam/a.jpg', 'http://cam/b.jpg']);
      expect(field().value).toBe('http://cam/a.jpg\nhttp://cam/b.jpg');
      expect(await save()).not.toHaveProperty('image_urls');
      expect(backend.calls('PUT devices/1')[0].body).not.toHaveProperty(
        'image_urls'
      );
    });

    it('are its own once it has some', async () => {
      await open(['http://own/a.jpg'], ['http://cam/a.jpg']);
      expect(field().value).toBe('http://own/a.jpg');
      await typeInto(field(), 'http://own/b.jpg\n\n https://own/c.jpg ');
      expect(await save()).toMatchObject({
        source: 'url_proxy',
        image_urls: ['http://own/b.jpg', 'https://own/c.jpg'],
      });
    });

    it('must be of the web', async () => {
      await open([], ['http://cam/a.jpg']);
      for (const bad of ['', 'cam/a.jpg']) {
        await typeInto(field(), bad);
        expect(doneButton().disabled).toBe(true);
      }
    });
  });

  describe('AI generation of its own', () => {
    const frameAi = {
      ai_provider: 'openai',
      ai_model: 'gpt-image-2.6-flare',
      ai_prompt: 'A fox',
    };
    const own = {
      ai_provider: 'google',
      ai_model: 'gemini-3-pro-image',
      ai_prompt: 'A lighthouse',
    };
    const open = async (
      bound: Record<string, any>,
      frame: Record<string, any> = frameAi,
      settings: Record<string, any> = { has_openai_api_key: true }
    ) => {
      const binding = {
        ...boundFrame.schedule_bindings[0],
        source: 'ai_generation',
        ...bound,
      };
      await mountSettings({
        ...scheduleRoutes(),
        'GET settings': { data: settings },
        'GET devices': {
          data: [{ ...boundFrame, ...frame, schedule_bindings: [binding] }],
        },
      });
      await edit(0);
      await click(tab('Auto rotate')!);
      await click(document.querySelector('button[title="Edit schedule 1"]')!);
    };
    const services = () =>
      (
        wrapper
          .findComponent({ name: 'ScheduleBindingEditor' })
          .findComponent({ name: 'AiFields' })
          .props() as any
      ).providers.map((p: any) => p.value);
    const prompt = () => inputByLabel('Prompt');
    const doneButton = () =>
      findButton('Done', '.v-dialog') as HTMLButtonElement;
    const save = async () => {
      await click(doneButton());
      await click(findButton('Save', '.v-dialog'));
      return backend.calls('PUT devices/1/schedules/0a1b2c3d')[0].body;
    };

    it("starts from the frame's, and a change is the schedule's", async () => {
      await open({});
      expect(prompt().value).toBe('A fox');
      expect(bodyText()).toContain("As in the frame's AI generation tab");
      expect(services()).toEqual(['openai']);
      await typeInto(prompt(), 'A hen');
      expect(await save()).toMatchObject({
        source: 'ai_generation',
        ...frameAi,
        ai_prompt: 'A hen',
      });
      expect(backend.calls('PUT devices/1')[0].body).toMatchObject(frameAi);
    });

    it("follows the frame's as long as it is not changed", async () => {
      await open({});
      expect(await save()).toMatchObject({ ai_prompt: '' });
    });

    it("loads its own, and goes back to the frame's on request", async () => {
      await open(own);
      expect(prompt().value).toBe('A lighthouse');
      // Its service stays on offer, though the server has no key for it
      expect(services()).toEqual(['openai', 'google']);
      await click(findButton("Use the frame's"));
      expect(prompt().value).toBe('A fox');
      expect(await save()).toMatchObject({
        ai_provider: '',
        ai_model: '',
        ai_prompt: '',
      });
    });

    it('saves its own unchanged', async () => {
      await open(own);
      expect(await save()).toMatchObject(own);
    });

    it('needs a description', async () => {
      await open(own);
      expect(doneButton().disabled).toBe(false);
      await typeInto(prompt(), '  ');
      expect(doneButton().disabled).toBe(true);
      expect(bodyText()).toContain('Describe the pictures to make');
      await typeInto(prompt(), 'A pier');
      expect(doneButton().disabled).toBe(false);
    });

    it('says where to add a key when there is none', async () => {
      await open({}, {}, {});
      expect(bodyText()).toContain('This server has no key for an AI service');
      expect(doneButton().disabled).toBe(true);
      expect(() => prompt()).toThrow();
    });
  });

  it("keeps the dialog open when a schedule's photo source fails to save", async () => {
    await mountSettings({
      ...scheduleRoutes(),
      'PUT devices/1/schedules/0a1b2c3d': {
        status: 500,
        data: { error: 'disk full' },
      },
    });
    await edit(0);
    await click(findButton('Save', '.v-dialog'));
    expect(snackbar.message).toContain(
      "failed to save the schedules' photo sources: disk full"
    );
    expect((wrapper.vm as any).$.setupState.showEditDeviceDialog).toBe(true);
    expect(findButton('Save', '.v-dialog')).toBeTruthy();
  });

  it('a retry after a failed photo source save still sends a setting set back to its default', async () => {
    await mountSettings({
      ...scheduleRoutes({ status_url: 'http://x/y' }),
      'PUT devices/1/schedules/0a1b2c3d': {
        status: 500,
        data: { error: 'disk full' },
      },
    });
    await edit(0);
    // A new URL schedule, which the frame hasn't reported yet
    const added = newSchedule(true, schedules()[1]);
    Object.assign(added, { source: 'url', url: 'https://x/pic' });
    schedules().push(added);
    const config = (wrapper.vm as any).$.setupState.deviceConfig;
    config.status_url = '';
    await click(findButton('Save', '.v-dialog'));
    expect((wrapper.vm as any).$.setupState.showEditDeviceDialog).toBe(true);

    schedules()[2].source = 'storage';
    config.status_url = 'http://x/y';
    await click(findButton('Save', '.v-dialog'));
    const retried = backend.calls('PUT devices/1/config')[1].body.config;
    expect(retried.rotate_schedules[2]).toMatchObject({
      id: added.id,
      source: 'storage',
    });
    expect(retried.status_url).toBe('http://x/y');
  });

  it('leaves the albums alone when they could not be loaded', async () => {
    await mountSettings({
      ...scheduleRoutes(),
      'GET devices/1/schedules/0a1b2c3d/albums': {
        status: 500,
        data: { error: 'boom' },
      },
    });
    await edit(0);
    expect(schedules()[0].binding.album_ids).toBeNull();
    await click(findButton('Save', '.v-dialog'));
    expect(backend.calls('PUT devices/1/schedules/0a1b2c3d')).toHaveLength(1);
    expect(backend.calls('PUT devices/1/schedules/0a1b2c3d/albums')).toEqual(
      []
    );
  });

  // A frame from before per-schedule sources: its schedule on this server
  // has no binding and is served the frame's source.
  describe("a frame's own view", () => {
    const photos = (req: SeenRequest) => ({
      data: {
        photos: [
          {
            id: req.query.album ? 70 : 1,
            thumbnail_url: 'api/gallery/thumbnail/70',
          },
        ],
        total: 1,
      },
    });
    const asked = () =>
      backend.calls('GET gallery/photos').filter((r) => r.query.limit === '48');
    const open = async (over: Record<string, any> = {}) => {
      await mountSettings({
        ...scheduleRoutes(),
        'GET gallery/photos': photos,
        ...over,
      });
      await click(openButton(0));
    };
    const chip = (name: string) =>
      Array.from(document.querySelectorAll<HTMLElement>('.v-chip')).find(
        (c) => c.textContent?.trim() === name
      )!;
    const save = () => findButton('Save', '.frame-view') as HTMLButtonElement;

    it('shows the photos a schedule picks from, and has it pick others', async () => {
      await open();
      expect(window.location.hash).toBe('#frames/1');
      expect(asked().at(-1)!.query).toMatchObject({
        source: 'gallery',
        album: '7',
      });
      expect(save().disabled).toBe(true);

      await click(chip('All photos'));
      expect(asked().at(-1)!.query.album).toBeUndefined();
      await click(save());
      expect(
        backend.calls('PUT devices/1/schedules/0a1b2c3d/albums')[0].body
      ).toEqual({ source: 'gallery', album_ids: [] });
      // Only what was looked at
      expect(backend.calls('PUT devices/1/config')).toEqual([]);
      expect(backend.calls('PUT devices/1/schedules/e4f5a6b7')).toEqual([]);
      expect(snackbar.message).toContain('from its next picture on');
      expect(save().disabled).toBe(true);
    });

    it('shows one of them on this frame', async () => {
      await open({ 'POST devices/1/push': { data: {} } });
      await click(document.querySelector('.photo')!);
      expect(bodyText()).toContain('Show on Living Room');
      expect(document.querySelectorAll('.v-dialog .v-radio')).toHaveLength(0);
      await click(findButton('Show now'));
      expect(backend.calls('POST devices/1/push')[0].body).toMatchObject({
        image_id: 70,
      });
    });

    it('says where a schedule has its pictures from instead', async () => {
      await open();
      const chips = Array.from(
        document.querySelectorAll<HTMLElement>('[aria-label="Schedules"] *')
      ).filter((c) => c.classList.contains('v-chip'));
      expect(chips).toHaveLength(2);
      await click(chips[1]);
      expect(bodyText()).toContain(
        'This schedule shows pictures from its own storage'
      );
      expect(() => save()).toThrow();
      expect(document.querySelector('.photo')).toBeNull();
      await click(findButton('Change in settings'));
      expect((wrapper.vm as any).$.setupState.deviceDialogTab).toBe(
        'autoRotate'
      );
    });

    it('asks before it drops a change', async () => {
      await open();
      await click(chip('All photos'));
      await click(findButton('All frames'));
      expect(bodyText()).toContain('Discard your changes?');
      await click(findButton('Cancel', '.v-overlay--active'));
      expect(window.location.hash).toBe('#frames/1');
      await click(findButton('All frames'));
      await click(findButton('Confirm', '.v-overlay--active'));
      expect(window.location.hash).toBe('#frames');
      await click(openButton(0));
      expect(asked().at(-1)!.query.album).toBe('7');
      await click(findButton('All frames'));
      expect(bodyText()).not.toContain('What this frame shows');
    });

    it('saves what was changed on every schedule', async () => {
      const evening = { ...morning, id: 'e4f5a6b7', cron: ['0 18 *'] };
      const bindings = boundFrame.schedule_bindings;
      const frame = {
        ...boundFrame,
        schedule_bindings: [
          ...bindings,
          { ...bindings[0], schedule_id: evening.id },
        ],
      };
      await open({
        ...scheduleRoutes({ rotate_schedules: [morning, evening, rest] }),
        'GET devices': { data: [frame] },
        'GET gallery/photos': photos,
        'GET devices/1/schedules/e4f5a6b7/albums': { data: { album_ids: [7] } },
      });
      const look = (i: number) =>
        click(
          document.querySelectorAll<HTMLElement>(
            '[aria-label="Schedules"] .v-chip'
          )[i]
        );
      await click(chip('All photos'));
      await look(1);
      await click(chip('All photos'));
      await look(2); // On the frame's storage
      await click(save());
      for (const id of [morning.id, evening.id]) {
        expect(
          backend.calls(`PUT devices/1/schedules/${id}/albums`)[0].body
        ).toEqual({ source: 'gallery', album_ids: [] });
      }
      expect(() => save()).toThrow();

      // One that is half done is shown rather than saved
      await look(1);
      schedules()[1].binding.key = 'ai_generation';
      schedules()[1].binding.ai = { provider: 'openai', model: '', prompt: '' };
      await flushPromises();
      expect(save().disabled).toBe(true);
      await look(0);
      await click(save());
      expect(snackbar.message).toContain('missing something to show');
      expect((wrapper.vm as any).$.setupState.viewIndex).toBe(1);
      expect(backend.calls('PUT devices/1/schedules/e4f5a6b7')).toHaveLength(1);
    });

    it('keeps a late answer out of a frame being added', async () => {
      let answer = () => {};
      const pending = new Promise<void>((r) => (answer = r));
      const { data } = scheduleRoutes()['GET devices/1/config'];
      await open({
        'GET devices/1/config': async () => {
          await pending;
          return { data };
        },
      });
      await click(findButton('All frames'));
      await click(findButton('Add frame'));
      answer();
      await flushPromises();
      const vm = (wrapper.vm as any).$.setupState;
      expect(vm.editingDevice.id).toBeUndefined();
      expect(vm.editingDevice.name).toBe('');
      expect(vm.deviceConfig.auto_rotate).toBe(false);
    });

    it('follows a change made elsewhere, but not over one here', async () => {
      let frame: any = boundFrame;
      await open({ 'GET devices': () => ({ data: [frame] }) });
      const vm = (wrapper.vm as any).$.setupState;
      const turned = (rotation_order: string) => ({
        ...boundFrame,
        schedule_bindings: [
          { ...boundFrame.schedule_bindings[0], rotation_order },
        ],
      });
      frame = turned('oldest_first');
      await vm.loadDevices();
      await flushPromises();
      expect(schedules()[0].binding.rotation_order).toBe('oldest_first');
      await click(chip('All photos'));
      frame = turned('random');
      await vm.loadDevices();
      await flushPromises();
      expect(schedules()[0].binding).toMatchObject({
        rotation_order: 'oldest_first',
        album_ids: [],
      });
    });

    it('has what the settings dialog left as it was', async () => {
      await open();
      await click(
        document
          .querySelector('.v-btn:not(.v-tab) .mdi-cog')!
          .closest('button')!
      );
      schedules()[0].binding.album_ids = [];
      await click(findButton('Cancel', '.v-dialog'));
      expect(schedules()[0].binding.album_ids).toEqual([7]);
      expect(save().disabled).toBe(true);
    });

    it('does not read a frame into the settings of another', async () => {
      const other = { ...boundFrame, id: 2, name: 'Hall' };
      await mountSettings({
        ...scheduleRoutes(),
        'GET gallery/photos': photos,
        'GET devices': { data: [boundFrame, other] },
        'GET devices/2/config': {
          data: deviceConfig({
            auto_rotate: true,
            rotate_schedules: [morning],
          }),
        },
      });
      await edit(1);
      // The browser's Back to a frame opened before
      window.history.replaceState({}, '', '/#frames/1');
      window.dispatchEvent(new HashChangeEvent('hashchange'));
      await flushPromises();
      const vm = (wrapper.vm as any).$.setupState;
      expect(vm.editingDevice.id).toBe(2);
      await click(findButton('Cancel', '.v-dialog'));
      expect(vm.editingDevice.id).toBe(1);
      expect(bodyText()).toContain('What this frame shows');
    });

    it('leaves what the dialog changed to the dialog', async () => {
      await open();
      await click(
        document
          .querySelector('.v-btn:not(.v-tab) .mdi-cog')!
          .closest('button')!
      );
      schedules()[0].binding.album_ids = [];
      window.history.replaceState({}, '', '/#frames');
      window.dispatchEvent(new HashChangeEvent('hashchange'));
      await flushPromises();
      expect(bodyText()).not.toContain('Discard your changes?');
      expect(schedules()[0].binding.album_ids).toEqual([]);
      expect((wrapper.vm as any).$.setupState.editingDevice.id).toBe(1);
    });

    it('sees no change in albums chosen again', async () => {
      await open();
      const binding = schedules()[0].binding;
      binding.album_ids = [7, 8];
      await flushPromises();
      expect(save().disabled).toBe(false);
      await click(save());
      expect(save().disabled).toBe(true);
      binding.album_ids = [8, 7];
      // Remembered for another source, which it isn't on
      binding.addresses = 'http://x/1.jpg';
      await flushPromises();
      expect(save().disabled).toBe(true);
    });

    it('asks for the chosen albums when their list fails', async () => {
      await open({ 'GET albums': { status: 500 } });
      expect(asked().at(-1)!.query.album).toBe('7');
    });

    it('leads to the list when there is no such frame', async () => {
      window.history.replaceState({}, '', '/#frames/99');
      await mountSettings(scheduleRoutes());
      expect(document.querySelectorAll('.frame-tile')).toHaveLength(1);
      expect(window.location.hash).toBe('#frames');
    });

    it('only shows the photos of older firmware', async () => {
      await open({
        ...scheduleRoutes({ rotate_schedules: undefined }),
        'GET devices': {
          data: [{ ...boundFrame, source: 'gallery', schedule_bindings: [] }],
        },
        'GET devices/1/albums': { data: { album_ids: [7] } },
        'GET gallery/photos': photos,
      });
      expect(bodyText()).toContain('This frame shows Gallery.');
      expect(asked().at(-1)!.query.album).toBe('7');
      expect(findButton('Change in settings')).toBeTruthy();
      expect(() => save()).toThrow();
    });
  });

  const unboundFrame = {
    ...colorFrame,
    source: 'gallery',
    rotation_order: 'oldest_first',
    schedule_bindings: [],
  };

  it("starts a schedule without a binding from the frame's source and saves it as its own", async () => {
    await mountSettings({
      ...scheduleRoutes(),
      'GET devices': { data: [unboundFrame] },
      'GET devices/1/albums': (req: SeenRequest) =>
        req.query.source === 'gallery'
          ? { data: { album_ids: [7] } }
          : { data: { album_ids: [] } },
    });
    await edit(0);
    expect(schedules()[0].binding).toMatchObject({
      key: 'gallery',
      rotation_order: 'oldest_first',
      album_ids: [7],
    });
    // A schedule not on this server starts on the gallery when moved here
    expect(schedules()[1].binding.album_ids).toEqual([]);
    await click(findButton('Save', '.v-dialog'));
    expect(
      backend.calls('PUT devices/1/schedules/0a1b2c3d')[0].body
    ).toMatchObject({ source: 'gallery', rotation_order: 'oldest_first' });
    expect(
      backend.calls('PUT devices/1/schedules/0a1b2c3d/albums')[0].body
    ).toMatchObject({ album_ids: [7] });
  });

  it("holds the schedules until the frame's albums are in", async () => {
    let release!: () => void;
    const pending = new Promise<void>((r) => (release = r));
    await mountSettings({
      ...scheduleRoutes(),
      'GET devices': { data: [unboundFrame] },
      'GET devices/1/albums': async () => {
        await pending;
        return { data: { album_ids: [7] } };
      },
    });
    await edit(0);
    await click(tab('Auto rotate')!);
    expect(wrapper.findComponent({ name: 'RotationSchedule' }).exists()).toBe(
      false
    );
    expect(
      (findButton('Save', '.v-dialog') as HTMLButtonElement).disabled
    ).toBe(true);
    await (wrapper.vm as any).$.setupState.saveDevice();
    expect(snackbar.message).toContain('Still loading');
    expect(backend.seen.filter((r) => r.method === 'PUT')).toEqual([]);

    release();
    await flushPromises();
    expect(wrapper.findComponent({ name: 'RotationSchedule' }).exists()).toBe(
      true
    );
    expect(schedules()[0].binding.album_ids).toEqual([7]);
  });

  it("drops another frame's album load that finishes late", async () => {
    let release!: () => void;
    const pending = new Promise<void>((r) => (release = r));
    const hall = { ...unboundFrame, id: 2, name: 'Hall' };
    await mountSettings({
      ...scheduleRoutes(),
      'GET devices': { data: [unboundFrame, hall] },
      'GET devices/1/albums': async () => {
        await pending;
        return { data: { album_ids: [99] } };
      },
      'GET devices/2/config': scheduleRoutes()['GET devices/1/config'],
      'GET devices/2/albums': { data: { album_ids: [7] } },
    });
    await edit(0);
    // Sync waits for the schedules' sources too
    expect(
      findButton('Sync from frame', '.v-dialog').hasAttribute('disabled')
    ).toBe(true);
    await click(findButton('Cancel', '.v-dialog'));
    await edit(1);
    expect(schedules()[0].binding.album_ids).toEqual([7]);

    release();
    await flushPromises();
    const state = (wrapper.vm as any).$.setupState;
    expect(state.deviceGalleryAlbumIds).toEqual([7]);
    expect(schedules()[0].binding.album_ids).toEqual([7]);
  });

  it('drops a config load of an earlier opening that finishes late', async () => {
    let release!: () => void;
    const pending = new Promise<void>((r) => (release = r));
    let first = true;
    const config = scheduleRoutes()['GET devices/1/config'];
    await mountSettings({
      ...scheduleRoutes(),
      'GET devices': { data: [unboundFrame] },
      'GET devices/1/config': async () => {
        if (first) {
          first = false;
          await pending;
        }
        return config;
      },
      'GET devices/1/albums': { data: { album_ids: [7] } },
    });
    // Opened, closed while its config loads, and opened again
    void edit(0);
    await flushPromises();
    await click(findButton('Cancel', '.v-dialog'));
    await edit(0);
    expect(schedules()[0].binding.album_ids).toEqual([7]);

    release();
    await flushPromises();
    expect(schedules()[0].binding).toMatchObject({
      key: 'gallery',
      album_ids: [7],
    });
  });

  it('drops a sync that finishes after the dialog was opened again', async () => {
    let release!: () => void;
    const pending = new Promise<void>((r) => (release = r));
    const hall = { ...unboundFrame, id: 2, name: 'Hall' };
    await mountSettings({
      ...scheduleRoutes(),
      'GET devices': { data: [unboundFrame, hall] },
      'GET devices/1/albums': { data: { album_ids: [7] } },
      'GET devices/2/config': scheduleRoutes()['GET devices/1/config'],
      'GET devices/2/albums': { data: { album_ids: [8] } },
      'POST devices/1/refresh': async () => {
        await pending;
        return {
          status: 409,
          data: {
            error: 'frame password required',
            code: 'frame_auth_required',
          },
        };
      },
    });
    await edit(0);
    click(findButton('Sync from frame', '.v-dialog'));
    await flushPromises();
    await click(findButton('Cancel', '.v-dialog'));
    await edit(1);
    release();
    await flushPromises();
    const state = (wrapper.vm as any).$.setupState;
    expect(state.editingDevice.id).toBe(2);
    expect(state.scheduleSourcesReady).toBe(true);
    expect(schedules()[0].binding.album_ids).toEqual([8]);
    expect(backend.calls('POST devices/2/refresh')).toEqual([]);
    // No password prompt for a frame no longer on screen
    expect(useFramePasswordPrompt().state.show).toBe(false);
  });

  it("shows an older frame's image source once its albums are in", async () => {
    let release!: () => void;
    const pending = new Promise<void>((r) => (release = r));
    await mountSettings({
      ...scheduleRoutes({ rotate_schedules: undefined }),
      'GET devices/1/albums': async () => {
        await pending;
        return { data: { album_ids: [7] } };
      },
    });
    void edit(0);
    await flushPromises();
    await click(tab('Auto rotate')!);
    // Not editable while its selection loads, which would overwrite an edit
    expect(() => inputByLabel('Source')).toThrow();
    release();
    await flushPromises();
    expect(inputByLabel('Source')).toBeTruthy();
  });

  it("keeps the frame's own source when saving, as nothing shows it", async () => {
    await mountSettings({
      ...scheduleRoutes(),
      'GET devices': { data: [{ ...boundFrame, source: '' }] },
    });
    await edit(0);
    await click(findButton('Save', '.v-dialog'));
    expect(backend.calls('PUT devices/1')[0].body.source).toBe('');
  });

  it("doesn't save a schedule whose albums would come from a frame selection that didn't load", async () => {
    await mountSettings({
      ...scheduleRoutes(),
      'GET devices': { data: [unboundFrame] },
      'GET devices/1/albums': { status: 500, data: { error: 'boom' } },
    });
    await edit(0);
    expect(schedules()[0].binding.album_ids).toBeNull();
    await click(findButton('Save', '.v-dialog'));
    expect(snackbar.message).toContain(
      "A schedule's albums couldn't be loaded"
    );
    // Nothing saved: the schedule would widen to all photos
    expect(backend.seen.filter((r) => r.method === 'PUT')).toEqual([]);
  });

  it('keeps the photo sources after syncing from the device', async () => {
    await mountSettings({
      ...scheduleRoutes(),
      'POST devices/1/refresh': { data: boundFrame },
    });
    await edit(0);
    await click(findButton('Sync from frame', '.v-dialog'));
    expect(backend.calls('POST devices/1/refresh')).toHaveLength(1);
    expect(schedules()[0].binding.key).toBe('gallery');
    await click(findButton('Save', '.v-dialog'));
    expect(
      backend.calls('PUT devices/1/schedules/0a1b2c3d')[0].body
    ).toMatchObject({ source: 'gallery' });
    expect(
      backend.calls('PUT devices/1/schedules/0a1b2c3d/albums')[0].body
    ).toEqual({ source: 'gallery', album_ids: [7] });
  });

  it('keeps the photo source of a schedule that stops fetching from here', async () => {
    await mountSettings(scheduleRoutes());
    await edit(0);
    schedules()[0].url = 'https://elsewhere/pic.jpg';
    await flushPromises();
    await click(findButton('Save', '.v-dialog'));
    expect(savedConfig().rotate_schedules[0].url).toBe(
      'https://elsewhere/pic.jpg'
    );
    // The frame may still fetch with it until it has the edit
    expect(
      backend.seen
        .filter((r) => r.path.startsWith('devices/1/schedules/0a'))
        .filter((r) => r.method === 'PUT')
    ).toEqual([]);
  });

  it("clears a schedule's photo source set back to the frame's", async () => {
    await mountSettings(scheduleRoutes());
    await edit(0);
    schedules()[0].binding.key = '';
    await click(findButton('Save', '.v-dialog'));
    expect(
      backend.calls('PUT devices/1/schedules/0a1b2c3d')[0].body
    ).toMatchObject({ source: '' });
  });

  it("keeps each source's albums while the photo source is switched", async () => {
    const stored: Record<string, any> = {
      gallery: { data: { album_ids: [7] } },
      immich: { data: { album_ids: [9] } },
      synology_photos: { status: 500, data: { error: 'boom' } },
    };
    await mountSettings({
      ...scheduleRoutes(),
      'GET devices/1/schedules/0a1b2c3d/albums': (req: any) =>
        stored[req.query.source],
    });
    await edit(0);
    await click(tab('Auto rotate')!);
    await click(document.querySelector('button[title="Edit schedule 1"]')!);
    const editor = wrapper.findComponent({ name: 'ScheduleBindingEditor' });
    const binding = (editor.props() as any).binding;
    const setKey = async (key: string) => {
      await (editor.vm as any).$.setupState.setKey(key);
      await flushPromises();
    };
    await setKey('fractal');
    await setKey('gallery');
    expect(binding.album_ids).toEqual([7]);
    // Another source's selection is read before it is shown or saved
    await setKey('immich');
    expect(binding.album_ids).toEqual([9]);
    await setKey('synology_photos');
    expect(binding.album_ids).toBeNull();
    await setKey('gallery');
    expect(binding.album_ids).toEqual([7]);
    await click(findButton('Done', '.v-dialog'));

    await click(findButton('Save', '.v-dialog'));
    expect(
      backend.calls('PUT devices/1/schedules/0a1b2c3d/albums')[0].body
    ).toEqual({ source: 'gallery', album_ids: [7] });
  });

  it('does not save the albums of a source that could not be read', async () => {
    await mountSettings({
      ...scheduleRoutes(),
      'GET devices/1/schedules/0a1b2c3d/albums': (req: any) =>
        req.query.source === 'gallery'
          ? { data: { album_ids: [7] } }
          : { status: 500, data: { error: 'boom' } },
    });
    await edit(0);
    await click(tab('Auto rotate')!);
    await click(document.querySelector('button[title="Edit schedule 1"]')!);
    const editor = wrapper.findComponent({ name: 'ScheduleBindingEditor' });
    await (editor.vm as any).$.setupState.setKey('immich');
    await flushPromises();
    await click(findButton('Done', '.v-dialog'));
    await click(findButton('Save', '.v-dialog'));
    expect(
      backend.calls('PUT devices/1/schedules/0a1b2c3d')[0].body
    ).toMatchObject({ source: 'immich' });
    expect(backend.calls('PUT devices/1/schedules/0a1b2c3d/albums')).toEqual(
      []
    );
  });

  it('adds the date to the photos of a schedule with a page', async () => {
    const full = {
      id: 4,
      name: 'Photo with info overlay',
      layout: 'photo_overlay',
      items: [
        { id: 'p', zone: 'photo', widget: 'core/photo', settings: {} },
        { id: 'd', zone: 'start', widget: 'core/date', settings: {} },
      ],
    };
    const photos = { key: 'photos', type: 'photos', label: 'Photos' };
    const widgets = [
      { id: 'core/photo', name: 'Photo', sizes: ['photo'], settings: [photos] },
      { id: 'core/date', name: 'Date', sizes: ['overlay'], settings: [] },
    ];
    const layouts = [
      {
        id: 'photo_overlay',
        zones: ['photo', 'start'],
        sizes: { photo: 'photo', start: 'overlay' },
      },
    ];
    let pages: any[] = [];
    await mountSettings({
      ...scheduleRoutes(),
      'GET pages': () => ({ data: pages }),
      // It was deleted
      'POST pages': () => {
        pages = [full];
        return { data: full };
      },
      'GET widgets': { data: { widgets, layouts } },
    });
    await edit(0);
    await click(tab('Auto rotate')!);
    await click(document.querySelector('button[title="Edit schedule 1"]')!);
    const add = () => findButton('Add date, weather or events', '.v-dialog');
    await click(add());
    expect(backend.calls('POST pages')[0].body.name).toBe(
      'Photo with info overlay'
    );
    expect(add).toThrow();
    // Only chosen so far
    expect(backend.calls('PUT devices/1/schedules/0a1b2c3d')).toEqual([]);
    await click(findButton('Done', '.v-dialog'));
    await click(findButton('Save', '.v-dialog'));
    const [{ body }] = backend.calls('PUT devices/1/schedules/0a1b2c3d');
    expect(body).toMatchObject({ source: 'page', page_id: 4 });
    expect(body.page_spots.p.settings.photos).toMatchObject({
      source: 'gallery',
      album_ids: [7],
    });
    expect(body.page_spots).not.toHaveProperty('d');
  });

  it('picks a photo source in the schedule dialog', async () => {
    await mountSettings(scheduleRoutes());
    await edit(0);
    await click(tab('Auto rotate')!);
    await click(document.querySelector('button[title="Edit schedule 2"]')!);
    expect(() => inputByLabel('Source on this server')).toThrow();
    const dialog = wrapper.findComponent({ name: 'RotationSchedule' });
    (dialog.vm as any).$.setupState.draftSource = 'server';
    await flushPromises();
    expect(inputByLabel('Source on this server')).toBeTruthy();
    const editor = wrapper.findComponent({ name: 'ScheduleBindingEditor' });
    const binding = (editor.props() as any).binding;
    // A schedule new to this server starts on the gallery
    expect(binding.key).toBe('gallery');
    // Shown alone, not with the list's first heading ("Built-in")
    expect(
      [
        ...editor.element
          .querySelector('.v-select')!
          .querySelectorAll('.v-select__selection'),
      ].map((e) => e.textContent!.trim())
    ).toEqual(['Gallery']);
    binding.album_ids = [7];
    (editor.vm as any).$.setupState.setKey('fractal');
    expect(binding.album_ids).toEqual([]);
    await click(findButton('Done', '.v-dialog'));
    expect(schedules()[1]).toMatchObject({
      url: serverUrl,
      manage_config: true,
      binding: { key: 'fractal' },
    });

    await click(findButton('Save', '.v-dialog'));
    expect(
      backend.calls('PUT devices/1/schedules/e4f5a6b7')[0].body
    ).toMatchObject({ source: 'fractal' });
    // A generated source has no albums.
    expect(backend.calls('PUT devices/1/schedules/e4f5a6b7/albums')).toEqual(
      []
    );
  });

  it('treats a stored config with only rotate_schedules as cron firmware', async () => {
    await mountSettings({
      ...scheduleRoutes(),
      'GET devices/1/config': {
        data: deviceConfig({ auto_rotate: true, rotate_schedules: [rest] }),
      },
    });
    await edit(0);
    await click(tab('Auto rotate')!);
    expect(findButton('Add schedule')).toBeTruthy();
    expect(document.body.textContent).not.toContain(
      'only supports a simple repeating interval'
    );
    await click(findButton('Save', '.v-dialog'));
    const config = backend.calls('PUT devices/1/config')[0].body.config;
    expect(config.rotate_schedules).toEqual([rest]);
    expect(config).not.toHaveProperty('rotate_interval');
  });

  it('keeps rotate_cron for firmware without schedules', async () => {
    await mountSettings({
      'GET devices': { data: [boundFrame] },
      'GET devices/1/config': {
        data: deviceConfig({ auto_rotate: true, rotate_cron: ['0 8 *'] }),
      },
    });
    await edit(0);
    await click(tab('Auto rotate')!);
    expect(document.body.textContent).not.toContain('Default (');
    await click(findButton('Save', '.v-dialog'));
    const config = backend.calls('PUT devices/1/config')[0].body.config;
    expect(config.rotate_cron).toEqual(['0 8 *']);
    expect(config).not.toHaveProperty('rotate_schedules');
    expect(backend.seen.filter((r) => r.path.includes('/schedules/'))).toEqual(
      []
    );
  });
});

describe('Settings Home Assistant', () => {
  const open = async (settings: any, over: Record<string, any> = {}) => {
    await mountSettings({
      'GET settings': { data: settings },
      'POST home-assistant/check': { data: { status: 'ok' } },
      ...over,
    });
    await click(tab('Settings')!);
  };
  const saved = () => backend.calls('POST settings').map((c: any) => c.body);

  it('saves the address and token on their own, then checks them', async () => {
    await open({});
    await typeInto(
      inputByLabel('Home Assistant address'),
      ' http://ha.local:8123 '
    );
    await typeInto(inputByLabel('Access token'), 'tok');
    await click(findButton('Save and check'));
    expect(saved()).toEqual([
      {
        settings: {
          home_assistant_url: 'http://ha.local:8123',
          home_assistant_token: 'tok',
        },
        clear: [],
      },
    ]);
    expect(backend.calls('POST home-assistant/check')).toHaveLength(1);
    expect(snackbar.message).toContain('pages can show it');
    expect(inputByLabel('Access token').value).toBe('');
    expect(inputByLabel('Access token').placeholder).toBe('(unchanged)');
  });

  it('forgets the token of an address that is removed', async () => {
    await open({
      home_assistant_url: 'http://ha.local:8123',
      has_home_assistant_token: true,
    });
    await typeInto(inputByLabel('Home Assistant address'), '');
    await click(findButton('Save and check'));
    expect(saved()[0].clear).toEqual(['home_assistant_token']);
    expect(backend.calls('POST home-assistant/check')).toHaveLength(0);
    expect(snackbar.message).toBe('Home Assistant is not used');
    expect(inputByLabel('Access token').placeholder).toBe('');
  });

  it('removes the token when asked to', async () => {
    await open({
      home_assistant_url: 'http://ha.local:8123',
      has_home_assistant_token: true,
    });
    const field = inputByLabel('Access token').closest('.v-field')!;
    await click(field.querySelector<HTMLElement>('.mdi-delete-outline')!);
    expect(saved()).toEqual([]);
    await click(findButton('Confirm'));
    expect(saved()).toEqual([
      { settings: {}, clear: ['home_assistant_token'] },
    ]);
  });

  it('needs no settings as a Home Assistant app', async () => {
    await open(
      { home_assistant_app: true },
      {
        'POST home-assistant/check': {
          status: 502,
          data: { error: 'install or update its integration', connected: true },
        },
      }
    );
    expect(document.body.textContent).not.toContain('Access token');
    await click(findButton('Check connection'));
    expect(saved()).toEqual([]);
    expect(snackbar.message).toContain('install or update');
    expect(snackbar.color).toBe('success'); // It is connected
  });
});
