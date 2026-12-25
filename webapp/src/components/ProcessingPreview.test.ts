import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  bodyText,
  click,
  findButton,
  flushPromises,
  mountWithVuetify,
} from '../test/helpers';
import type { Panel } from '../utils/processingPreview';

const { cropPosition, decodePhoto, renderPreview } = vi.hoisted(() => ({
  cropPosition: vi.fn(),
  decodePhoto: vi.fn(),
  renderPreview: vi.fn(),
}));
vi.mock('../api', async (original) => ({
  ...(await original<object>()),
  cropPosition,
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
  cropPosition.mockReset().mockResolvedValue({ x: 0.5, y: 0.5 });
  decodePhoto.mockReset().mockImplementation(async () => canvas(1));
  renderPreview
    .mockReset()
    .mockReturnValue({ canvas: canvas(20), originalCanvas: canvas(30) });
});
afterEach(() => {
  wrapper?.unmount();
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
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
const point = async (
  type: string,
  clientX: number,
  {
    clientY = 0,
    button = 0,
    pointerId = 1,
    pointerType = 'mouse',
    isPrimary = true,
  } = {}
) => {
  slider().dispatchEvent(
    Object.assign(
      new MouseEvent(type, { clientX, clientY, button, buttons: 1 }),
      { pointerId, pointerType, isPrimary }
    )
  );
  await flushPromises();
  return slider().getAttribute('aria-valuenow');
};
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

  it('crops one’s own photo with its faces in view', async () => {
    cropPosition.mockResolvedValue({ x: 0.5, y: 0 });
    vi.spyOn(HTMLCanvasElement.prototype, 'toDataURL').mockReturnValue(
      'data:image/jpeg;base64,SMALL'
    );
    await mountPreview({ settings: { exposure: 1 } });
    // The sample has no faces to ask about
    expect(cropPosition).not.toHaveBeenCalled();
    decodePhoto.mockResolvedValue(Object.assign(canvas(400), { height: 500 }));
    await pick();
    expect(cropPosition.mock.calls).toEqual([['SMALL', 800, 480]]);
    const [source] = renderPreview.mock.lastCall!;
    expect([source.width, source.height]).toEqual([400, 240]);
    // Found once for a photo, not at each step of a slider
    await wrapper.setProps({ settings: { exposure: 2 } });
    await settle();
    expect(renderPreview.mock.lastCall![2].exposure).toBe(2);
    expect(cropPosition).toHaveBeenCalledTimes(1);
  });

  it('crops around the center while the server can not look for faces', async () => {
    cropPosition.mockRejectedValue(new Error('offline'));
    await mountPreview({ settings: {} });
    const own = Object.assign(canvas(400), { height: 500 });
    decodePhoto.mockResolvedValue(own);
    await pick();
    expect(renderPreview.mock.lastCall![0]).toBe(own);
  });

  it('uncovers the original up to the pointer', async () => {
    await mountPreview();
    vi.spyOn(slider(), 'getBoundingClientRect').mockReturnValue(
      new DOMRect(100, 0, 200, 100)
    );
    const at = async (type: string, clientX: number) => {
      await point(type, clientX);
      return shown().style.clipPath;
    };
    expect(await at('pointerdown', 150)).toBe('inset(0 0 0 25%)');
    expect(await at('pointermove', 400)).toBe('inset(0 0 0 100%)');
    expect(await at('pointermove', 50)).toMatch(
      /^inset\(0(px)? 0(px)? 0(px)? 0%\)$/
    );
    expect(await at('pointermove', 150)).toBe('inset(0 0 0 25%)');
    await at('pointerup', 150);
    // Held by another control, as it passes over the picture
    expect(await at('pointermove', 200)).toBe('inset(0 0 0 25%)');
    expect(renderPreview).toHaveBeenCalledTimes(1);
  });

  it('stays where it is when a finger only starts to scroll', async () => {
    await mountPreview();
    vi.spyOn(slider(), 'getBoundingClientRect').mockReturnValue(
      new DOMRect(0, 0, 200, 100)
    );
    const touch = { pointerType: 'touch' };
    expect(await point('pointerdown', 50, touch)).toBe('0');
    expect(await point('pointermove', 52, { ...touch, clientY: 9 })).toBe('0');
    expect(await point('pointercancel', 52, touch)).toBe('0');
    // Sideways, and with a tap
    await point('pointerdown', 50, touch);
    expect(await point('pointermove', 100, touch)).toBe('50');
    expect(await point('pointermove', 60, { ...touch, clientY: 90 })).toBe(
      '30'
    );
    // Another finger comes and goes
    const second = { ...touch, pointerId: 2, isPrimary: false };
    await point('pointerdown', 180, second);
    await point('pointerup', 180, second);
    expect(await point('pointermove', 80, touch)).toBe('40');
    await point('pointerup', 80, touch);
    expect(await point('click', 50, touch)).toBe('25');
  });

  it('leaves the other mouse buttons alone', async () => {
    await mountPreview();
    vi.spyOn(slider(), 'getBoundingClientRect').mockReturnValue(
      new DOMRect(0, 0, 200, 100)
    );
    expect(await point('pointerdown', 50, { button: 2 })).toBe('0');
    expect(await point('pointermove', 90, { button: -1 })).toBe('0');
  });

  it('drops a preview still waiting for its faces when closed', async () => {
    await mountPreview();
    let found = (_: { x: number; y: number }) => {};
    cropPosition.mockReturnValue(new Promise((done) => (found = done)));
    vi.spyOn(HTMLCanvasElement.prototype, 'toDataURL').mockReturnValue(
      'data:image/jpeg;base64,SMALL'
    );
    decodePhoto.mockResolvedValue(Object.assign(canvas(400), { height: 500 }));
    await pick();
    expect(cropPosition).toHaveBeenCalled();
    wrapper.unmount();
    found({ x: 0.5, y: 0 });
    await settle();
    expect(renderPreview).toHaveBeenCalledTimes(1);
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
