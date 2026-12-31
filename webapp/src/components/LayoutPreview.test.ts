import { h } from 'vue';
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
async function mountPreview(
  props: Record<string, any> = {},
  slots: Record<string, any> = {}
) {
  const backend = fakeBackend({
    'POST layout-preview': { data: { html, width: 480, height: 800 } },
  });
  wrapper = mountWithVuetify(LayoutPreview, {
    props: { settings, collage: false, frame: 4, ...props },
    slots,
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
      expect.stringMatching(/\/devices\/4\/photo\?at=\d+&token=/),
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
    await wrapper.setProps({ frame: 5 });
    await settle();
    expect(loaded[1]).toContain('/devices/5/photo');
  });

  it('asks for the photo anew each time it is opened', async () => {
    await mountPreview();
    wrapper.unmount();
    await mountPreview();
    expect(loaded).toHaveLength(2);
    expect(loaded[1]).toContain('/devices/4/photo');
    expect(loaded[1]).not.toBe(loaded[0]);
  });

  it('asks for no layout once closed before the photo is there', async () => {
    const backend = fakeBackend({
      'POST layout-preview': { data: { html, width: 480, height: 800 } },
    });
    let there = () => {};
    vi.stubGlobal(
      'Image',
      class {
        onload = () => {};
        set src(_: string) {
          there = () => this.onload();
        }
      }
    );
    wrapper = mountWithVuetify(LayoutPreview, {
      props: { settings, collage: false, frame: 4 },
    });
    await settle();
    wrapper.unmount();
    there();
    await settle();
    expect(backend.calls('POST layout-preview')).toHaveLength(0);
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

  it('shows the sample until the frame was sent a photo', async () => {
    broken = '/devices/4/photo';
    await mountPreview();
    expect(loaded[1]).toContain('sample');
    expect(page()!.getAttribute('srcdoc')).toContain('PHOTO');
  });

  it('previews a page of widgets, without a photo if it has none', async () => {
    const dashboard = { layout: 'dashboard', items: [] };
    const backend = await mountPreview({ page: dashboard });
    expect(backend.calls('POST layout-preview')).toHaveLength(0);
    await vi.advanceTimersByTimeAsync(300);
    await settle();
    expect(backend.calls('POST layout-preview')[0].body).toEqual({
      ...settings,
      page: dashboard,
    });
    // Its photos are up to the server
    expect(loaded).toEqual([]);
  });

  it('says where each widget is, in the size it is shown', async () => {
    const date = { zone: 'start', widget: 'core/date', settings: {} };
    const page = { layout: 'dashboard', items: [date] };
    const backend = await mountPreview(
      { page },
      {
        default: ({ boxes }: any) =>
          boxes.map((b: any) => h('i', { style: b.style }, b.item.widget)),
      }
    );
    backend.routes['POST layout-preview'] = {
      data: {
        html,
        width: 600,
        height: 360,
        boxes: [{ item: 0, x: 20, y: 40, width: 100, height: 60 }],
      },
    };
    await vi.advanceTimersByTimeAsync(400);
    await settle();
    const box = document.querySelector('i')!;
    expect(box.textContent).toBe('core/date');
    expect(box.getAttribute('style')).toBe(
      'left: 10px; top: 20px; width: 50px; height: 30px;'
    );
  });

  it('tells what is wrong with a page, until it is right', async () => {
    const backend = await mountPreview();
    backend.routes['POST layout-preview'] = {
      status: 400,
      data: { error: 'invalid page: Chart: Hours: out of range' },
    };
    await wrapper.setProps({ page: { layout: 'dashboard', items: [] } });
    await vi.advanceTimersByTimeAsync(400);
    await settle();
    expect(wrapper.emitted('problem')?.at(-1)).toEqual([
      'invalid page: Chart: Hours: out of range',
    ]);
    backend.routes['POST layout-preview'] = {
      data: { html, width: 480, height: 800 },
    };
    await wrapper.setProps({ page: { layout: 'dashboard', items: [] } });
    await vi.advanceTimersByTimeAsync(400);
    await settle();
    expect(wrapper.emitted('problem')?.at(-1)).toEqual(['']);
  });
});
