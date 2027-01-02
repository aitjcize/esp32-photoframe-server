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

const placeholder = (id: string, more: object = {}) => ({
  ...item(id, ''),
  widget: '',
  open: true,
  ...more,
});
const own: Page = {
  id: 4,
  name: 'Mine',
  layout: 'html',
  html: '<main></main>',
  items: [
    item('d', 'date'),
    placeholder('left', { label: 'Left card' }),
    placeholder('right', { label: 'Right card', widget: 'core/ha-value' }),
  ],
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
    pages: [page, own],
    widgets,
    layouts: [
      {
        id: 'dashboard',
        photo: false,
        zones: ['cards'],
        sizes: { cards: 'card' },
      },
      {
        id: 'html',
        photo: false,
        zones: ['cards', 'strip'],
        sizes: { cards: 'card', strip: 'strip' },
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

  it('starts another page with the photos, place and calendar of this one', async () => {
    const choice = (id: string, name: string, type: string): Widget =>
      widget(id, name, { key: type, type, label: type, required: true });
    await mountSetup({}, null);
    const store = usePagesStore();
    store.widgets = [
      widgets[0]!,
      choice('photo', 'Photo', 'photos'),
      choice('weather', 'Weather', 'place'),
      choice('calendar', 'Calendar', 'calendar'),
    ];
    const all = [
      item('p', 'photo'),
      item('w', 'weather'),
      item('c', 'calendar'),
    ];
    store.pages = [
      { ...page, items: all },
      { ...page, id: 5, name: 'Plain', items: [item('d', 'date')] },
      { ...own, id: 6, items: all.map((i) => ({ ...i, id: `${i.id}2` })) },
    ];
    const photos = { source: 'immich', connection_id: 1, album_ids: [2] };
    const place = { lat: 25, lon: 121, name: 'Taipei' };
    const calendar = { id: 'family', connection_id: 8 };
    const on = {
      p: { settings: { photos } },
      w: { settings: { place } },
      c: { settings: { calendar } },
    };
    const to = async (id: number) => {
      select('Page').vm.$emit('update:modelValue', id);
      await flushPromises();
    };
    await wrapper.setProps({ pageId: 3, setups: { 3: on } } as any);
    // Also after a look at one that has none of them
    await to(5);
    await to(6);
    expect(setups()[6]).toEqual({ p2: on.p, w2: on.w, c2: on.c });

    // What the schedule showed without a page goes first
    const other = { source: 'pexels', connection_id: 4 };
    await wrapper.setProps({
      pageId: 3,
      setups: { 3: on },
      data: { photos: other },
    } as any);
    await to(6);
    expect(setups()[6].p2.settings.photos).toEqual(other);

    // But another photo on this one goes by those on it
    store.pages[0]!.items = [item('p', 'photo'), item('q', 'photo')];
    await wrapper.setProps({
      pageId: 3,
      setups: { 3: { p: on.p, q: { widget: 'none', settings: {} } } },
    } as any);
    const switches = document.querySelectorAll<HTMLElement>(
      'input[aria-label="Photo on this frame"]'
    );
    await click(switches[1]!);
    expect(setups()[3].q.settings.photos).toEqual(photos);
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

  it('offers only the settings of use where a widget is', async () => {
    await mountSetup({ 3: {} });
    const store = usePagesStore();
    store.widgets = store.widgets.map((w) => ({
      ...w,
      settings: [
        ...w.settings,
        { key: 'a', type: 'switch', label: 'On a card', sizes: ['card'] },
        { key: 'b', type: 'switch', label: 'In a strip', sizes: ['strip'] },
      ],
    }));
    await click(open('Date'));
    expect(row('Date').textContent).toContain('On a card');
    expect(row('Date').textContent).not.toContain('In a strip');
    // And nothing opens where there is none of them
    store.widgets = store.widgets.map((w) => ({
      ...w,
      settings: w.settings.filter((s) => s.key === 'b'),
    }));
    await flushPromises();
    expect(row('Date').querySelector('.settings')).toBeNull();
    expect(open('Date').getAttribute('aria-expanded')).toBeNull();
  });

  it('lets each frame choose whether a photo tells when it was taken', async () => {
    await mountSetup({ 3: {} });
    usePagesStore().widgets = widgets.map((w) =>
      w.id === 'core/date'
        ? widget(
            'date',
            'Photo',
            {
              key: 'taken',
              type: 'switch',
              label: 'When the photo was taken',
              sizes: ['card'],
            },
            {
              key: 'format',
              type: 'date_format',
              label: 'Date format',
              sizes: ['card'],
              with: 'taken',
            }
          )
        : w
    );
    await flushPromises();
    await click(open('Photo'));
    expect(row('Photo').textContent).not.toContain('Date format');
    await click(
      row('Photo').querySelector<HTMLElement>('.settings input[type=checkbox]')!
    );
    expect(setups()[3].d.settings).toEqual({ taken: true });
    expect(row('Photo').textContent).toContain('Date format');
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

  it('fills the placeholders of a page with what the frame is to have', async () => {
    await mountSetup({ 4: {} }, 4);
    const sent = () =>
      wrapper.findComponent({ name: 'LayoutPreview' }).props('page') as Page;
    // Nothing is missing: a placeholder can stay empty
    expect(row('Left card').textContent).toContain('Nothing yet');
    expect(row('Left card').querySelector('input[type=checkbox]')).toBeNull();
    expect(toggle('Date')).toBeTruthy();
    expect(sent().html).toBe('<main></main>');
    expect(sent().items!.map((i) => i.id)).toEqual(['d', 'left', 'right']);

    await click(open('Left card'));
    expect(
      select('Show')
        .props('items')
        .map((i: any) => i.name)
    ).toEqual(['Nothing', 'Date', 'Value', 'Weather']);
    expect(wrapper.findComponent({ name: 'WidgetForm' }).exists()).toBe(false);
    select('Show').vm.$emit('update:modelValue', 'core/weather');
    await flushPromises();
    expect(setups()[4].left.widget).toBe('core/weather');
    expect(row('Left card').textContent).toContain('Place: to be chosen');
    const form = wrapper.findComponent({ name: 'WidgetForm' });
    form.vm.$emit('update:modelValue', { place: { lat: 1, lon: 2 } });
    await flushPromises();
    expect(setups()[4].left).toEqual({
      widget: 'core/weather',
      settings: { place: { lat: 1, lon: 2 } },
    });
    expect(row('Left card').textContent).toContain('Weather');

    // Empty again, and the one that has a widget of the page's own
    select('Show').vm.$emit('update:modelValue', 'none');
    await flushPromises();
    expect(setups()[4].left).toEqual({});
    await click(open('Right card'));
    expect(select('Show').props('modelValue')).toBe('core/ha-value');
    select('Show').vm.$emit('update:modelValue', 'none');
    await flushPromises();
    expect(setups()[4].right).toEqual({ widget: 'none' });
    expect(row('Right card').textContent).toContain('Nothing');
    expect(isOff('Right card')).toBe(false);
    select('Show').vm.$emit('update:modelValue', 'core/ha-value');
    await flushPromises();
    expect(setups()[4].right).toEqual({ settings: {} });
  });

  it('offers Home Assistant to connect in place of its widgets', async () => {
    await mountSetup({}, 4);
    const store = usePagesStore();
    store.homeAssistant = false;
    await click(open('Left card'));
    const names = () =>
      select('Show')
        .props('items')
        .map((i: any) => i.name);
    expect(names()).toEqual([
      'Nothing',
      'Date',
      'Weather',
      'Connect Home Assistant',
    ]);
    select('Show').vm.$emit('update:modelValue', '+home');
    await flushPromises();
    expect(setups()[4]?.left).toBeUndefined();
    expect(bodyText()).toContain('long-lived access token');
    // One that is there already stays in its list
    await click(open('Right card'));
    expect(names()).toContain('Value');
    store.homeAssistant = true;
    await flushPromises();
    expect(names()).not.toContain('Connect Home Assistant');
  });

  it('drops what it had for a widget that the page has another for now', async () => {
    const had = { settings: { entity: 'sensor.a' } };
    await mountSetup(
      { 4: { d: had, left: { widget: 'core/date', settings: {} } } },
      4
    );
    const store = usePagesStore();
    store.fetch = async () => {
      store.pages = store.pages.map((p) =>
        p.id !== 4
          ? p
          : {
              ...p,
              items: p.items.map((i) =>
                i.id === 'd' ? { ...i, widget: 'core/ha-value' } : i
              ),
            }
      );
    };
    wrapper.findComponent({ name: 'PageEditor' }).vm.$emit('saved');
    await flushPromises();
    expect(setups()[4]).toEqual({
      left: { widget: 'core/date', settings: {} },
    });
  });

  it('has the settings of the page itself, where they differ from it', async () => {
    const strength = {
      key: 'backdrop',
      type: 'choice',
      label: 'Backdrop',
      options: ['None', 'Light', 'Strong'],
      default: 'Light',
    };
    const large = { key: 'large', type: 'switch', label: 'Large' };
    await mountSetup({ 4: { d: { settings: {} } } }, 4);
    const store = usePagesStore();
    store.pages = [
      page,
      { ...own, form: [strength, { ...large, default: false }] as any },
    ];
    await flushPromises();
    expect(select('Backdrop').props('modelValue')).toBe('Light');
    await select('Backdrop').setValue('Strong');
    expect(setups()[4]['*']).toEqual({ settings: { backdrop: 'Strong' } });
    const preview = wrapper.findComponent({ name: 'LayoutPreview' });
    expect((preview.props() as any).page.settings).toEqual({
      backdrop: 'Strong',
      large: false,
    });
    await select('Backdrop').setValue('Light');
    expect(setups()[4]).toEqual({ d: { settings: {} } });
  });

  it('has nothing of a Home Assistant there is not', async () => {
    await mountSetup({}, null);
    const store = usePagesStore();
    store.homeAssistant = false;
    await flushPromises();
    await wrapper.findComponent({ name: 'VSelect' }).setValue(3);
    await flushPromises();
    const setups = wrapper.emitted('update:setups')!.at(-1)![0] as any;
    expect(setups[3].v).toEqual({ widget: 'none' });
    await wrapper.setProps({ setups, pageId: 3 });
    expect(bodyText()).toContain('Weather');
    expect(bodyText()).not.toContain('Value');
    // Once it is there, it can be turned on
    store.homeAssistant = true;
    await flushPromises();
    expect(bodyText()).toContain('Value');
  });
});
