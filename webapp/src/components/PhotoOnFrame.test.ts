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
});
