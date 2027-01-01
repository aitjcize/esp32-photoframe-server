import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  bodyText,
  click,
  fakeBackend,
  findButton,
  flushPromises,
  freshPinia,
  mountWithVuetify,
} from '../test/helpers';
import ShowOnFrameDialog from './ShowOnFrameDialog.vue';

let wrapper: ReturnType<typeof mountWithVuetify>;
let backend: ReturnType<typeof fakeBackend>;
beforeEach(() => {
  sessionStorage.clear();
  vi.spyOn(console, 'error').mockImplementation(() => {});
});
afterEach(() => {
  wrapper?.unmount();
  backend?.restore();
  vi.restoreAllMocks();
});

const frames = [1, 2].map((id) => ({
  id,
  name: `F${id}`,
  host: `f${id}.local`,
  width: 800,
  height: 480,
  orientation: 'landscape',
}));
async function open(frame: number | null, routes: Record<string, any> = {}) {
  backend = fakeBackend({
    'GET devices': { data: frames },
    'POST devices/*': { data: {} },
    ...routes,
  });
  wrapper = mountWithVuetify(ShowOnFrameDialog, {
    pinia: freshPinia(),
    props: { modelValue: true, src: 'a.jpg', photo: () => 9, frame },
  });
  await flushPromises();
}
const preview = () => document.querySelector('img')?.alt;

describe('ShowOnFrameDialog', () => {
  it('starts with the frame meant, or else the last one used', async () => {
    sessionStorage.setItem('photoframe_preferred_device', '1');
    await open(2);
    expect(preview()).toContain('F2');
    wrapper.unmount();
    backend.restore();
    // One that is gone
    await open(7);
    expect(preview()).toBeUndefined();
    expect(findButton('Show now').disabled).toBe(true);
    wrapper.unmount();
    backend.restore();
    await open(null);
    expect(preview()).toContain('F1');
  });

  it('has no frames of before when they can not be loaded', async () => {
    await open(1);
    backend.routes['GET devices'] = { status: 500 };
    await wrapper.setProps({ modelValue: false });
    await wrapper.setProps({ modelValue: true });
    await flushPromises();
    expect(bodyText()).toContain('Failed to load the frames');
    expect(bodyText()).not.toContain('F1 (');
    expect(bodyText()).not.toContain('No frames yet');
  });

  it('shows it once', async () => {
    let done: (reply: any) => void = () => {};
    await open(1, {
      'POST devices/1/push': () => new Promise((to) => (done = to)),
    });
    await click(findButton('Show now'));
    await click(findButton('Show now'));
    expect(backend.calls('POST devices/1/push')).toHaveLength(1);
    done({ data: {} });
    await flushPromises();
    expect(wrapper.emitted('shown')).toHaveLength(1);
  });
});
