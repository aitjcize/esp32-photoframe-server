import { afterEach, describe, expect, it } from 'vitest';
import { useConnectionsStore } from '../stores/connections';
import {
  bodyText,
  click,
  fakeBackend,
  flushPromises,
  freshPinia,
  inputByLabel,
  mountWithVuetify,
} from '../test/helpers';
import PhotosPicker from './PhotosPicker.vue';

let wrapper: ReturnType<typeof mountWithVuetify>;
let backend: ReturnType<typeof fakeBackend>;
afterEach(() => {
  wrapper?.unmount();
  backend?.restore();
});
const mountPicker = async (modelValue?: object) => {
  backend = fakeBackend({
    'GET albums': { data: [{ id: 7, name: 'Trips', sync_enabled: true }] },
  });
  const pinia = freshPinia();
  useConnectionsStore().connections = [
    {
      id: 5,
      source: 'immich',
      name: 'Home',
      connected: true,
      config: {},
    } as any,
  ];
  wrapper = mountWithVuetify(PhotosPicker, {
    pinia,
    props: { modelValue } as any,
  });
  await flushPromises();
};
const editor = () => wrapper.findComponent({ name: 'ScheduleBindingEditor' });
const last = () => wrapper.emitted('update:modelValue')!.at(-1)![0];

describe('PhotosPicker', () => {
  it('picks a source with its albums, but no page', async () => {
    await mountPicker({ source: 'gallery', album_ids: [7] });
    const values = editor()
      .props('sourceItems')
      .map((i: any) => i.value);
    expect(values).toContain('conn:5');
    expect(values).not.toContain('page');
    expect(bodyText()).toContain('Trips');
    const { binding } = editor().props();
    binding.key = 'conn:5';
    binding.album_ids = [];
    await flushPromises();
    expect(last()).toEqual({
      source: 'immich',
      connection_id: 5,
      album_ids: [],
      rotation_order: 'random',
      collage: false,
    });
    await click(inputByLabel('Collage'));
    expect(last()).toMatchObject({ source: 'immich', collage: true });
    // Only photos of an album go together
    binding.key = 'fractal';
    await flushPromises();
    expect(last()).toEqual({ source: 'fractal' });
    expect(bodyText()).not.toContain('Collage');
  });

  it('has a prompt or addresses of its own', async () => {
    await mountPicker({ source: 'url_proxy', image_urls: ['http://a/1.jpg'] });
    const { binding } = editor().props();
    expect(binding.addresses).toBe('http://a/1.jpg');
    binding.addresses = 'http://a/1.jpg\nhttp://a/2.jpg';
    await flushPromises();
    expect(last()).toEqual({
      source: 'url_proxy',
      image_urls: ['http://a/1.jpg', 'http://a/2.jpg'],
    });
    binding.key = 'ai_generation';
    binding.ai = { provider: 'openai', model: 'm', prompt: 'A fox' };
    await flushPromises();
    expect(last()).toEqual({
      source: 'ai_generation',
      ai_provider: 'openai',
      ai_model: 'm',
      ai_prompt: 'A fox',
    });
  });
});
