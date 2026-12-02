import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import RotationSchedule from './RotationSchedule.vue';
import {
  bodyText,
  click,
  findButton,
  flushPromises,
  mountWithVuetify,
  typeInto,
} from '../test/helpers';

let wrapper: ReturnType<typeof mountWithVuetify>;
afterEach(() => wrapper?.unmount());

function mountSchedule(props: Record<string, any>) {
  wrapper = mountWithVuetify(RotationSchedule, {
    props: {
      ...props,
      'onUpdate:modelValue': (v: string[]) =>
        wrapper.setProps({ modelValue: v }),
    } as any,
  });
  return wrapper;
}

const emitted = () =>
  (wrapper.emitted('update:modelValue') || []).map((e) => e[0] as string[]);
const last = () => emitted()[emitted().length - 1];

describe('RotationSchedule', () => {
  it('describes the loaded rules without emitting a normalized copy', async () => {
    mountSchedule({ modelValue: ['0 */12 *', '30 8,18 1-5'] });
    await flushPromises();
    expect(bodyText()).toContain('Rotate every 12 hours, every day');
    expect(bodyText()).toContain('Rotate at 8:30 AM, 6:30 PM, weekdays');
    expect(emitted()).toEqual([]);
  });

  it('adds a schedule card and emits both rules', async () => {
    mountSchedule({ modelValue: ['0 */12 *'] });
    await click(findButton('Add another schedule'));
    expect(last()).toEqual(['0 */12 *', '0 */12 *']);
    expect(bodyText()).toContain('Schedule 2');
  });

  it('removing the only other card leaves one schedule', async () => {
    mountSchedule({ modelValue: ['0 */12 *', '0 */6 *'] });
    const del = document.querySelector('.mdi-delete')!.closest('button')!;
    await click(del);
    expect(last()).toEqual(['0 */6 *']);
    expect(document.querySelector('.mdi-delete')).toBeNull();
  });

  it('switches a card to weekdays', async () => {
    mountSchedule({ modelValue: ['0 */12 *'] });
    await click(findButton('Weekdays'));
    expect(last()).toEqual(['0 */12 1-5']);
  });

  it('custom days start on Mon-Fri and keep at least one day', async () => {
    mountSchedule({ modelValue: ['0 */12 *'] });
    await click(findButton('Custom'));
    expect(last()).toEqual(['0 */12 1,2,3,4,5']);
    const chip = (label: string) =>
      Array.from(document.querySelectorAll('.v-chip')).find(
        (c) => (c.textContent || '').trim() === label
      ) as HTMLElement;
    for (const d of ['Tue', 'Wed', 'Thu', 'Fri']) await click(chip(d));
    expect(last()).toEqual(['0 */12 1']);
    await click(chip('Mon'));
    // Mon is the last day left: it stays.
    expect(last()).toEqual(['0 */12 1']);
    await click(chip('Sun'));
    expect(last()).toEqual(['0 */12 0,1']);
  });

  it('specific times compile one rule per distinct minute', async () => {
    mountSchedule({ modelValue: ['0 */12 *'] });
    await click(findButton('At specific times'));
    expect(last()).toEqual(['0 8 *']);
    await click(findButton('Add time'));
    expect(last()).toEqual(['0 8,12 *']);
    const times = document.querySelectorAll('input[type="time"]');
    await typeInto(times[1] as HTMLInputElement, '12:30');
    expect(last()).toEqual(['0 8 *', '30 12 *']);
  });

  it('edits a rule as a raw cron expression and flags an invalid one', async () => {
    mountSchedule({ modelValue: ['0 */12 *'] });
    await click(findButton('Advanced (cron)'));
    const raw = document.querySelector(
      'input[type="text"]'
    ) as HTMLInputElement;
    expect(raw.value).toBe('0 */12 *');
    await typeInto(raw, '15 9 *');
    expect(last()).toEqual(['15 9 *']);
    expect(bodyText()).toContain('Custom: 15 9 *');
    await typeInto(raw, '99 * *');
    expect(bodyText()).toContain('Invalid cron expression');
    await typeInto(raw, '15 9 *');
    await click(findButton('Use builder'));
    expect(bodyText()).toContain('Rotate at 9:15 AM, every day');
  });

  it('warns when the schedules need more rules than the device takes', async () => {
    const eight = Array.from({ length: 8 }, (_, i) => `${i} 9 *`);
    mountSchedule({ modelValue: eight });
    await flushPromises();
    expect(bodyText()).toContain(
      'This uses 8 rules, but the device supports at most 7.'
    );
    expect(findButton('Add another schedule').disabled).toBe(true);
  });

  it('follows a new modelValue from the parent', async () => {
    mountSchedule({ modelValue: ['0 */12 *'] });
    await wrapper.setProps({ modelValue: ['0 */3 0,6'] });
    await flushPromises();
    expect(bodyText()).toContain('Rotate every 3 hours, weekends');
    expect(emitted()).toEqual([]);
  });

  it('offers only an interval on firmware without cron support', async () => {
    mountSchedule({ modelValue: ['*/30 * *'], supportsCron: false });
    await flushPromises();
    expect(bodyText()).toContain(
      "This device's firmware only supports a simple repeating interval."
    );
    expect(bodyText()).toContain('Rotate every 30 minutes, every day');
    expect(() => findButton('Add another schedule')).toThrow();
    expect(() => findButton('Advanced (cron)')).toThrow();
  });

  describe('upcoming rotations', () => {
    // Monday 2026-01-05 20:10 local time.
    const now = new Date(2026, 0, 5, 20, 10);
    const label = (d: Date) =>
      d.toLocaleString([], {
        weekday: 'short',
        hour: '2-digit',
        minute: '2-digit',
      });
    const chips = () =>
      Array.from(document.querySelectorAll('.v-chip')).map((c) =>
        (c.textContent || '').trim()
      );

    beforeEach(() => {
      vi.useFakeTimers({ toFake: ['Date'] });
      vi.setSystemTime(now);
    });
    afterEach(() => vi.useRealTimers());

    it('lists the next four runs after now', async () => {
      mountSchedule({ modelValue: ['0 * *'] });
      await flushPromises();
      expect(bodyText()).toContain('Upcoming rotations');
      expect(chips()).toEqual(
        [21, 22, 23, 24].map((h) => label(new Date(2026, 0, 5, h, 0)))
      );
    });

    it('skips runs inside the quiet hours', async () => {
      // Quiet 22:00-07:00: after 21:00 the next runs are the next morning's.
      mountSchedule({
        modelValue: ['0 * *'],
        sleep: { enabled: true, start: 22 * 60, end: 7 * 60 },
      });
      await flushPromises();
      expect(chips()).toEqual([
        label(new Date(2026, 0, 5, 21, 0)),
        label(new Date(2026, 0, 6, 7, 0)),
        label(new Date(2026, 0, 6, 8, 0)),
        label(new Date(2026, 0, 6, 9, 0)),
      ]);
    });

    it('ignores quiet hours that are switched off', async () => {
      mountSchedule({
        modelValue: ['0 * *'],
        sleep: { enabled: false, start: 22 * 60, end: 7 * 60 },
      });
      await flushPromises();
      expect(chips()[1]).toBe(label(new Date(2026, 0, 5, 22, 0)));
    });
  });
});
