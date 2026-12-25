import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fakeBackend, flushPromises, mountWithVuetify } from '../test/helpers';
import LayoutPreview from './LayoutPreview.vue';

const settings = {
  width: 800,
  height: 480,
  orientation: 'portrait',
  layout: 'photo_overlay',
  show_date: true,
};
const html = '<img src="data:image/jpeg;base64,"><p>Mon, Jan 02</p>';

let wrapper: ReturnType<typeof mountWithVuetify>;
let loaded: string[];
let drawn: any[][];
let broken: string;
let wide: number;
let resize: () => void;
beforeEach(() => {
  vi.useFakeTimers();
  vi.spyOn(console, 'error').mockImplementation(() => {});
  loaded = [];
  drawn = [];
  wide = 300;
  vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockImplementation(
    () => wide
  );
  vi.stubGlobal(
    'ResizeObserver',
    class {
      constructor(changed: () => void) {
        resize = changed;
      }
      observe() {}
      disconnect() {}
    }
  );
  broken = 'nothing';
  vi.stubGlobal(
    'Image',
    class {
      width = 400;
      height = 200;
      onload?: () => void;
      onerror?: () => void;
      set src(url: string) {
        loaded.push(url);
        queueMicrotask(() =>
          url.includes(broken) ? this.onerror?.() : this.onload?.()
        );
      }
    }
  );
  vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue({
    drawImage: (...to: any[]) => drawn.push(to.slice(1)),
  } as any);
  vi.spyOn(HTMLCanvasElement.prototype, 'toDataURL').mockReturnValue(
    'data:image/jpeg;base64,PHOTO'
  );
});
afterEach(() => {
  wrapper?.unmount();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

const settle = async () => {
  await flushPromises();
  await vi.advanceTimersByTimeAsync(150);
  await flushPromises();
};
async function mountPreview(props: Record<string, any> = {}) {
  const backend = fakeBackend({
    'POST layout-preview': { data: { html, width: 480, height: 800 } },
  });
  wrapper = mountWithVuetify(LayoutPreview, {
    props: { settings, collage: false, photo: 11, ...props },
  });
  await settle();
  return backend;
}
const page = () => document.querySelector('iframe');

describe('LayoutPreview', () => {
  it('puts the frame’s photo in the page the server lays out', async () => {
    const backend = await mountPreview();
    expect(backend.calls('POST layout-preview')[0].body).toEqual({
      ...settings,
      photo: 'PHOTO',
    });
    expect(loaded).toEqual([
      expect.stringContaining('/gallery/thumbnail/11?size=large&token='),
    ]);
    expect(page()!.getAttribute('srcdoc')).toBe(
      '<img src="data:image/jpeg;base64,PHOTO"><p>Mon, Jan 02</p>'
    );
    // Its text comes from settings: nothing in it reaches this page
    expect(page()!.getAttribute('sandbox')).toBe('allow-scripts');
    expect(page()!.style.width).toBe('480px');
    // Whole: the layout crops it
    expect(drawn).toEqual([[0, 0, 400, 200, 0, 0, 800, 400]]);
  });

  it('follows the settings, and keeps the photo', async () => {
    const backend = await mountPreview();
    for (const layout of ['photo_info', 'side_panel']) {
      await wrapper.setProps({ settings: { ...settings, layout } });
    }
    await settle();
    const asked = backend.calls('POST layout-preview');
    expect(asked.map((c) => c.body.layout)).toEqual([
      'photo_overlay',
      'side_panel',
    ]);
    expect(loaded).toHaveLength(1);
    await wrapper.setProps({ photo: 12 });
    await settle();
    expect(loaded[1]).toContain('/gallery/thumbnail/12');
  });

  it('waits on a hidden tab, where events can not be fitted', async () => {
    wide = 0;
    const backend = await mountPreview();
    expect(backend.calls('POST layout-preview')).toHaveLength(0);
    wide = 300;
    resize();
    await settle();
    expect(backend.calls('POST layout-preview')).toHaveLength(1);
    expect(page()).not.toBeNull();
  });

  it('sends no photo to look for faces in when none of it is cropped', async () => {
    const backend = await mountPreview({
      settings: { ...settings, display_mode: 'fit' },
    });
    expect(backend.calls('POST layout-preview')[0].body.photo).toBeUndefined();
  });

  it('stacks two photos in a collage on an upright frame', async () => {
    await mountPreview({ collage: true });
    expect(drawn.map((to) => to.slice(4))).toEqual([
      [0, 0, 480, 400],
      [0, 400, 480, 400],
    ]);
  });

  it('shows the sample until the frame has a photo', async () => {
    await mountPreview({ photo: undefined });
    expect(loaded).toEqual([expect.stringContaining('sample')]);
    expect(page()!.getAttribute('srcdoc')).toContain('PHOTO');
  });

  it('shows the sample when the photo is gone', async () => {
    broken = '/thumbnail/11';
    await mountPreview();
    expect(loaded[1]).toContain('sample');
    expect(page()!.getAttribute('srcdoc')).toContain('PHOTO');
  });
});
