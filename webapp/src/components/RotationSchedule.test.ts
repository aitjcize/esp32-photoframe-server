import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import { h } from 'vue';
import { usePagesStore } from '../stores/pages';
import RotationSchedule from './RotationSchedule.vue';
import {
  bodyText,
  click,
  findButton,
  flushPromises,
  inputByLabel,
  mountWithVuetify,
  typeInto,
} from '../test/helpers';
import {
  SCHEDULE_DEFAULTS,
  emptyBinding,
  schedulesFromCron,
  type ScheduleItem,
} from '../utils/schedules';

let wrapper: ReturnType<typeof mountWithVuetify>;
afterEach(() => wrapper?.unmount());

function mountSchedule(props: Record<string, any>, slots: any = {}) {
  wrapper = mountWithVuetify(RotationSchedule, {
    props: {
      ...props,
      'onUpdate:modelValue': (v: ScheduleItem[]) =>
        wrapper.setProps({ modelValue: v }),
    } as any,
    slots,
  });
  return wrapper;
}

const SERVER = 'http://photos.lan:9607';
const schedule = (
  id: string,
  cron: string[],
  source: 'storage' | 'url' = 'storage',
  url = '',
  more: Partial<ScheduleItem> = {}
): ScheduleItem => ({
  ...SCHEDULE_DEFAULTS,
  id,
  cron,
  source,
  url,
  binding: emptyBinding(),
  raw: {},
  ...more,
});

const emitted = () =>
  (wrapper.emitted('update:modelValue') || []).map(
    (e) => e[0] as ScheduleItem[]
  );
const last = () => emitted()[emitted().length - 1];
const crons = () => last().map((s) => s.cron);
const state = () => (wrapper.vm as any).$.setupState;
const edit = (n: number) =>
  click(document.querySelector(`button[title="Edit schedule ${n}"]`)!);
const done = () => click(findButton('Done', '.v-dialog'));
const from = async (source: 'storage' | 'url' | 'server') => {
  state().draftSource = source;
  await flushPromises();
};

describe('RotationSchedule', () => {
  it('lists the schedules without emitting a normalized copy', async () => {
    mountSchedule({
      modelValue: schedulesFromCron(['0 */12 *', '30 8,18 1-5']),
    });
    await flushPromises();
    expect(bodyText()).toContain('Schedule 1');
    expect(bodyText()).toContain('Rotate every 12 hours, every day');
    expect(bodyText()).toContain('Rotate at 8:30 AM, 6:30 PM, weekdays');
    expect(emitted()).toEqual([]);
  });

  it('adds a schedule from the dialog, and Cancel adds nothing', async () => {
    mountSchedule({ modelValue: schedulesFromCron(['0 */12 *']) });
    await click(findButton('Add schedule'));
    expect(bodyText()).toContain('New schedule');
    await click(findButton('Cancel', '.v-dialog'));
    expect(emitted()).toEqual([]);

    await click(findButton('Add schedule'));
    await done();
    expect(crons()).toEqual([['0 */12 *'], ['0 */12 *']]);
    expect(bodyText()).toContain('Schedule 2');
  });

  it('edits a schedule in place and keeps its id', async () => {
    mountSchedule({
      modelValue: [schedule('0a1b2c3d', ['0 */12 *'], 'storage')],
      supportsSources: true,
    });
    await edit(1);
    await click(findButton('Weekdays', '.v-dialog'));
    expect(emitted()).toEqual([]);
    await done();
    expect(last()).toEqual([schedule('0a1b2c3d', ['0 */12 1-5'], 'storage')]);
  });

  it('deletes a schedule but never the last one', async () => {
    mountSchedule({ modelValue: schedulesFromCron(['0 */12 *', '0 */6 *']) });
    await click(document.querySelector('button[title="Delete schedule 1"]')!);
    expect(crons()).toEqual([['0 */6 *']]);
    expect(document.querySelector('.mdi-delete')).toBeNull();
  });

  it('custom days start on Mon-Fri and keep at least one day', async () => {
    mountSchedule({ modelValue: schedulesFromCron(['0 */12 *']) });
    await edit(1);
    await click(findButton('Custom', '.v-dialog'));
    const chip = (label: string) =>
      Array.from(document.querySelectorAll('.v-dialog .v-chip')).find(
        (c) => (c.textContent || '').trim() === label
      ) as HTMLElement;
    for (const d of ['Tue', 'Wed', 'Thu', 'Fri', 'Mon']) await click(chip(d));
    await click(chip('Sun'));
    await done();
    // Mon was the last day left: it stayed.
    expect(crons()).toEqual([['0 */12 0,1']]);
  });

  it('specific times at different minutes stay one schedule', async () => {
    mountSchedule({ modelValue: schedulesFromCron(['0 */12 *']) });
    await edit(1);
    await click(findButton('At specific times', '.v-dialog'));
    await click(findButton('Add time', '.v-dialog'));
    const times = document.querySelectorAll('.v-dialog input[type="time"]');
    await typeInto(times[1] as HTMLInputElement, '12:30');
    await done();
    expect(crons()).toEqual([['0 8 *', '30 12 *']]);
    expect(bodyText()).toContain('Rotate at 8:00 AM, 12:30 PM, every day');
  });

  it('edits raw cron expressions, a rule per line or separated by ;', async () => {
    mountSchedule({ modelValue: schedulesFromCron(['0 */12 *']) });
    await edit(1);
    await click(findButton('Advanced (cron)', '.v-dialog'));
    const raw = document.querySelector(
      '.v-dialog textarea'
    ) as HTMLTextAreaElement;
    expect(raw.value).toBe('0 */12 *');
    await typeInto(raw, '99 * *');
    expect(bodyText()).toContain('Invalid cron expression');
    expect(findButton('Done', '.v-dialog').disabled).toBe(true);
    await typeInto(raw, '15 9 *\n0 */3 0,6; 0 20 *');
    await done();
    expect(crons()).toEqual([['15 9 *', '0 */3 0,6', '0 20 *']]);
    expect(bodyText()).toContain('Custom: 15 9 *; 0 */3 0,6; 0 20 *');
  });

  it('warns when the schedules need more rules than the device takes', async () => {
    const eight = Array.from({ length: 8 }, (_, i) => `${i} 9 *`);
    mountSchedule({ modelValue: schedulesFromCron(eight) });
    await flushPromises();
    expect(bodyText()).toContain(
      'This uses 8 rules, but the frame supports at most 7.'
    );
    expect(findButton('Add schedule').disabled).toBe(true);
  });

  it('refuses a schedule that would go over the rule budget', async () => {
    const six = Array.from({ length: 6 }, (_, i) => `${i} 9 *`);
    mountSchedule({ modelValue: schedulesFromCron(six) });
    await click(findButton('Add schedule'));
    await click(findButton('At specific times', '.v-dialog'));
    await click(findButton('Add time', '.v-dialog'));
    const times = document.querySelectorAll('.v-dialog input[type="time"]');
    await typeInto(times[1] as HTMLInputElement, '12:30');
    expect(bodyText()).toContain('The schedules would use 8 rules');
    expect(findButton('Done', '.v-dialog').disabled).toBe(true);
  });

  it('follows a new modelValue from the parent', async () => {
    mountSchedule({ modelValue: schedulesFromCron(['0 */12 *']) });
    await wrapper.setProps({ modelValue: schedulesFromCron(['0 */3 0,6']) });
    await flushPromises();
    expect(bodyText()).toContain('Rotate every 3 hours, weekends');
    expect(emitted()).toEqual([]);
  });

  it('offers only an interval on firmware without cron support', async () => {
    mountSchedule({
      modelValue: schedulesFromCron(['*/30 * *']),
      supportsCron: false,
    });
    await flushPromises();
    expect(bodyText()).toContain(
      "This frame's firmware only supports a simple repeating interval."
    );
    expect(bodyText()).toContain('Rotate every 30 minutes, every day');
    expect(() => findButton('Add schedule')).toThrow();
    await edit(1);
    expect(() => findButton('Advanced (cron)', '.v-dialog')).toThrow();
    expect(() => findButton('Weekdays', '.v-dialog')).toThrow();
  });

  describe('sources', () => {
    it('has no source picker on firmware without schedule sources', async () => {
      mountSchedule({ modelValue: schedulesFromCron(['0 */12 *']) });
      await edit(1);
      expect(document.querySelector('.v-dialog')!.textContent).not.toContain(
        'Source'
      );
    });

    it('gives a new schedule its own id', async () => {
      mountSchedule({
        modelValue: [schedule('0a1b2c3d', ['0 */12 *'])],
        supportsSources: true,
      });
      await click(findButton('Add schedule'));
      await done();
      expect(last()[1].id).toMatch(/^[0-9a-f]{8}$/);
      expect(last()[1].id).not.toBe('0a1b2c3d');
    });

    it("saves a schedule's source settings", async () => {
      mountSchedule({
        modelValue: [schedule('0a1b2c3d', ['0 */12 *'])],
        supportsSources: true,
      });
      expect(bodyText()).toContain('every day · Storage');
      await edit(1);
      expect(inputByLabel('Order')).toBeTruthy();
      state().draft.source = 'url';
      await flushPromises();
      expect(() => inputByLabel('Order')).toThrow();
      await typeInto(inputByLabel('Image URL'), 'ftp://x');
      expect(findButton('Done', '.v-dialog').disabled).toBe(true);
      await typeInto(inputByLabel('Image URL'), ' http://ha.local/dash.png ');
      await typeInto(inputByLabel('Access token'), 'tok');
      await typeInto(inputByLabel('Custom header name'), 'X-Key');
      await typeInto(inputByLabel('Custom header value'), 'v');
      await click(
        document.querySelector(
          '.v-dialog input[type="checkbox"]'
        ) as HTMLInputElement
      );
      state().draft.manage_config = true;
      await done();
      expect(last()[0]).toEqual(
        schedule('0a1b2c3d', ['0 */12 *'], 'url', 'http://ha.local/dash.png', {
          access_token: 'tok',
          http_header_key: 'X-Key',
          http_header_value: 'v',
          save_downloaded_images: true,
          manage_config: true,
        })
      );
      expect(bodyText()).toContain('every day · URL: ha.local');
    });

    it('starts a new schedule with the settings of the one before', async () => {
      const first = schedule('0a1b2c3d', ['0 8 *'], 'url', 'https://x/pic', {
        access_token: 'secret',
        raw: { id: '0a1b2c3d', future: 1 },
      });
      first.binding.key = 'gallery';
      mountSchedule({ modelValue: [first], supportsSources: true });
      await click(findButton('Add schedule'));
      expect(inputByLabel('Access token').value).toBe('secret');
      await done();
      const added = last()[1];
      expect(added).toMatchObject({
        source: 'url',
        url: 'https://x/pic',
        access_token: 'secret',
        raw: {},
      });
      expect(added.id).not.toBe('0a1b2c3d');
      expect(added.binding.key).toBe('gallery');
    });

    it('has a second column only for a page that is there', async () => {
      const page = { id: 3, name: 'Morning', layout: 'dashboard', items: [] };
      const one = schedule('0a1b2c3d', ['0 */12 *'], 'url', `${SERVER}/image`);
      one.binding = { ...emptyBinding(), key: 'page' };
      mountSchedule(
        {
          modelValue: [one],
          supportsSources: true,
          serverImageUrl: `${SERVER}/image`,
          serverBaseUrl: SERVER,
        },
        { binding: () => h('div') }
      );
      usePagesStore().pages = [page];
      await edit(1);
      const side = () => document.querySelector('.v-dialog .side');
      expect(side()).toBeNull();
      state().draft.binding.page_id = 3;
      await flushPromises();
      expect(side()).toBeTruthy();
      // Deleted meanwhile
      usePagesStore().pages = [];
      await flushPromises();
      expect(side()).toBeNull();
    });

    it('offers the photo source only to schedules that fetch from this server', async () => {
      const slots = {
        binding: ({ binding }: any) =>
          h('div', { class: 'binding-slot' }, `binding:${binding.key}`),
      };
      mountSchedule(
        {
          modelValue: [schedule('0a1b2c3d', ['0 */12 *'])],
          supportsSources: true,
          serverImageUrl: 'http://photos.lan:9607/image',
          serverBaseUrl: 'http://photos.lan:9607',
        },
        slots
      );
      await edit(1);
      const slot = () => document.querySelector('.v-dialog .binding-slot');
      expect(slot()).toBeNull();
      await from('url');
      expect(slot()).toBeNull();
      // This server: its URL, managed by it, no token to type
      await from('server');
      expect(slot()).not.toBeNull();
      expect(state().draft.url).toBe('http://photos.lan:9607/image');
      expect(() => inputByLabel('Access token')).toThrow();
      expect(() => inputByLabel('Image URL')).toThrow();
      state().draft.manage_config = false;
      await done();
      expect(last()[0]).toMatchObject({
        url: 'http://photos.lan:9607/image',
        manage_config: true,
      });
      expect(bodyText()).toContain('every day · This server');

      await edit(1);
      state().draft.url = 'http://elsewhere/img.png';
      await flushPromises();
      expect(slot()).toBeNull();
      expect(inputByLabel('Access token')).toBeTruthy();
    });

    it('knows a schedule at another address sending its token', async () => {
      // The dashboard is at photos.lan; the frame fetches from the IP
      const ip = 'http://192.168.1.5:9607/image';
      const props = {
        modelValue: [
          schedule('0a1b2c3d', ['0 */12 *'], 'url', ip, {
            access_token: 'device-token',
            manage_config: true,
          }),
        ],
        supportsSources: true,
        serverImageUrl: 'http://photos.lan:9607/image',
        serverBaseUrl: 'http://photos.lan:9607',
      };
      mountSchedule(props);
      expect(bodyText()).toContain('URL: 192.168.1.5:9607');
      wrapper.unmount();

      mountSchedule(
        { ...props, serverUrls: [ip] },
        { binding: () => h('div', { class: 'binding-slot' }) }
      );
      expect(bodyText()).toContain('every day · This server');
      await edit(1);
      expect(document.querySelector('.v-dialog .binding-slot')).not.toBeNull();
      expect(() => inputByLabel('Access token')).toThrow();
      await done();
      expect(last()[0]).toMatchObject({
        url: ip,
        access_token: 'device-token',
        manage_config: true,
      });
    });

    it("never takes this server's token or management to another URL", async () => {
      const server = 'http://photos.lan:9607/image';
      const ours = () =>
        schedule('0a1b2c3d', ['0 */12 *'], 'url', server, {
          access_token: 'device-token',
          manage_config: true,
        });

      // Another source chosen
      mountSchedule({
        modelValue: [ours()],
        supportsSources: true,
        serverImageUrl: server,
        serverBaseUrl: 'http://photos.lan:9607',
      });
      await edit(1);
      await from('url');
      expect(inputByLabel('Access token').value).toBe('');
      await typeInto(inputByLabel('Image URL'), 'https://other.example/image');
      await done();
      expect(last()[0]).toMatchObject({
        url: 'https://other.example/image',
        access_token: '',
        manage_config: false,
      });
      wrapper.unmount();

      // Another URL put over this server's
      mountSchedule({
        modelValue: [ours()],
        supportsSources: true,
        serverImageUrl: server,
        serverBaseUrl: 'http://photos.lan:9607',
      });
      await edit(1);
      state().draft.url = 'https://other.example/image';
      await flushPromises();
      await done();
      expect(last()[0]).toMatchObject({
        access_token: '',
        manage_config: false,
      });
      wrapper.unmount();

      // A token typed for the schedule's own URL comes back
      mountSchedule({
        modelValue: [
          schedule('0a1b2c3d', ['0 */12 *'], 'url', 'https://x/pic', {
            access_token: 'mine',
          }),
        ],
        supportsSources: true,
        serverImageUrl: server,
        serverBaseUrl: 'http://photos.lan:9607',
      });
      await edit(1);
      await from('server');
      await from('url');
      expect(inputByLabel('Access token').value).toBe('mine');
      expect(inputByLabel('Image URL').value).toBe('https://x/pic');
    });

    it('returns from storage to what it showed from this server', async () => {
      const ip = 'http://192.168.1.5:9607/image';
      const s = schedule('0a1b2c3d', ['0 */12 *'], 'url', ip, {
        access_token: 'device-token',
        manage_config: true,
      });
      s.binding.key = 'conn:3';
      s.binding.album_ids = [7];
      mountSchedule({
        modelValue: [s],
        supportsSources: true,
        serverImageUrl: 'http://photos.lan:9607/image',
        serverBaseUrl: 'http://photos.lan:9607',
        serverUrls: [ip],
      });
      await edit(1);
      expect(state().draftSource).toBe('server');
      await from('storage');
      expect(inputByLabel('Order')).toBeTruthy();
      await done();
      expect(last()[0]).toMatchObject({
        source: 'storage',
        url: '',
        access_token: '',
        manage_config: false,
      });

      await edit(1);
      expect(state().draftSource).toBe('storage');
      // A URL of its own is not this server's
      await from('url');
      expect(inputByLabel('Image URL').value).toBe('');
      await from('storage');
      await from('server');
      await done();
      expect(last()[0]).toMatchObject({
        source: 'url',
        manage_config: true,
        binding: { key: 'conn:3', album_ids: [7] },
      });
    });

    it('keeps the address and token of this server through a change of mind', async () => {
      const ip = 'http://192.168.1.5:9607/image';
      mountSchedule({
        modelValue: [
          schedule('0a1b2c3d', ['0 */12 *'], 'url', ip, {
            access_token: 'device-token',
            manage_config: true,
          }),
        ],
        supportsSources: true,
        serverImageUrl: 'http://photos.lan:9607/image',
        serverBaseUrl: 'http://photos.lan:9607',
        serverUrls: [ip],
      });
      await edit(1);
      await from('storage');
      await from('url');
      await from('server');
      await done();
      expect(last()[0]).toMatchObject({
        url: ip,
        access_token: 'device-token',
        manage_config: true,
      });
    });

    it('takes nothing of this server along from storage to a URL', async () => {
      const server = 'http://photos.lan:9607/image';
      const props = {
        supportsSources: true,
        serverImageUrl: server,
        serverBaseUrl: 'http://photos.lan:9607',
      };
      const elsewhere = async () => {
        await from('url');
        expect(inputByLabel('Image URL').value).toBe('');
        expect(inputByLabel('Access token').value).toBe('');
        await typeInto(inputByLabel('Image URL'), 'https://other.example/a');
        await done();
        expect(last()[last().length - 1]).toMatchObject({
          url: 'https://other.example/a',
          access_token: '',
          manage_config: false,
        });
      };
      const ours = (id: string, source: 'storage' | 'url') =>
        schedule(id, ['0 8 *'], source, server, {
          access_token: 'device-token',
          manage_config: true,
        });

      // While another schedule stays on this server
      mountSchedule({
        ...props,
        modelValue: [ours('00000001', 'url'), ours('00000002', 'url')],
      });
      await edit(2);
      await from('storage');
      await done();
      expect(last().map((s) => s.manage_config)).toEqual([true, false]);
      await edit(2);
      await elsewhere();
      wrapper.unmount();

      // Set to storage on the frame, which keeps the rest
      mountSchedule({ ...props, modelValue: [ours('00000001', 'storage')] });
      await edit(1);
      await elsewhere();
    });

    it("sends this server its own token, not another URL's", async () => {
      const ip = 'http://192.168.1.5:9607/image';
      mountSchedule({
        modelValue: [
          schedule('00000001', ['0 8 *'], 'url', ip, {
            access_token: 'device-token',
            manage_config: true,
          }),
          schedule('00000002', ['0 9 *'], 'url', 'https://x/pic', {
            access_token: 'mine',
          }),
        ],
        supportsSources: true,
        serverImageUrl: 'http://photos.lan:9607/image',
        serverBaseUrl: 'http://photos.lan:9607',
        serverUrls: [ip],
      });
      await edit(2);
      await typeInto(inputByLabel('Image URL'), ip);
      expect(state().draftSource).toBe('server');
      await done();
      expect(last()[1]).toMatchObject({
        url: ip,
        access_token: 'device-token',
      });
    });

    it('offers this server only if it has an address for frames', async () => {
      const titles = () => state().sourceItems.map((i: any) => i.title);
      const props = { modelValue: [schedule('0a1b2c3d', ['0 */12 *'])] };
      mountSchedule({ ...props, supportsSources: true });
      await edit(1);
      expect(titles()).toEqual(['Frame storage', 'URL']);
      await wrapper.setProps({ serverImageUrl: 'http://photos.lan/image' });
      expect(titles()).toEqual(['Frame storage', 'URL', 'This server']);
    });

    it('one manage switch per server, on while any schedule uses this one', async () => {
      const server = 'http://photos.lan:9607/image';
      mountSchedule({
        modelValue: [
          schedule('00000001', ['0 8 *'], 'url', 'http://ha.local:8123/a.png'),
          schedule('00000002', ['0 9 *'], 'url', 'http://ha.local:8123/b.png'),
          schedule('00000003', ['0 10 *'], 'url', 'http://ha.local/c.png'),
        ],
        supportsSources: true,
        serverImageUrl: server,
        serverBaseUrl: 'http://photos.lan:9607',
      });
      await edit(2);
      expect(bodyText()).toContain(
        'Applies to every schedule using this server.'
      );
      state().draft.manage_config = true;
      await done();
      expect(last().map((s) => s.manage_config)).toEqual([true, true, false]);
      await edit(1);
      expect(state().draft.manage_config).toBe(true);
      state().draft.manage_config = false;
      await done();
      expect(last().map((s) => s.manage_config)).toEqual([false, false, false]);
      wrapper.unmount();

      // Another URL on this server can't turn it off for the schedule on it
      mountSchedule({
        modelValue: [
          schedule('00000001', ['0 8 *'], 'url', server, {
            manage_config: true,
          }),
          schedule(
            '00000002',
            ['0 9 *'],
            'url',
            'http://photos.lan:9607/other'
          ),
        ],
        supportsSources: true,
        serverImageUrl: server,
        serverBaseUrl: 'http://photos.lan:9607',
      });
      await edit(2);
      expect(state().draftManageForced).toBe(true);
      await done();
      expect(last().map((s) => s.manage_config)).toEqual([true, true]);
    });

    it('names a bound schedule by its photo source', async () => {
      const bound = schedule('0a1b2c3d', ['0 */12 *'], 'url', 'http://s/image');
      bound.binding.key = 'conn:3';
      mountSchedule({
        modelValue: [bound],
        supportsSources: true,
        serverImageUrl: 'http://s/image',
        serverBaseUrl: 'http://s',
        bindingLabel: (b: any) => `Immich ${b.key}`,
      });
      await flushPromises();
      expect(bodyText()).toContain('every day · Immich conn:3');
    });
  });

  describe('upcoming rotations', () => {
    // Monday 2026-01-05 20:10 local time.
    const now = new Date(2026, 0, 5, 20, 10);
    const label = (d: Date) =>
      d.toLocaleString([], {
        weekday: 'short',
        hour: '2-digit',
        minute: '2-digit',
      });
    const chips = () =>
      Array.from(document.querySelectorAll('.v-chip')).map((c) =>
        (c.textContent || '').trim()
      );

    beforeEach(() => {
      vi.useFakeTimers({ toFake: ['Date'] });
      vi.setSystemTime(now);
    });
    afterEach(() => vi.useRealTimers());

    it('lists the next four runs after now', async () => {
      mountSchedule({ modelValue: schedulesFromCron(['0 * *']) });
      await flushPromises();
      expect(bodyText()).toContain('Upcoming rotations');
      expect(chips()).toEqual(
        [21, 22, 23, 24].map((h) => label(new Date(2026, 0, 5, h, 0)))
      );
    });

    it('skips runs inside the quiet hours', async () => {
      // Quiet 22:00-07:00: after 21:00 the next runs are the next morning's.
      mountSchedule({
        modelValue: schedulesFromCron(['0 * *']),
        sleep: { enabled: true, start: 22 * 60, end: 7 * 60 },
      });
      await flushPromises();
      expect(chips()).toEqual([
        label(new Date(2026, 0, 5, 21, 0)),
        label(new Date(2026, 0, 6, 7, 0)),
        label(new Date(2026, 0, 6, 8, 0)),
        label(new Date(2026, 0, 6, 9, 0)),
      ]);
    });

    it('ignores quiet hours that are switched off', async () => {
      mountSchedule({
        modelValue: schedulesFromCron(['0 * *']),
        sleep: { enabled: false, start: 22 * 60, end: 7 * 60 },
      });
      await flushPromises();
      expect(chips()[1]).toBe(label(new Date(2026, 0, 5, 22, 0)));
    });

    it('tags each run with its source, and notes a shared minute', async () => {
      mountSchedule({
        modelValue: [
          schedule('0a1b2c3d', ['0 21 *'], 'url'),
          schedule('e4f5a6b7', ['0 */3 *'], 'storage'),
        ],
        supportsSources: true,
      });
      await flushPromises();
      expect(chips()).toEqual([
        `${label(new Date(2026, 0, 5, 21, 0))} · URL`,
        `${label(new Date(2026, 0, 6, 0, 0))} · Storage`,
        `${label(new Date(2026, 0, 6, 3, 0))} · Storage`,
        `${label(new Date(2026, 0, 6, 6, 0))} · Storage`,
      ]);
      expect(bodyText()).toContain(
        `Schedules 1 and 2 both rotate at ${label(new Date(2026, 0, 5, 21, 0))} with different sources; Schedule 1 wins.`
      );
    });

    it('needs no note when the schedules show the same', async () => {
      mountSchedule({
        modelValue: [
          schedule('0a1b2c3d', ['0 21 *'], 'storage'),
          schedule('e4f5a6b7', ['0 */3 *']),
        ],
        supportsSources: true,
        defaultSource: 'storage',
      });
      await flushPromises();
      expect(bodyText()).not.toContain('both rotate');
      expect(chips()[0]).toBe(label(new Date(2026, 0, 5, 21, 0)));
    });
  });
});
