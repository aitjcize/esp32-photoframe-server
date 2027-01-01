import { afterEach, describe, expect, it } from 'vitest';
import type { Page, Spots, Widget } from '../api';
import { usePagesStore } from '../stores/pages';
import {
  bodyText,
  click,
  fakeBackend,
  findButton,
  flushPromises,
  freshPinia,
  mountWithVuetify,
} from '../test/helpers';
import PageSetup from './PageSetup.vue';

const widget = (id: string, name: string, ...settings: any[]): Widget => ({
  id: `core/${id}`,
  name,
  description: '',
  sizes: ['card'],
  settings,
});
const entity = {
  key: 'entity',
  type: 'ha_entity',
  label: 'Entity',
  required: true,
};
const widgets = [
  widget('date', 'Date', { key: 'format', type: 'date_format', label: 'As' }),
  widget('ha-value', 'Value', entity),
  widget('weather', 'Weather', {
    key: 'place',
    type: 'place',
    label: 'Place',
    required: true,
  }),
];
const item = (id: string, of: string) => ({
  id,
  zone: 'cards',
  widget: `core/${of}`,
  settings: {},
});
const page: Page = {
  id: 3,
  name: 'Morning',
  layout: 'dashboard',
  items: [item('d', 'date'), item('v', 'ha-value'), item('w', 'weather')],
};

let wrapper: ReturnType<typeof mountWithVuetify>;
let backend: ReturnType<typeof fakeBackend>;
afterEach(() => {
  wrapper?.unmount();
  backend?.restore();
});
const mountSetup = async (
  setups: Record<number, Spots>,
  pageId: number | null = 3
) => {
  backend = fakeBackend({
    'POST layout-preview': {
      data: { image: '', width: 800, height: 480, boxes: [], old: false },
    },
    'GET home-assistant/entities': { data: { connected: true, entities: [] } },
  });
  const pinia = freshPinia();
  Object.assign(usePagesStore(), {
    pages: [page],
    widgets,
    layouts: [
      {
        id: 'dashboard',
        photo: false,
        zones: ['cards'],
        sizes: { cards: 'card' },
      },
    ],
    loaded: true,
  });
  wrapper = mountWithVuetify(PageSetup, {
    pinia,
    props: {
      pageId,
      setups,
      panel: { width: 800, height: 480 },
      data: {},
      'onUpdate:pageId': (pageId: number) => wrapper.setProps({ pageId }),
      'onUpdate:setups': (setups: any) => wrapper.setProps({ setups }),
    } as any,
  });
  await flushPromises();
};
const setups = () => (wrapper.props() as any).setups;
const row = (name: string) =>
  [...document.querySelectorAll<HTMLElement>('.v-list-item')].find((i) =>
    i.textContent!.includes(name)
  )!;
const select = (label: string) =>
  wrapper
    .findAllComponents({ name: 'VSelect' })
    .find((s) => s.props('label') === label)!;

describe('PageSetup', () => {
  it('starts a page with what is known, and keeps what a frame had on one', async () => {
    await mountSetup({}, null);
    expect(bodyText()).not.toContain('Weather');
    select('Page').vm.$emit('update:modelValue', 3);
    await flushPromises();
    expect(setups()).toEqual({ 3: { w: { widget: 'none' } } });
    expect(row('Weather').textContent).toContain('Not shown');
    expect(row('Value').textContent).toContain('Entity: to be chosen');
    expect(bodyText()).toContain('With examples where something');

    const had = { v: { settings: { entity: 'sensor.a' } } };
    await wrapper.setProps({ setups: { 3: had } } as any);
    select('Page').vm.$emit('update:modelValue', 3);
    await flushPromises();
    expect(setups()).toEqual({ 3: had });
    expect(row('Value').textContent).toContain('sensor.a');
  });

  it('puts another widget in a place, nothing, or its own again', async () => {
    await mountSetup({ 3: { d: { settings: { format: '2006' } } } });
    await click(row('Value'));
    const shows = () => select('Shows');
    expect(shows().props('items')).toEqual([
      { title: 'Value', value: 'core/ha-value' },
      { title: 'Date', value: 'core/date' },
      { title: 'Weather', value: 'core/weather' },
      { title: 'Nothing', value: 'none' },
    ]);
    shows().vm.$emit('update:modelValue', 'core/date');
    await flushPromises();
    expect(setups()[3].v).toEqual({ widget: 'core/date', settings: {} });
    wrapper
      .findComponent({ name: 'WidgetForm' })
      .vm.$emit('update:modelValue', { format: '01' });
    await flushPromises();
    expect(setups()[3].v.settings).toEqual({ format: '01' });
    shows().vm.$emit('update:modelValue', 'none');
    await flushPromises();
    expect(setups()[3].v).toEqual({ widget: 'none' });
    expect(wrapper.findComponent({ name: 'WidgetForm' }).exists()).toBe(false);
    shows().vm.$emit('update:modelValue', 'core/ha-value');
    await flushPromises();
    expect(setups()[3].v).toEqual({ settings: {} });
    expect(bodyText()).toContain('Needed for this widget');
    // The other places are as they were
    expect(setups()[3].d).toEqual({ settings: { format: '2006' } });
    await click(findButton('All widgets'));
    expect(row('Date')).toBeTruthy();
  });
});
