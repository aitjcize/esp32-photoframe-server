import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Device } from '../api';
import {
  fakeBackend,
  flushPromises,
  freshPinia,
  mountWithVuetify,
} from '../test/helpers';
import PhotoOnFrame from './PhotoOnFrame.vue';

let wrapper: ReturnType<typeof mountWithVuetify>;
let backend: ReturnType<typeof fakeBackend>;
beforeEach(() => {
  vi.spyOn(console, 'error').mockImplementation(() => {});
  vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(null);
  vi.spyOn(HTMLCanvasElement.prototype, 'toDataURL').mockReturnValue(
    'data:image/jpeg;base64,UEhPVE8='
  );
});
afterEach(() => {
  wrapper?.unmount();
  backend?.restore();
  vi.restoreAllMocks();
});

const device = {
  id: 7,
  name: 'Kitchen',
  width: 1600,
  height: 1200,
  orientation: 'portrait',
} as Device;
const image = () => document.querySelector<HTMLImageElement>('img')!;
async function open(over: Partial<Device> = {}, answer: any = { data: {} }) {
  backend = fakeBackend({ 'POST crop-position': answer });
  wrapper = mountWithVuetify(PhotoOnFrame, {
    pinia: freshPinia(),
    props: { src: 'a.jpg', device: { ...device, ...over } },
  });
  image().dispatchEvent(new Event('load'));
  await flushPromises();
}

describe('PhotoOnFrame', () => {
  it('is cropped as the frame would, around the faces', async () => {
    await open({}, { data: { x: 0.25, y: 0 } });
    expect(backend.calls('POST crop-position')[0]!.body).toEqual({
      photo: 'UEhPVE8=',
      width: 600,
      height: 800,
    });
    expect(image().style.objectFit).toBe('cover');
    expect(image().style.objectPosition).toBe('25% 0%');
    expect(image().alt).toContain('Kitchen');
  });

  it('is around the center when no faces can be looked for', async () => {
    await open({}, { status: 500 });
    expect(image().style.objectPosition).toBe('50% 50%');
  });

  it('is whole on a frame that shows all of a photo', async () => {
    await open({
      display_mode: 'cover',
      device_processing_settings: JSON.stringify({
        scaleMode: 'fit',
        backgroundColor: 'black',
      }),
    });
    expect(image().style.objectFit).toBe('contain');
    expect(image().style.background).toContain('black');
    expect(backend.calls('POST crop-position')).toHaveLength(0);
  });

  it('follows the frame chosen', async () => {
    let n = 0;
    await open({}, () => ({ data: { x: [0.1, 0.9][n++], y: 0.5 } }));
    await wrapper.setProps({
      device: { ...device, id: 8, orientation: 'landscape' },
    });
    await flushPromises();
    expect(backend.calls('POST crop-position')[1]!.body).toMatchObject({
      width: 800,
      height: 600,
    });
    expect(image().style.objectPosition).toBe('90% 50%');
  });

  describe('on a frame that shows a page', () => {
    const PREVIEW = 'POST devices/7/push/preview';
    const shows = { schedule_bindings: [{ source: 'page' }] as any };
    async function openPage(props: object, answer: any) {
      backend = fakeBackend({
        'POST crop-position': { data: { x: 0.5, y: 0.5 } },
        [PREVIEW]: answer,
      });
      wrapper = mountWithVuetify(PhotoOnFrame, {
        pinia: freshPinia(),
        props: { src: 'a.jpg', device: { ...device, ...shows }, ...props },
      });
      await flushPromises();
    }

    it('is on that page, drawn anew if that was a while ago', async () => {
      let old = true;
      await openPage({ image: 9 }, () => {
        const data = { page: 'Day', image: old ? 'T0xE' : 'TkVX', old };
        old = false;
        return { data };
      });
      expect(backend.calls(PREVIEW).map((c) => c.body)).toEqual([
        { image_id: 9, fresh: false },
        { image_id: 9, fresh: true },
      ]);
      expect(image().src).toBe('data:image/jpeg;base64,TkVX');
      expect(image().style.objectFit).toBe('');
      expect(wrapper.text()).toContain('On its page “Day”');
      // The page isn't looked at for faces, nor drawn again
      image().dispatchEvent(new Event('load'));
      await flushPromises();
      expect(backend.calls(PREVIEW)).toHaveLength(2);
      expect(backend.calls('POST crop-position')).toHaveLength(0);
    });

    it('sends one that is not on the server', async () => {
      await openPage({}, { data: { page: 'Day', image: 'TkVX' } });
      expect(backend.calls(PREVIEW)).toHaveLength(0);
      image().dispatchEvent(new Event('load'));
      await flushPromises();
      expect(backend.calls(PREVIEW)[0]!.body).toEqual({
        photo: 'UEhPVE8=',
        fresh: false,
      });
      expect(image().src).toContain('TkVX');
    });

    it('sends the photo to the next frame, not the page before', async () => {
      const drew = vi.fn();
      vi.mocked(HTMLCanvasElement.prototype.getContext).mockReturnValue({
        drawImage: drew,
      } as any);
      await openPage({}, { data: { page: 'Day', image: 'TkVX' } });
      const photo = image();
      photo.dispatchEvent(new Event('load'));
      await flushPromises();
      expect(image()).not.toBe(photo);
      backend.routes['POST devices/8/push/preview'] = { data: { page: '' } };
      await wrapper.setProps({ device: { ...device, ...shows, id: 8 } as any });
      await flushPromises();
      image().dispatchEvent(new Event('load'));
      await flushPromises();
      expect(backend.calls('POST devices/8/push/preview')).toHaveLength(1);
      expect(drew.mock.calls.every(([drawn]) => drawn === photo)).toBe(true);
      expect(image().getAttribute('src')).toBe('a.jpg');
    });

    it('asks no more once closed', async () => {
      let answer: (reply: any) => void = () => {};
      await openPage({ image: 9 }, () => new Promise((to) => (answer = to)));
      wrapper.unmount();
      answer({ data: { page: 'Day', image: 'T0xE', old: true } });
      await flushPromises();
      expect(backend.calls(PREVIEW)).toHaveLength(1);
    });

    it('is by itself without a place there, or a preview', async () => {
      for (const answer of [{ data: { page: '' } }, { status: 500 }]) {
        await openPage({ image: 9 }, answer);
        expect(image().getAttribute('src')).toBe('a.jpg');
        expect(wrapper.text()).not.toContain('page');
        wrapper.unmount();
        backend.restore();
      }
    });
  });

  it('asks for no page where none is shown', async () => {
    await open();
    expect(backend.calls('POST devices/7/push/preview')).toHaveLength(0);
  });
});
