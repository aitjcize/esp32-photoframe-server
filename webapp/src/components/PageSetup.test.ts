import { afterEach, describe, expect, it } from 'vitest';
import { ref } from 'vue';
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
import { PREVIEW_SIDE } from '../utils/previewSide';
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
  pageId: number | null = 3,
  provide: Record<symbol, unknown> = {}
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
    global: { provide },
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
  [...document.querySelectorAll<HTMLElement>('.widget')].find((i) =>
    i.textContent!.includes(name)
  )!;
const open = (name: string) => row(name).querySelector<HTMLElement>('.name')!;
const isOff = (name: string) => row(name).classList.contains('off');
const toggle = (name: string) =>
  row(name).querySelector<HTMLElement>(
    `input[aria-label="${name} on this frame"]`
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
    expect(isOff('Weather')).toBe(true);
    expect(row('Value').textContent).toContain('Entity: to be chosen');
    expect(bodyText()).toContain('With examples where something');

    const had = { v: { settings: { entity: 'sensor.a' } } };
    await wrapper.setProps({ setups: { 3: had } } as any);
    select('Page').vm.$emit('update:modelValue', 3);
    await flushPromises();
    expect(setups()).toEqual({ 3: had });
    expect(row('Value').textContent).toContain('sensor.a');
  });

  it('has the settings of a widget back when it is turned on again', async () => {
    await mountSetup({
      3: {
        d: { settings: { format: '2006' } },
        v: { widget: 'core/date', settings: {} },
      },
    });
    const form = () => wrapper.findComponent({ name: 'WidgetForm' });
    await click(open('Date'));
    form().vm.$emit('update:modelValue', { format: '01' });
    await flushPromises();
    expect(setups()[3].d.settings).toEqual({ format: '01' });
    await click(toggle('Date'));
    expect(setups()[3].d).toEqual({ widget: 'none' });
    expect(form().exists()).toBe(false);
    await click(toggle('Date'));
    expect(setups()[3].d).toEqual({ settings: { format: '01' } });
    expect(form().exists()).toBe(false);
    // The other places are as they were
    expect(setups()[3].v).toEqual({ widget: 'core/date', settings: {} });
  });

  it('opens the settings of a widget in its own row, one at a time', async () => {
    await mountSetup({ 3: {} });
    expect(row('Date').querySelector('.settings')).toBeNull();
    await click(open('Date'));
    expect(row('Date').querySelector('.settings')).toBeTruthy();
    expect(open('Date').getAttribute('aria-expanded')).toBe('true');
    // Only its own: what is on the page is up to the page
    const offered = wrapper
      .findAllComponents({ name: 'VSelect' })
      .map((s) => s.props('label'));
    expect(offered).toEqual(['Page', 'As']);
    await click(open('Value'));
    expect(row('Date').querySelector('.settings')).toBeNull();
    expect(row('Value').querySelector('.settings')).toBeTruthy();
    await click(open('Value'));
    expect(document.querySelector('.settings')).toBeNull();
  });

  it('turns widgets on and off', async () => {
    await mountSetup({ 3: { w: { widget: 'none' } } });
    await click(toggle('Date'));
    expect(setups()[3].d).toEqual({ widget: 'none' });
    expect(isOff('Date')).toBe(true);
    await click(toggle('Date'));
    expect(setups()[3].d).toEqual({});
    expect(isOff('Date')).toBe(false);
    expect(document.querySelector('.settings')).toBeNull();
    // This one needs a place first
    await click(toggle('Weather'));
    expect(setups()[3].w).toEqual({ settings: {} });
    expect(row('Weather').textContent).toContain('Needed for this widget');
    // The row of one that is off turns it on too
    await click(toggle('Date'));
    await click(open('Date'));
    expect(setups()[3].d).toEqual({});
    expect(row('Date').querySelector('.settings')).toBeTruthy();
  });

  it('has nothing to open for a widget without settings', async () => {
    await mountSetup({ 3: {} });
    usePagesStore().widgets = [widget('date', 'Date'), ...widgets.slice(1)];
    await flushPromises();
    expect(open('Date').hasAttribute('disabled')).toBe(true);
    await click(toggle('Date'));
    await click(open('Date'));
    expect(isOff('Date')).toBe(false);
    expect(document.querySelector('.settings')).toBeNull();
    expect(open('Date').hasAttribute('aria-expanded')).toBe(false);
  });

  it('puts its picture beside all settings of a window with the room', async () => {
    const side = document.body.appendChild(document.createElement('div'));
    const at = ref<HTMLElement | null>(null);
    await mountSetup({ 3: {} }, 3, { [PREVIEW_SIDE as symbol]: at });
    expect(wrapper.element.querySelector('.look')).toBeTruthy();
    at.value = side;
    await flushPromises();
    expect(side.querySelector('.look')).toBeTruthy();
    expect(wrapper.element.querySelector('.look')).toBeNull();
    at.value = null;
    await flushPromises();
    expect(wrapper.element.querySelector('.look')).toBeTruthy();
    side.remove();
  });

  it('edits the page itself from there', async () => {
    await mountSetup({ 3: {} });
    await click(findButton('Edit page'));
    const editor = document.querySelector('.page-editor')!;
    expect(editor.querySelector('input')!.value).toBe('Morning');
    // There is only this frame to look at it on
    expect(editor.textContent).not.toContain('Seen on');
  });
});
