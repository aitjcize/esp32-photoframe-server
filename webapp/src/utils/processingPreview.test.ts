import { describe, expect, it } from 'vitest';
import { SPECTRA6, isGrayscalePalette } from '@aitjcize/epaper-image-convert';
import { previewOptions, previewSize, type Panel } from './processingPreview';

const colors = Object.fromEntries(
  ['black', 'white', 'yellow', 'red', 'blue', 'green'].map((name, i) => [
    name,
    { r: i, g: i, b: i },
  ])
);
const panel = (over: Partial<Panel> = {}): Panel => ({
  displayType: 'spectra6',
  width: 800,
  height: 480,
  orientation: 'landscape',
  colors,
  grays: { black_y: 0.02, white_y: 0.7, gamma: 1 },
  ...over,
});
const settings = {
  exposure: 1.2,
  compressDynamicRange: true,
  scaleMode: 'fit',
  backgroundColor: 'black',
};

describe('previewSize', () => {
  it.each([
    [800, 480, 'landscape', 800, 480],
    [800, 480, 'portrait', 480, 800],
    [1200, 1600, 'landscape', 800, 600],
    [1200, 1600, 'portrait', 600, 800],
    // As the panel is, if that is all that is known
    [1200, 1600, undefined, 600, 800],
    [undefined, undefined, '', 800, 480],
  ])('%s×%s %s is %s×%s', (w, h, orientation, width, height) => {
    expect(previewSize(panel({ width: w, height: h, orientation }))).toEqual({
      width,
      height,
    });
  });
});

describe('previewOptions', () => {
  it('uses the colors measured on the panel', () => {
    const o = previewOptions(panel(), settings);
    expect(o).toMatchObject({
      displayWidth: 800,
      displayHeight: 480,
      scaleMode: 'fit',
      backgroundColor: 'black',
      params: { exposure: 1.2, compressDynamicRange: true },
      skipDithering: false,
      usePerceivedOutput: true,
    });
    expect(o.palette.perceived).toEqual(colors);
    expect(o.palette.theoretical).toEqual(SPECTRA6.theoretical);
  });

  it('takes a color whose field is being typed in', () => {
    const o = previewOptions(
      panel({ colors: { ...colors, red: { r: '' as any, g: 300, b: 7 } } }),
      settings
    );
    expect(o.palette.perceived.red).toEqual({ r: 0, g: 255, b: 7 });
  });

  it.each([
    ['gc16', 16],
    ['gc4', 4],
    ['bw', 2],
  ])('has the grays of a %s panel', (displayType, levels) => {
    const { palette } = previewOptions(panel({ displayType }), settings);
    expect(isGrayscalePalette(palette)).toBe(true);
    expect(palette.perceived.grays).toHaveLength(levels);
  });

  it('follows the gray calibration, but for a field left empty', () => {
    const white = (grays: any) =>
      previewOptions(panel({ displayType: 'gc16', grays }), settings).palette
        .perceived.white.r;
    const usual = white({ black_y: 0.009, white_y: 0.65, gamma: 1.42 });
    expect(
      white({ black_y: 0.009, white_y: 0.9, gamma: 1.42 })
    ).toBeGreaterThan(usual);
    expect(white({ black_y: '', white_y: '', gamma: '' })).toBe(usual);
  });

  it('leaves the dithering to a panel that does its own', () => {
    expect(
      previewOptions(panel({ displayType: 'skip-dithering' }), settings)
    ).toMatchObject({
      palette: SPECTRA6,
      params: { exposure: 1.2, compressDynamicRange: false },
      skipDithering: true,
      usePerceivedOutput: false,
    });
  });
});
