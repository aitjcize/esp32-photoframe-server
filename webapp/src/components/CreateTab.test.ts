import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Device } from '../api';
import { useSnackbar } from '../composables/useSnackbar';
import { EXAMPLE_PROMPTS } from '../data/examplePrompts';
import { useSettingsStore } from '../stores/settings';
import {
  bodyText,
  click,
  fakeBackend,
  findButton,
  flushPromises,
  freshPinia,
  inputByLabel,
  mountWithVuetify,
} from '../test/helpers';
import CreateTab from './CreateTab.vue';

let wrapper: ReturnType<typeof mountWithVuetify>;
let backend: ReturnType<typeof fakeBackend>;
let urls = 0;
beforeEach(() => {
  localStorage.clear();
  sessionStorage.clear();
  vi.spyOn(console, 'error').mockImplementation(() => {});
  // jsdom has neither
  Blob.prototype.text = function () {
    return new Promise((done) => {
      const reader = new FileReader();
      reader.onload = () => done(String(reader.result));
      reader.readAsText(this);
    });
  };
  URL.createObjectURL = () => `blob:${++urls}`;
  URL.revokeObjectURL = vi.fn();
});
afterEach(() => {
  wrapper?.unmount();
  backend?.restore();
  vi.restoreAllMocks();
});

const kitchen = {
  id: 7,
  name: 'Kitchen',
  host: 'k.local',
  width: 800,
  height: 480,
  orientation: 'portrait',
  display_type: 'spectra6',
} as Device;
const hall = { ...kitchen, id: 8, name: 'Hall', display_type: 'gc16' };

async function open(
  routes: Record<string, any> = {},
  {
    devices = [] as Device[],
    settings = { has_openai_api_key: true } as Record<string, any>,
  } = {}
) {
  backend = fakeBackend({
    'POST ai/generate': { data: new Blob(['jpeg']) },
    'GET albums': { data: [] },
    'POST gallery/albums': { data: { id: 5, name: 'AI' } },
    'POST gallery/upload': { status: 201, data: { id: 42 } },
    'GET devices': { data: devices },
    ...routes,
  });
  const pinia = freshPinia();
  useSettingsStore().settings = settings;
  wrapper = mountWithVuetify(CreateTab, { pinia, props: { devices } });
  await flushPromises();
}
const prompt = () => inputByLabel('Prompt') as unknown as HTMLTextAreaElement;
async function describePicture(text: string) {
  prompt().value = text;
  prompt().dispatchEvent(new Event('input'));
  await flushPromises();
}
const labelled = (label: string) =>
  document.querySelector<HTMLElement>(`[aria-label="${label}"]`)!;
const chip = (name: string) =>
  [...document.querySelectorAll<HTMLElement>('.v-chip')].find((c) =>
    c.textContent?.includes(name)
  )!;
const asked = (n = 0) => backend.calls('POST ai/generate')[n]!.body;

describe('CreateTab', () => {
  it('leads to the keys when there is none', async () => {
    await open({}, { settings: {} });
    expect(document.querySelector('textarea')).toBeNull();
    await click(findButton('Add an API key'));
    expect(wrapper.emitted('keys')).toHaveLength(1);
  });

  it('makes a picture with the service there is a key for', async () => {
    await open({}, { settings: { has_google_api_key: true } });
    expect(findButton('Create').disabled).toBe(true);
    await describePicture(' A red fox ');
    await click(findButton('Portrait'));
    await click(findButton('Create'));
    expect(asked()).toEqual({
      provider: 'google',
      model: 'gemini-nano-banana-3',
      prompt: 'A red fox',
      orientation: 'portrait',
    });
    expect(document.querySelector('img.picture')).not.toBeNull();
    // Nothing is kept unasked
    expect(backend.calls('POST gallery/upload')).toHaveLength(0);
  });

  it('suits the only frame: how it hangs, and its grays', async () => {
    await open({}, { devices: [hall] });
    expect(bodyText()).not.toContain('Landscape');
    await describePicture('A fox');
    await click(findButton('Create'));
    expect(asked().orientation).toBe('portrait');
    expect(asked().prompt).toBe(
      'A fox Black and white, grayscale, high tonal contrast.'
    );
  });

  it('starts from what was asked for last', async () => {
    await open({}, { devices: [kitchen, hall] });
    await describePicture('A fox');
    await click(findButton('Create'));
    // Of several frames none is meant
    expect(asked().orientation).toBe('landscape');
    wrapper.unmount();
    backend.restore();
    await open({}, { devices: [kitchen, hall] });
    expect(prompt().value).toBe('A fox');
  });

  it('takes an example, and gives one’s own words back', async () => {
    await open();
    await describePicture('My own');
    await click(chip('Oil painting'));
    await click(chip('Paper cut'));
    expect(prompt().value).toBe(EXAMPLE_PROMPTS['Paper cut']);
    await click(labelled('Back to my own words'));
    expect(prompt().value).toBe('My own');
    expect(labelled('Back to my own words')).toBeNull();
  });

  it('says what the service did, and keeps the last picture', async () => {
    let fails = false;
    await open({
      'POST ai/generate': () =>
        fails
          ? {
              status: 502,
              data: new Blob([JSON.stringify({ error: 'quota exceeded' })]),
            }
          : { data: new Blob(['jpeg']) },
    });
    await describePicture('A fox');
    await click(findButton('Create'));
    const first = document.querySelector<HTMLImageElement>('img.picture')!.src;
    fails = true;
    await click(findButton('Create'));
    await vi.waitFor(() => expect(bodyText()).toContain('quota exceeded'));
    expect(document.querySelector<HTMLImageElement>('img.picture')!.src).toBe(
      first
    );
    expect(URL.revokeObjectURL).not.toHaveBeenCalled();
  });

  it('adds it to the AI album once, and can try again', async () => {
    let fails = true;
    await open({
      'GET albums': { data: [{ id: 3, name: 'ai ' }] },
      'POST gallery/upload': () =>
        fails
          ? { status: 500, data: { error: 'disk full' } }
          : { status: 201, data: { id: 42 } },
    });
    await describePicture('A fox');
    await click(findButton('Create'));
    await click(findButton('Add to the gallery'));
    expect(useSnackbar().snackbar.message).toContain('disk full');
    fails = false;
    await click(findButton('Add to the gallery'));
    const body = backend.calls('POST gallery/upload')[1]!.body as FormData;
    expect(body.get('album_id')).toBe('3');
    expect((body.get('file') as File).name).toMatch(/^ai-generated-\d+\.jpg$/);
    expect(backend.calls('POST gallery/albums')).toHaveLength(0);
    expect(findButton('In the gallery').disabled).toBe(true);
  });

  it('shows it on the frame it is for, from the gallery', async () => {
    await open({ 'POST devices/7/push': { data: {} } }, { devices: [kitchen] });
    await describePicture('A fox');
    await click(findButton('Create'));
    await click(findButton('Show on a frame'));
    expect(backend.calls('POST gallery/upload')).toHaveLength(0);
    await click(findButton('Show now'));
    await flushPromises();
    expect(backend.calls('POST gallery/albums')[0]!.body).toEqual({
      name: 'AI',
    });
    expect(backend.calls('POST devices/7/push')[0]!.body).toEqual({
      image_id: 42,
    });
    expect(findButton('In the gallery').disabled).toBe(true);
  });

  it('makes one at a time, and leaves the last alone meanwhile', async () => {
    let answer: (reply: any) => void = () => {};
    let waits = false;
    await open({
      'POST ai/generate': () =>
        waits
          ? new Promise((done) => (answer = done))
          : { data: new Blob(['jpeg']) },
    });
    await describePicture('A fox');
    await click(findButton('Create'));
    waits = true;
    await click(findButton('Create'));
    await click(findButton('Create'));
    expect(backend.calls('POST ai/generate')).toHaveLength(2);
    expect(findButton('Show on a frame').disabled).toBe(true);
    expect(findButton('Add to the gallery').disabled).toBe(true);
    // Nothing is kept for a page that is gone
    const made = urls;
    wrapper.unmount();
    answer({ data: new Blob(['jpeg']) });
    await flushPromises();
    expect(urls).toBe(made);
  });

  it('takes the other service with its own model', async () => {
    await open(
      {},
      { settings: { has_openai_api_key: true, has_google_api_key: true } }
    );
    await describePicture('A fox');
    wrapper
      .findAllComponents({ name: 'VSelect' })[0]!
      .vm.$emit('update:modelValue', 'google');
    await flushPromises();
    await click(findButton('Create'));
    expect(asked()).toMatchObject({
      provider: 'google',
      model: 'gemini-nano-banana-3',
    });
  });
});
