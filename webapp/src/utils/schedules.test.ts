import { describe, it, expect } from 'vitest';
import serverUrlCases from '../../../testdata/server_image_urls.json';
import { compileCard, rawRules } from './cron';
import {
  copyBinding,
  cardFromSchedule,
  emptyBinding,
  fetchesFromServer,
  flattenCron,
  isServerImageUrl,
  newSchedule,
  newScheduleId,
  SCHEDULE_DEFAULTS,
  nextScheduleRuns,
  scheduleConflict,
  scheduleValid,
  schedulesForFrame,
  schedulesFromConfig,
  schedulesFromCron,
  serverOf,
  shareManageConfig,
} from './schedules';

describe('schedules', () => {
  it("shows a server's manage switch as the frame decides it", () => {
    expect(serverOf(' HTTP://Srv:9607/image?x')).toBe('http://srv:9607');
    expect(serverOf('')).toBe('');
    const items = schedulesFromConfig({
      rotate_schedules: [
        {
          id: 'a',
          cron: ['0 7 *'],
          source: 'url',
          url: 'http://srv/a',
          manage_config: true,
        },
        { id: 'b', cron: ['0 8 *'], source: 'url', url: 'http://SRV/b' },
        { id: 'c', cron: ['0 9 *'], url: 'http://ha/old', manage_config: true },
      ],
    })!;
    // A mixed server is refused; a dormant URL alone keeps its own
    expect(items.map((s) => s.manage_config)).toEqual([false, false, true]);
    const shared = shareManageConfig(items, {
      ...items[1],
      manage_config: true,
    });
    expect(shared.map((s) => s.manage_config)).toEqual([true, true, true]);
    expect(items[0].manage_config).toBe(false); // not mutated
  });

  it('makes 8-hex ids', () => {
    const ids = new Set(Array.from({ length: 20 }, newScheduleId));
    for (const id of ids) expect(id).toMatch(/^[0-9a-f]{8}$/);
    expect(ids.size).toBe(20);
  });

  it('reads rotate_schedules, or nothing from older firmware', () => {
    expect(schedulesFromConfig({ rotate_cron: ['0 * *'] })).toBeNull();
    const full = {
      id: '0a1b2c3d',
      cron: ['0 * *'],
      source: 'url',
      order: 'sequential',
      url: 'http://x',
      access_token: 'tok',
      http_header_key: 'K',
      http_header_value: 'V',
      save_downloaded_images: true,
      manage_config: true,
      future: 1,
    };
    const [a, b] = schedulesFromConfig({
      rotate_schedules: [full, { cron: ['5 * *'], source: 'sdcard' }],
      rotation_mode: 'url',
      image_url: 'http://legacy',
    })!;
    const { future: _f, ...settings } = full;
    expect(a).toEqual({ ...settings, binding: emptyBinding(), raw: full });
    // What a schedule lacks: the device-wide setting, else the default
    expect(b).toEqual({
      ...SCHEDULE_DEFAULTS,
      id: '',
      cron: ['5 * *'],
      source: 'url',
      url: 'http://legacy',
      binding: emptyBinding(),
      raw: { cron: ['5 * *'], source: 'sdcard' },
    });
  });

  it('sends the frame its schedules without bindings or settings it never had', () => {
    const [loaded] = schedulesFromConfig({
      rotate_schedules: [
        {
          id: '0a1b2c3d',
          cron: ['0 * *'],
          source: 'storage',
          url: 'http://stale',
          access_token: 'tok',
          future: 1,
        },
      ],
    })!;
    loaded.order = 'sequential';
    const added = newSchedule(true, loaded);
    added.source = 'url';
    added.url = ' http://ha/x.png ';
    added.binding.key = 'gallery';
    expect(schedulesForFrame([loaded, added])).toEqual([
      // The frame's own fields stay; a default it didn't report isn't sent
      {
        id: '0a1b2c3d',
        cron: ['0 * *'],
        source: 'storage',
        order: 'sequential',
        url: 'http://stale',
        access_token: 'tok',
        future: 1,
      },
      {
        id: added.id,
        cron: added.cron,
        source: 'url',
        order: 'sequential',
        url: 'http://ha/x.png',
        access_token: 'tok',
      },
    ]);
    expect(flattenCron([loaded, added])).toEqual(['0 * *', ...added.cron]);
  });

  it('copies the settings of a schedule into a new one, not its id, rules or photo source', () => {
    const from = schedulesFromCron(['0 8 *'])[0];
    Object.assign(from, { id: '0a1b2c3d', source: 'url', access_token: 't' });
    from.binding = {
      key: 'gallery',
      rotation_order: 'newest_first',
      collage: true,
      album_ids: [7],
      albums: { gallery: [7], immich: null },
      ai: { provider: 'openai', model: 'm', prompt: 'A fox' },
      addresses: 'http://a/1.jpg',
      page_id: 3,
      setups: { 3: { a: { widget: 'none' } } },
    };
    const copy = copyBinding(from.binding);
    expect(copy).toEqual(from.binding);
    copy.ai!.prompt = 'A hen';
    expect(from.binding.ai!.prompt).toBe('A fox');
    copy.setups[4] = {};
    expect(from.binding.setups[4]).toBeUndefined();
    const added = newSchedule(true, from);
    expect(added).toMatchObject({ source: 'url', access_token: 't', raw: {} });
    expect(added.id).not.toBe(from.id);
    expect(added.cron).not.toEqual(from.cron);
    // A new schedule starts on the whole gallery, not the copied albums
    expect(added.binding).toEqual({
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
    expect(newSchedule(false)).toMatchObject(SCHEDULE_DEFAULTS);
    expect(newSchedule(false).binding.key).toBe('gallery');
  });

  it('turns a schedule back into one builder card', () => {
    const times = cardFromSchedule(['0 8 1-5', '30 12 1-5']);
    expect(times.raw).toBeNull();
    expect(times.times).toEqual(['08:00', '12:30']);
    expect(compileCard(times)).toEqual(['0 8 1-5', '30 12 1-5']);

    // Different days, or a mix of kinds, can't be one builder card.
    for (const cron of [
      ['0 8 1-5', '30 12 *'],
      ['0 */2 *', '30 12 *'],
    ]) {
      const card = cardFromSchedule(cron);
      expect(card.raw).toBe(cron.join('\n'));
      expect(compileCard(card)).toEqual(cron);
    }
    expect(cardFromSchedule(['0 */12 *']).mode).toBe('interval');
  });

  it('splits raw expressions on ;', () => {
    expect(rawRules(' 0 * * ;; 5 8 1-5 ')).toEqual(['0 * *', '5 8 1-5']);
    expect(rawRules('0 7 *\n\n 30 12 1-5 \n0 20 *; 0 21 *')).toEqual([
      '0 7 *',
      '30 12 1-5',
      '0 20 *',
      '0 21 *',
    ]);
    expect(rawRules('  ')).toEqual(['']);
  });

  it('checks every rule of a schedule', () => {
    const [s] = schedulesFromCron(['0 * *']);
    expect(scheduleValid(s)).toBe(true);
    expect(scheduleValid({ ...s, cron: ['0 * *', '99 * *'] })).toBe(false);
    expect(scheduleValid({ ...s, cron: [] })).toBe(false);
  });

  // The cases the backend's serverImageURL is tested with too
  it.each(serverUrlCases.cases)(
    "tells this server's image URLs: $url (base $base, at $host)",
    ({ url, base, host, want }) => {
      expect(isServerImageUrl(url, base, host.split(':')[0])).toBe(want);
    }
  );

  it('knows which schedules fetch from this server', () => {
    const server = 'http://photos.lan:9607/image';
    const here = (url: string) =>
      isServerImageUrl(url, 'http://photos.lan:9607', 'ha.lan');
    const f = (source: any, url: string) =>
      fetchesFromServer({ source, url }, here);
    expect(f('url', server)).toBe(true);
    expect(f('url', `${server}?x=1`)).toBe(false);
    expect(f('storage', server)).toBe(false);
    expect(f('url', 'http://other/x')).toBe(false);
  });

  // Monday 2026-01-05 07:59 local time.
  const from = new Date(2026, 0, 5, 7, 59);

  it('gives a shared minute to the first schedule', () => {
    const runs = nextScheduleRuns(
      [{ cron: ['0 8 *'] }, { cron: ['0 * *'] }],
      from,
      2
    );
    expect(runs.map((r) => [r.at.getHours(), r.index])).toEqual([
      [8, 0],
      [9, 1],
    ]);
  });

  it('finds the first minute two different schedules share', () => {
    const c = scheduleConflict(
      [
        { cron: ['0 9 *'], label: 'URL' },
        { cron: ['0 */3 *'], label: 'URL' },
        { cron: ['0 9,12 *'], label: 'Storage' },
      ],
      from
    );
    expect(c).toMatchObject({ first: 0, second: 2 });
    expect(c!.at.getHours()).toBe(9);
    expect(
      scheduleConflict(
        [
          { cron: ['0 9 *'], label: 'URL' },
          { cron: ['0 * *'], label: 'URL' },
        ],
        from
      )
    ).toBeNull();
  });
});
