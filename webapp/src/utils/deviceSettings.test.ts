import { immichIcon } from './brandIcons';
import { describe, it, expect } from 'vitest';
import type { Connection } from '../stores/connections';
import {
  aiModelOptionsForProvider,
  albumOptionsForDevice,
  batteryIcon,
  connectionIdOfKey,
  defaultAiModel,
  deviceNameToHostname,
  deviceSourceItems,
  deviceSourceKeyFor,
  deviceURL,
  formatAgo,
  formatReportedAt,
  getLayoutPreviewSvg,
  hhmmToMinutes,
  statusUrlRule,
  imageUrlFor,
  defaultPaletteOf,
  inksOf,
  withoutMissingInks,
  isGrayscaleDisplay,
  isUpsideDown,
  matchingPreset,
  minutesToHHMM,
  orientationOptions,
  parseStoredJSON,
  sourceOfKey,
  sourceTitle,
  scalingOf,
} from './deviceSettings';

const conn = (
  id: number,
  source: string,
  over: Partial<Connection> = {}
): Connection => ({
  id,
  source,
  name: `${source}-${id}`,
  enabled: true,
  connected: true,
  config: {},
  created_at: '',
  ...over,
});

describe('scalingOf', () => {
  it('goes by the frame, then by the older setting', () => {
    const old = { display_mode: 'fit', background_color: 'black' };
    expect(scalingOf({})).toEqual({ whole: false, background: 'white' });
    expect(scalingOf(old)).toEqual({ whole: true, background: 'black' });
    const own = (settings: object) => ({
      ...old,
      device_processing_settings: JSON.stringify(settings),
    });
    expect(scalingOf(own({ scaleMode: 'cover' })).whole).toBe(false);
    expect(scalingOf(own({ backgroundColor: 'red' }))).toEqual({
      whole: true,
      background: 'red',
    });
    expect(scalingOf({ ...old, device_processing_settings: '{' })).toEqual({
      whole: true,
      background: 'black',
    });
  });
});

describe('deviceNameToHostname', () => {
  it.each([
    ['Living Room', 'living-room'],
    ['  Kitchen  Frame!! ', 'kitchen-frame'],
    ['ÜberFrame 2', 'berframe-2'],
    ['a--b__c', 'a-b-c'],
    ['!!!', 'photoframe'],
    ['', 'photoframe'],
    ['Frame-01', 'frame-01'],
  ])('%j becomes %j', (name, want) => {
    expect(deviceNameToHostname(name)).toBe(want);
  });
});

describe('batteryIcon', () => {
  it.each([
    [100, 'mdi-battery'],
    [95, 'mdi-battery'],
    [94, 'mdi-battery-90'],
    [55, 'mdi-battery-60'],
    [12, 'mdi-battery-10'],
    [6, 'mdi-battery-10'],
    [5, 'mdi-battery-outline'],
    [0, 'mdi-battery-outline'],
  ])('%i%% shows %s', (level, icon) => {
    expect(batteryIcon(level)).toBe(icon);
  });
});

describe('formatReportedAt', () => {
  it('is unknown without a valid time', () => {
    expect(formatReportedAt()).toBe('unknown');
    expect(formatReportedAt('')).toBe('unknown');
    expect(formatReportedAt('not a date')).toBe('unknown');
  });

  it('formats a valid time in the browser locale', () => {
    const iso = '2026-03-04T05:06:07Z';
    expect(formatReportedAt(iso)).toBe(new Date(iso).toLocaleString());
  });
});

describe('formatAgo', () => {
  const now = Date.parse('2026-03-04T12:00:00Z');
  it.each([
    ['2026-03-04T12:00:05Z', 'just now'],
    ['2026-03-04T11:59:01Z', 'just now'],
    ['2026-03-04T11:58:59Z', '1 minute ago'],
    ['2026-03-04T11:00:01Z', '59 minutes ago'],
    ['2026-03-04T10:00:00Z', '2 hours ago'],
    ['2026-03-03T11:00:00Z', 'yesterday'],
    ['2026-02-27T12:00:00Z', '5 days ago'],
    ['not a date', 'unknown'],
  ])('%s is %s', (iso, words) => {
    expect(formatAgo(iso, now)).toBe(words);
  });
});

describe('statusUrlRule', () => {
  it.each([
    '',
    null,
    ' http://nas:9607/api/frame-status ',
    'HTTPS://nas/x?k=1',
  ])('takes %s', (v) => expect(statusUrlRule(v)).toBe(true));
  it.each([
    'nas/x',
    'ftp://nas/x',
    'http://',
    'http:///x',
    'http://nas/a b',
    'http://é/x',
  ])('refuses %s', (v) => expect(statusUrlRule(v)).toMatch(/^Must start/));
});

describe('deviceURL', () => {
  it.each([
    ['frame.local', 'http://frame.local'],
    ['192.168.1.5:8080', 'http://192.168.1.5:8080'],
    ['https://frame.example', 'https://frame.example'],
    ['http://frame.local', 'http://frame.local'],
  ])('%s opens at %s', (host, url) => {
    expect(deviceURL(host)).toBe(url);
  });
});

describe('orientationOptions', () => {
  it('names each orientation with the panel dimensions, wide side first in landscape', () => {
    expect(orientationOptions(480, 800)).toEqual([
      { title: 'Landscape (800×480)', value: 'landscape' },
      { title: 'Portrait (480×800)', value: 'portrait' },
    ]);
  });

  it('falls back to 800x480 when the dimensions are unknown', () => {
    expect(orientationOptions(0, undefined)[0].title).toBe(
      'Landscape (800×480)'
    );
  });
});

describe('sleep schedule times', () => {
  it.each([
    [0, '00:00'],
    [420, '07:00'],
    [1380, '23:00'],
    [605, '10:05'],
  ])('%i minutes is %s and back', (min, hhmm) => {
    expect(minutesToHHMM(min)).toBe(hhmm);
    expect(hhmmToMinutes(hhmm)).toBe(min);
  });

  it.each([
    ['', 0],
    ['7', 420],
    ['xx:yy', 0],
  ])('%j counts missing parts as zero (%i)', (hhmm, min) => {
    expect(hhmmToMinutes(hhmm)).toBe(min);
  });
});

describe('layouts', () => {
  it.each([
    ['photo_info', 'portrait', 'width="50" height="70"', 'height="42"'],
    ['photo_overlay', 'landscape', 'width="80" height="50"', 'url(#og)'],
    ['side_panel', 'landscape', 'width="80" height="50"', 'width="52"'],
    ['unknown', 'portrait', 'width="50" height="70"', 'fill="#888"'],
  ])('%s in %s draws its own preview', (layout, orientation, size, mark) => {
    const svg = getLayoutPreviewSvg(layout, orientation);
    expect(svg.startsWith('<svg')).toBe(true);
    expect(svg).toContain(size);
    expect(svg).toContain(mark);
  });
});

describe('AI models', () => {
  it.each([
    ['openai', 'gpt-image-2.6-flare', 3],
    ['google', 'gemini-nano-banana-3', 4],
    ['', '', 0],
    [undefined, '', 0],
  ])('%s defaults to %j among %i models', (provider, model, n) => {
    const options = aiModelOptionsForProvider(provider);
    expect(options).toHaveLength(n);
    expect(defaultAiModel(provider)).toBe(model);
    if (n) expect(options.map((o) => o.value)).toContain(model);
  });
});

describe('parseStoredJSON', () => {
  it.each([
    ['{"a":1}', { a: 1 }],
    [null, {}],
    [undefined, {}],
    [{ b: 2 }, { b: 2 }],
  ])('%j parses to %j', (v, want) => {
    expect(parseStoredJSON(v)).toEqual(want);
  });

  // As the dialog always had it: the server's "{}" placeholder is passed
  // through unparsed (callers read no fields from it), and an empty or
  // malformed string throws, which loadDeviceConfig treats as no config.
  it('passes the "{}" placeholder through unparsed', () => {
    expect(parseStoredJSON('{}')).toBe('{}');
  });

  it.each(['', '{nope'])('throws on %j', (v) => {
    expect(() => parseStoredJSON(v)).toThrow();
  });
});

describe('imageUrlFor', () => {
  it.each([
    ['', 'http://host:9607', undefined, 'http://host:9607/image'],
    ['  ', 'http://host:9607', 'gallery', 'http://host:9607/image/gallery'],
    [
      'https://frames.example//',
      'http://x',
      undefined,
      'https://frames.example/image',
    ],
    [
      ' http://ts.net:9607 ',
      'http://x',
      'immich',
      'http://ts.net:9607/image/immich',
    ],
  ])(
    'base %j (derived %j, source %j) gives %s',
    (base, derived, source, want) => {
      expect(imageUrlFor(base, derived, source)).toBe(want);
    }
  );
});

describe('matchingPreset', () => {
  const presets = {
    vivid: { exposure: 1.2, saturation: 1.4, toneMode: 'scurve' },
    grayscale: { saturation: 0, ditherAlgorithm: 'atkinson' },
  };
  const keys = ['exposure', 'saturation', 'toneMode', 'ditherAlgorithm'];

  it('finds a preset whose keys all match, ignoring keys it does not set', () => {
    expect(
      matchingPreset(
        {
          exposure: 1.2,
          saturation: 1.4,
          toneMode: 'scurve',
          ditherAlgorithm: 'x',
        },
        presets,
        keys
      )
    ).toBe('vivid');
  });

  it('matches float32 round trips within a thousandth', () => {
    expect(
      matchingPreset(
        {
          exposure: 1.2000000476837158,
          saturation: 1.39999998,
          toneMode: 'scurve',
        },
        presets,
        keys
      )
    ).toBe('vivid');
  });

  it('is custom when any compared key differs', () => {
    expect(
      matchingPreset(
        { exposure: 1.21, saturation: 1.4, toneMode: 'scurve' },
        presets,
        keys
      )
    ).toBe('custom');
    expect(
      matchingPreset(
        { saturation: '0', ditherAlgorithm: 'atkinson' },
        presets,
        keys
      )
    ).toBe('custom');
  });

  it('only compares the given keys', () => {
    expect(
      matchingPreset({ saturation: 0, ditherAlgorithm: 'other' }, presets, [
        'saturation',
      ])
    ).toBe('grayscale');
  });
});

describe('device source keys', () => {
  const conns = [
    conn(1, 'immich'),
    conn(2, 'immich'),
    conn(3, 'synology_photos'),
    conn(4, 'google_calendar'),
  ];

  it.each([
    ['gallery', null, 'gallery'],
    ['fractal', 7, 'fractal'],
    ['immich', 2, 'conn:2'],
    ['immich', null, 'any:immich'],
    ['immich', 99, 'any:immich'],
    ['synology_photos', null, 'conn:3'],
    ['synology_photos', 99, 'conn:3'],
    ['pexels', null, 'any:pexels'],
  ])('source %s bound to %s is %s', (source, id, key) => {
    expect(deviceSourceKeyFor(source, id, conns)).toBe(key);
  });

  it.each([
    ['conn:2', 'immich', 2],
    ['conn:3', 'synology_photos', 3],
    ['conn:99', '', 99],
    ['any:pexels', 'pexels', null],
    ['gallery', 'gallery', null],
    ['conn:x', '', null],
  ])('key %s is source %j on connection %s', (key, source, id) => {
    expect(sourceOfKey(key, conns)).toBe(source);
    expect(connectionIdOfKey(key)).toBe(id);
  });
});

describe('deviceSourceItems', () => {
  const values = (items: { value: string; type?: string }[]) =>
    items.filter((i) => !i.type).map((i) => i.value);

  it('lists only the built-ins without connections', () => {
    expect(values(deviceSourceItems([], 'gallery', false))[0]).toBe('gallery');
    expect(values(deviceSourceItems([], 'gallery'))).toEqual([
      'page',
      'gallery',
      'url_proxy',
      'ai_generation',
      'fractal',
      'dla',
    ]);
  });

  it('groups connections by provider, offering Any only for several', () => {
    const items = deviceSourceItems(
      [
        conn(1, 'immich', { config: { url: 'http://a' } }),
        conn(2, 'immich', { connected: false }),
        conn(3, 'pexels'),
        conn(4, 'google_calendar'),
      ],
      'gallery'
    );
    expect(values(items).slice(6)).toEqual([
      'conn:1',
      'conn:2',
      'any:immich',
      'conn:3',
    ]);
    const any = items.find((i) => i.value === 'any:immich')!;
    expect(any.title).toBe('Any Immich connection');
    expect(any.subtitle).toBe('Photos of all 2 connections');
    const first = items.find((i) => i.value === 'conn:1')!;
    expect(first).toMatchObject({
      subtitle: 'http://a',
      group: 'Immich',
      icon: immichIcon,
      notConnected: false,
    });
    expect(items.find((i) => i.value === 'conn:2')!.notConnected).toBe(true);
    expect(
      items.filter((i) => i.type === 'subheader').map((i) => i.title)
    ).toEqual(['Built-in', 'Immich', 'Pexels']);
  });

  it('keeps a frame bound to a provider with no connection left selectable', () => {
    const items = deviceSourceItems([], 'any:unsplash');
    const any = items.find((i) => i.value === 'any:unsplash')!;
    expect(any.title).toBe('Unsplash (no connection yet)');
    expect(any.subtitle).toBe('Add one with + above the photos');
  });
});

describe('albumOptionsForDevice', () => {
  const albums = [
    {
      id: 1,
      name: 'Family',
      sync_enabled: true,
      connection_id: 10,
      connection_name: 'NAS',
    },
    {
      id: 2,
      name: 'Family',
      sync_enabled: true,
      connection_id: 11,
      connection_name: 'Cloud',
    },
    {
      id: 3,
      name: 'Old',
      sync_enabled: false,
      connection_id: 10,
      connection_name: 'NAS',
    },
    { id: 4, name: 'Hidden', sync_enabled: false, connection_id: 10 },
  ];

  it('shows synced albums and unsynced ones the frame still has ticked', () => {
    expect(albumOptionsForDevice(albums, [3], null, false)).toEqual([
      { id: 1, name: 'Family' },
      { id: 2, name: 'Family' },
      { id: 3, name: 'Old (not synced)' },
    ]);
  });

  it('prefixes the connection name when several connections are shown', () => {
    expect(albumOptionsForDevice(albums, [], null, true)).toEqual([
      { id: 1, name: 'NAS · Family' },
      { id: 2, name: 'Cloud · Family' },
    ]);
  });

  it('shows only the bound connection albums', () => {
    expect(albumOptionsForDevice(albums, [3, 4], 10, false)).toEqual([
      { id: 1, name: 'Family' },
      { id: 3, name: 'Old (not synced)' },
      { id: 4, name: 'Hidden (not synced)' },
    ]);
  });

  it('is empty without albums', () => {
    expect(albumOptionsForDevice(null as any, [], null, false)).toEqual([]);
  });
});

describe('isGrayscaleDisplay', () => {
  it('counts the gray panels, black and white included', () => {
    for (const t of ['gc16', 'gc4', 'bw']) {
      expect(isGrayscaleDisplay(t)).toBe(true);
    }
  });

  it('leaves out color, on-device dithering and legacy frames', () => {
    for (const t of ['spectra6', 'skip-dithering', '', undefined, null]) {
      expect(isGrayscaleDisplay(t)).toBe(false);
    }
    expect(isGrayscaleDisplay('bwr')).toBe(false);
    expect(isGrayscaleDisplay('xgc4')).toBe(false);
  });
});

describe('sourceTitle', () => {
  it('names built-in and connected sources', () => {
    expect(sourceTitle('url_proxy')).toBe('Web addresses');
    expect(sourceTitle('immich')).toBe('Immich');
    expect(sourceTitle('new')).toBe('new');
  });
});

describe('isUpsideDown', () => {
  it.each([
    ['seeedstudio_reterminal_e1002', 0, false],
    ['seeedstudio_reterminal_e1002', 180, true],
    // Its picture is turned when it hangs as it is meant to
    ['waveshare_photopainter_73', 180, false],
    ['waveshare_photopainter_73', 0, true],
    ['paperlesspaper_openpaper7', 180, false],
    ['paperlesspaper_openpaper7', 0, true],
    ['waveshare_photopainter_73', undefined, false],
    [undefined, 180, false],
    // Frames never took these, which the server used to offer
    ['seeedstudio_reterminal_e1002', 90, false],
  ])('%s at %s°: %s', (board, degrees, flipped) => {
    expect(isUpsideDown(degrees, board)).toBe(flipped);
  });
});

describe('panel inks', () => {
  const palette = defaultPaletteOf('spectra6');

  it('has all six on Spectra 6, and on a frame that does not say', () => {
    expect(inksOf('spectra6')).toHaveLength(6);
    expect(inksOf(undefined)).toEqual(Object.keys(palette));
    expect(withoutMissingInks(palette, 'spectra6')).toEqual(palette);
  });

  it('keeps blue and green black on a four-color panel', () => {
    expect(inksOf('bwry')).toEqual(['black', 'white', 'yellow', 'red']);
    expect(withoutMissingInks(palette, 'bwry')).toEqual({
      ...palette,
      blue: palette.black,
      green: palette.black,
    });
    const own = defaultPaletteOf('bwry');
    expect(own.red).toEqual({ r: 164, g: 63, b: 55 });
    expect(own.blue).toEqual(own.black);
  });
});
