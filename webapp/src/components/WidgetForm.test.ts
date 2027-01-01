import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { WidgetSetting } from '../api';
import { useConnectionsStore } from '../stores/connections';
import {
  bodyText,
  fakeBackend,
  flushPromises,
  freshPinia,
  inputByLabel,
  mountWithVuetify,
  typeInto,
} from '../test/helpers';
import WidgetForm from './WidgetForm.vue';

let wrapper: ReturnType<typeof mountWithVuetify>;
let backend: ReturnType<typeof fakeBackend>;
beforeEach(() => {
  vi.spyOn(console, 'error').mockImplementation(() => {});
});
afterEach(() => {
  wrapper?.unmount();
  backend?.restore();
});

async function mountForm(
  setting: Partial<WidgetSetting> & { type: string },
  value?: any,
  over: Record<string, any> = {},
  more: { accounts?: number[]; missing?: string[] } = {}
) {
  backend = fakeBackend({
    'GET home-assistant/entities': {
      data: {
        connected: true,
        entities: [{ id: 'todo.a', name: 'Shopping' }],
      },
    },
    ...over,
  });
  const pinia = freshPinia();
  useConnectionsStore().connections = (more.accounts ?? []).map(
    (id) =>
      ({
        id,
        source: 'google_calendar',
        name: `Account ${id}`,
        connected: true,
      }) as any
  );
  const one = { key: 'it', label: 'It', ...setting };
  wrapper = mountWithVuetify(WidgetForm, {
    pinia,
    props: {
      settings: [one] as any,
      modelValue: value === undefined ? {} : { it: value },
      missing: more.missing,
      'onUpdate:modelValue': (modelValue: any) =>
        wrapper.setProps({ modelValue }),
    },
  });
  await flushPromises();
}
const now = () => (wrapper.props() as any).modelValue.it;
const field = (name: string) => wrapper.findComponent({ name });

describe('WidgetForm', () => {
  it('takes a number from a list, with its default and Automatic', async () => {
    const max = { type: 'number', auto: true, min: 0, max: 10, default: 5 };
    await mountForm(max);
    const list = () => field('VSelect');
    expect(list().props('modelValue')).toBe(5);
    expect(list().props('items')).toHaveLength(11);
    await list().setValue(0);
    expect(now()).toBe(0);
    expect(bodyText()).toContain('Automatic');
    wrapper.unmount();
    // One to enter also starts with its default, and can be emptied
    await mountForm({ type: 'number', default: 24 });
    expect(inputByLabel('It').value).toBe('24');
    await typeInto(inputByLabel('It'), '');
    expect(now()).toBeNull();
    expect(inputByLabel('It').value).toBe('');
    wrapper.unmount();
    await mountForm({ type: 'choice', options: ['a', 'b'], default: 'b' });
    expect(list().props('modelValue')).toBe('b');
    expect(list().props('clearable')).toBe(false); // It would be 'b' again
    wrapper.unmount();
    await mountForm({ type: 'choice', options: ['a', 'b'] });
    expect(list().props('clearable')).toBe(true);
  });

  it('takes a text, and a number within its limits', async () => {
    await mountForm({ type: 'text' });
    await typeInto(inputByLabel('It'), 'Hello');
    expect(now()).toBe('Hello');
    wrapper.unmount();
    await mountForm({ type: 'number', min: 1, max: 9 });
    await typeInto(inputByLabel('It'), '12');
    expect(now()).toBe(12);
    expect(bodyText()).toContain('At most 9');
    await typeInto(inputByLabel('It'), '');
    expect(now()).toBeNull();
  });

  it('offers the date formats, and keeps one that is not among them', async () => {
    await mountForm({ type: 'date_format' }, 'Jan 2');
    const offered = field('VSelect').props('items') as any[];
    expect(offered.at(-1)).toEqual({ label: 'Jan 2', value: 'Jan 2' });
    field('VSelect').vm.$emit('update:modelValue', '02.01.2006');
    await flushPromises();
    expect(now()).toBe('02.01.2006');
  });

  it('asks for what goes with a switch only when that is on', async () => {
    await mountForm({ type: 'switch' });
    const format = { key: 'as', type: 'date_format', label: 'As', with: 'it' };
    const { settings } = wrapper.props() as any;
    await wrapper.setProps({
      settings: [...settings, format],
    });
    expect(field('VSelect').exists()).toBe(false);
    await wrapper.setProps({ modelValue: { it: true } });
    expect(field('VSelect').props('label')).toBe('As');
  });

  it('takes a place only with both of its numbers', async () => {
    await mountForm({ type: 'place' });
    const place = field('WeatherPlace');
    place.vm.$emit('update:latitude', 25);
    await flushPromises();
    expect(now()).toBeNull();
    // Still in the field
    expect(place.props('latitude')).toBe(25);
    place.vm.$emit('update:longitude', 121);
    await flushPromises();
    expect(now()).toEqual({ lat: 25, lon: 121 });
    place.vm.$emit('update:name', 'Taipei');
    await flushPromises();
    expect(now()).toEqual({ lat: 25, lon: 121, name: 'Taipei' });
    place.vm.$emit('update:name', '');
    await flushPromises();
    expect(now()).toEqual({ lat: 25, lon: 121 });
  });

  it('asks Home Assistant for the kinds it takes', async () => {
    await mountForm({ type: 'ha_entity', domain: ['todo'] }, 'todo.gone');
    expect(backend.seen[0].query).toEqual({ domain: 'todo' });
    const picker = field('VAutocomplete');
    // One that is gone stays picked, by its ID
    expect(picker.props('items')).toEqual([
      { id: 'todo.a', name: 'Shopping' },
      { id: 'todo.gone', name: 'todo.gone' },
    ]);
    const found = picker.props('customFilter') as any;
    const raw = { id: 'todo.a', name: 'Shopping' };
    expect(found('', 'shop todo', { raw })).toBe(true);
    expect(found('', 'shop light', { raw })).toBe(false);
    picker.vm.$emit('update:modelValue', 'todo.a');
    await flushPromises();
    expect(now()).toBe('todo.a');
  });

  it('tells when Home Assistant is not connected, or not answering', async () => {
    await mountForm({ type: 'ha_entity' }, undefined, {
      'GET home-assistant/entities': {
        data: { connected: false, entities: [] },
      },
    });
    expect(bodyText()).toContain('This needs Home Assistant');
    wrapper.unmount();
    await mountForm({ type: 'ha_entity' }, undefined, {
      'GET home-assistant/entities': {
        status: 502,
        data: { error: 'Home Assistant did not answer' },
      },
    });
    expect(bodyText()).toContain('Home Assistant did not answer');
  });

  it('picks a calendar of the accounts there are', async () => {
    const calendars = [{ id: 'team@x', summary: 'Team' }];
    await mountForm(
      { type: 'calendar' },
      undefined,
      { 'GET connections/8/calendars': { data: calendars } },
      { accounts: [8] }
    );
    field('VSelect').vm.$emit('update:modelValue', 'team@x');
    await flushPromises();
    expect(now()).toEqual({ id: 'team@x', connection_id: 8 });
    wrapper.unmount();
    await mountForm({ type: 'calendar' });
    expect(bodyText()).toContain('Add a Google account');
  });

  it('points out what is missing', async () => {
    await mountForm({ type: 'text' }, undefined, {}, { missing: ['it'] });
    expect(bodyText()).toContain('Needed for this widget');
  });
});
