import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  bodyText,
  click,
  findButton,
  flushPromises,
  mountWithVuetify,
} from '../test/helpers';
import type { Panel } from '../utils/processingPreview';

const { decodePhoto, renderPreview } = vi.hoisted(() => ({
  decodePhoto: vi.fn(),
  renderPreview: vi.fn(),
}));
vi.mock('../utils/processingPreview', async (original) => ({
  ...(await original<object>()),
  decodePhoto,
  renderPreview,
}));

const panel: Panel = {
  displayType: 'spectra6',
  width: 800,
  height: 480,
  orientation: 'landscape',
  colors: {},
  grays: { black_y: 0, white_y: 1, gamma: 1 },
};
const canvas = (width: number) =>
  Object.assign(document.createElement('canvas'), { width, height: 10 });

let wrapper: ReturnType<typeof mountWithVuetify>;
let fetched: string[];
beforeEach(() => {
  vi.useFakeTimers();
  vi.spyOn(console, 'error').mockImplementation(() => {});
  vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(null);
  fetched = [];
  vi.stubGlobal('fetch', async (url: string) => {
    fetched.push(url);
    return new Response('sample');
  });
  decodePhoto.mockReset().mockImplementation(async () => canvas(1));
  renderPreview
    .mockReset()
    .mockReturnValue({ canvas: canvas(20), originalCanvas: canvas(30) });
});
afterEach(() => {
  wrapper?.unmount();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

const settle = async () => {
  await flushPromises();
  await vi.advanceTimersByTimeAsync(200);
  await flushPromises();
};
async function mountPreview(props: Record<string, any> = {}) {
  // Each test starts without a photo of one's own
  vi.resetModules();
  const { default: Preview } = await import('./ProcessingPreview.vue');
  wrapper = mountWithVuetify(Preview, {
    props: { panel, settings: { exposure: 1 }, ...props },
  });
  await settle();
}
const canvases = () => [...document.querySelectorAll('canvas')];
const shown = () => canvases()[1]!;
const slider = () => document.querySelector<HTMLElement>('[role=slider]')!;
async function pick(name = 'mine.jpg') {
  const input = document.querySelector<HTMLInputElement>('input[type=file]')!;
  Object.defineProperty(input, 'files', {
    configurable: true,
    value: [new File(['x'], name)],
  });
  input.dispatchEvent(new Event('change'));
  await settle();
}

describe('ProcessingPreview', () => {
  it('shows what the panel makes of the sample over the original', async () => {
    await mountPreview();
    expect(fetched).toEqual([expect.stringContaining('sample')]);
    expect(renderPreview).toHaveBeenCalledTimes(1);
    expect(canvases().map((c) => c.width)).toEqual([30, 20]);
    expect(slider().getAttribute('aria-valuenow')).toBe('0');
  });

  it('uncovers the original up to the pointer', async () => {
    await mountPreview();
    vi.spyOn(slider(), 'getBoundingClientRect').mockReturnValue(
      new DOMRect(100, 0, 200, 100)
    );
    const to = async (clientX: number, buttons = 1) => {
      slider().dispatchEvent(
        new MouseEvent('pointermove', { clientX, buttons })
      );
      await flushPromises();
      return shown().style.clipPath;
    };
    expect(await to(150)).toBe('inset(0 0 0 25%)');
    // The mouse only passes over it
    expect(await to(200, 0)).toBe('inset(0 0 0 25%)');
    expect(await to(400)).toBe('inset(0 0 0 100%)');
    expect(await to(50)).toMatch(/^inset\(0(px)? 0(px)? 0(px)? 0%\)$/);
    expect(renderPreview).toHaveBeenCalledTimes(1);
  });

  it('stays where it is when a finger only starts to scroll', async () => {
    await mountPreview();
    vi.spyOn(slider(), 'getBoundingClientRect').mockReturnValue(
      new DOMRect(0, 0, 200, 100)
    );
    const now = async (type: string, pointerType: string) => {
      slider().dispatchEvent(
        Object.assign(new MouseEvent(type, { clientX: 50, buttons: 1 }), {
          pointerType,
        })
      );
      await flushPromises();
      return slider().getAttribute('aria-valuenow');
    };
    expect(await now('pointerdown', 'touch')).toBe('0');
    expect(await now('click', 'touch')).toBe('25');
    slider().dispatchEvent(new KeyboardEvent('keydown', { key: 'Home' }));
    expect(await now('pointerdown', 'mouse')).toBe('25');
  });

  it('uncovers it with the keys too', async () => {
    await mountPreview();
    const press = async (key: string) => {
      slider().dispatchEvent(new KeyboardEvent('keydown', { key }));
      await flushPromises();
      return slider().getAttribute('aria-valuenow');
    };
    expect(await press('ArrowLeft')).toBe('0');
    expect(await press('ArrowRight')).toBe('5');
    expect(await press('End')).toBe('100');
    expect(await press('Tab')).toBe('100');
    expect(await press('Home')).toBe('0');
  });

  it('shows the sample lying down, and one’s own as the frame hangs', async () => {
    await mountPreview({ panel: { ...panel, orientation: 'portrait' } });
    const hung = () => renderPreview.mock.lastCall![1].orientation;
    expect(hung()).toBe('landscape');
    await pick();
    expect(hung()).toBe('portrait');
    await click(findButton('Sample')!);
    await settle();
    expect(hung()).toBe('landscape');
  });

  it('follows the settings once they rest', async () => {
    await mountPreview();
    for (const exposure of [1.1, 1.2, 1.3]) {
      await wrapper.setProps({ settings: { exposure } });
      await vi.advanceTimersByTimeAsync(50);
    }
    expect(renderPreview).toHaveBeenCalledTimes(1);
    await settle();
    expect(renderPreview).toHaveBeenCalledTimes(2);
    expect(renderPreview.mock.lastCall![2]).toEqual({ exposure: 1.3 });
  });

  it('tries a photo of one’s own, and goes back to the sample', async () => {
    await mountPreview();
    const sample = renderPreview.mock.lastCall![0];
    const mine = canvas(2);
    decodePhoto.mockResolvedValueOnce(mine);
    await pick();
    expect(renderPreview.mock.lastCall![0]).toBe(mine);
    await click(findButton('Sample')!);
    await settle();
    expect(renderPreview.mock.lastCall![0]).toBe(sample);
    expect(bodyText()).not.toContain('Sample');
  });

  it('keeps the picture when a photo can not be opened', async () => {
    await mountPreview();
    decodePhoto.mockRejectedValueOnce(new Error('HEIC'));
    await pick('a.heic');
    expect(bodyText()).toContain('can not open that photo');
    expect(shown().classList).toContain('ready');
    await pick();
    expect(bodyText()).not.toContain('can not open that photo');
  });

  it('says when the sample is missing', async () => {
    vi.stubGlobal('fetch', async () => new Response('', { status: 404 }));
    await mountPreview();
    expect(bodyText()).toContain('The sample photo could not be loaded.');
    // One's own still works, and going back doesn't leave it there
    await pick();
    expect(bodyText()).not.toContain('could not be loaded');
    expect(shown().classList).toContain('ready');
    await click(findButton('Sample')!);
    await settle();
    expect(bodyText()).toContain('The sample photo could not be loaded.');
    expect(shown().classList).not.toContain('ready');
  });
});
