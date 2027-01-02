import { afterEach, describe, expect, it } from 'vitest';
import FramesTab from './FramesTab.vue';
import { useAuthStore } from '../stores/auth';
import type { Device } from '../api';
import {
  bodyText,
  click,
  findButton,
  freshPinia,
  mountWithVuetify,
} from '../test/helpers';

let wrapper: ReturnType<typeof mountWithVuetify>;
afterEach(() => wrapper?.unmount());

const frame = (over: Partial<Device>): Device => ({
  id: 1,
  name: 'Hall',
  host: 'hall.local',
  width: 800,
  height: 480,
  orientation: 'landscape',
  enable_collage: false,
  created_at: '',
  ...over,
});

function mountTab(devices: Device[], props: Record<string, any> = {}) {
  const pinia = freshPinia();
  useAuthStore().setToken('to&ken');
  wrapper = mountWithVuetify(FramesTab, {
    pinia,
    props: {
      devices,
      loaded: true,
      failed: false,
      wakingDevice: null,
      ...props,
    },
  });
}
const tiles = () =>
  Array.from(document.querySelectorAll<HTMLElement>('.frame-tile'));

describe('FramesTab', () => {
  it('shows the picture last sent to a frame, anew once it changes', async () => {
    const at = '2026-12-25T10:00:00.5Z';
    mountTab([frame({ picture_at: at }), frame({ id: 2, name: 'Study' })]);
    const [hall, study] = tiles();
    const src = () => hall.querySelector('img')!.getAttribute('src')!;
    const url = new URL(src(), 'http://x/');
    expect(url.pathname).toBe('/api/devices/1/picture');
    expect(url.searchParams.get('token')).toBe('to&ken');
    const before = src();
    expect(study.querySelector('img')).toBeNull();
    expect(study.textContent).toContain('No picture yet');

    // One that doesn't load is no picture either
    hall.querySelector('img')!.dispatchEvent(new Event('error'));
    await wrapper.vm.$nextTick();
    expect(hall.querySelector('img')).toBeNull();
    await wrapper.setProps({
      devices: [frame({ picture_at: '2026-12-25T11:00:00Z' })],
    });
    expect(src()).not.toBe(before);
  });

  it('has a blank panel in the shape it hangs in', () => {
    mountTab([
      frame({}),
      frame({ id: 2, orientation: 'portrait' }),
      frame({ id: 3, width: 0, height: 0 }),
    ]);
    const shapes = Array.from(
      document.querySelectorAll<HTMLElement>('.blank')
    ).map((b) => Number(b.style.getPropertyValue('--shape')));
    expect(shapes[0]).toBeCloseTo(5 / 3);
    expect(shapes[1]).toBeCloseTo(3 / 5);
    expect(shapes[2]).toBeCloseTo(5 / 3);
  });

  it('offers what can be done with a frame', async () => {
    const devices = [
      frame({ bt_wake_ready: true, auth_required: true }),
      frame({ id: 2, name: 'Study' }),
    ];
    mountTab(devices);
    const [hall, study] = tiles();
    expect(study.textContent).not.toContain('Wake');
    expect(study.textContent).not.toContain('Password required');
    await click(findButton('Wake'));
    await click(findButton('Password required'));
    await click(hall.querySelector('.open')!);
    expect(wrapper.emitted('wake')).toEqual([[devices[0]]]);
    expect(wrapper.emitted('password')).toEqual([[devices[0]]]);
    expect(wrapper.emitted('open')).toEqual([[devices[0]]]);

    await click(study.querySelector('[aria-label="More for Study"]')!);
    const items = Array.from(
      document.querySelectorAll<HTMLElement>('.v-overlay--active .v-list-item')
    );
    expect(items.map((i) => i.textContent?.trim())).toEqual([
      'Settings',
      "Open the frame's own page",
      'Remove',
    ]);
    expect(items[1].getAttribute('href')).toBe('http://hall.local');
    await click(items[2]);
    expect(wrapper.emitted('remove')).toEqual([[devices[1]]]);
  });

  it('wakes one frame at a time', () => {
    mountTab(
      [
        frame({ bt_wake_ready: true }),
        frame({ id: 2, name: 'Study', bt_wake_ready: true }),
      ],
      { wakingDevice: 1 }
    );
    const buttons = Array.from(
      document.querySelectorAll<HTMLButtonElement>(
        '[title="Wake via server Bluetooth"]'
      )
    );
    expect(buttons.map((b) => b.disabled)).toEqual([true, true]);
    expect(buttons[0].className).toContain('v-btn--loading');
    expect(buttons[1].className).not.toContain('v-btn--loading');
  });

  it('says there are none only once that is known', async () => {
    mountTab([], { loaded: false });
    expect(bodyText()).not.toContain('No frames yet');
    await wrapper.setProps({ loaded: true });
    expect(bodyText()).toContain('No frames yet');
    await click(findButton('Add frame'));
    expect(wrapper.emitted('add')).toHaveLength(1);
  });
});
