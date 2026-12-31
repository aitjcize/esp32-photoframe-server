import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { nextTick } from 'vue';
import type { FramePage } from '../api';
import { useSnackbar } from '../composables/useSnackbar';
import { useConnectionsStore } from '../stores/connections';
import {
  bodyText,
  click,
  fakeBackend,
  findButton,
  flushPromises,
  freshPinia,
  inputByLabel,
  mountWithVuetify,
  typeInto,
} from '../test/helpers';
import PagesTab from './PagesTab.vue';

const setting = (key: string, type: string, more: object = {}) => ({
  key,
  type,
  label: key,
  ...more,
});
const widget = (
  id: string,
  name: string,
  sizes: string[],
  ...settings: any
) => ({
  id,
  name,
  description: `Shows ${name}`,
  sizes,
  settings,
});
const all = ['strip', 'overlay', 'panel', 'card'];
const answer = {
  widgets: [
    widget('core/date', 'Date', all, setting('format', 'date_format')),
    widget('core/weather', 'Weather', all, setting('place', 'place')),
    widget(
      'core/value',
      'Value',
      ['card'],
      setting('entity', 'ha_entity', { required: true, domain: ['sensor'] }),
      setting('hours', 'number', { min: 1, max: 9, default: 5 }),
      setting('calendar', 'calendar'),
      setting('mood', 'choice', { options: ['calm', 'loud'] }),
      setting('big', 'switch')
    ),
  ],
  layouts: [
    {
      id: 'dashboard',
      photo: false,
      zones: ['start', 'end', 'cards'],
      sizes: { start: 'strip', end: 'strip', cards: 'card' },
    },
    {
      id: 'photo_overlay',
      photo: true,
      zones: ['start', 'end'],
      sizes: { start: 'overlay', end: 'overlay' },
    },
  ],
};
const morning: FramePage = {
  id: 3,
  name: 'Morning',
  layout: 'dashboard',
  items: [
    { zone: 'start', widget: 'core/date', size: '', settings: {} },
    {
      zone: 'cards',
      widget: 'core/value',
      size: 'wide',
      settings: { entity: 'sensor.gone' },
    },
  ],
};
const evening = { ...morning, id: 4, name: 'Evening', layout: 'photo_overlay' };
const frame = { id: 1, name: 'Hall', width: 800, height: 480 } as any;

let wrapper: ReturnType<typeof mountWithVuetify>;
let backend: ReturnType<typeof fakeBackend>;
const { snackbar } = useSnackbar();
const confirm = vi.fn();
const askPassword = vi.fn();

beforeEach(() => {
  snackbar.message = '';
  confirm.mockReset().mockResolvedValue(true);
  askPassword.mockReset().mockResolvedValue(false);
  vi.spyOn(console, 'error').mockImplementation(() => {});
});
afterEach(() => {
  wrapper?.unmount();
  backend?.restore();
});

async function mountTab(over: Record<string, any> = {}, props: object = {}) {
  backend = fakeBackend({
    'GET widgets': { data: answer },
    'GET home-assistant/entities': {
      data: {
        connected: true,
        entities: [{ id: 'sensor.a', name: 'Living room' }],
      },
    },
    'POST layout-preview': { data: { html: '', width: 800, height: 480 } },
    ...over,
  });
  const pinia = freshPinia();
  useConnectionsStore().connections = [
    { id: 8, source: 'google_calendar', name: 'Me', connected: true } as any,
  ];
  wrapper = mountWithVuetify(PagesTab, {
    pinia,
    props: {
      pages: [morning, evening],
      device: frame,
      settings: { width: 800, height: 480, orientation: 'landscape' } as any,
      frames: [frame, { ...frame, id: 2, name: 'Study' }],
      confirm,
      askPassword,
      'onUpdate:pages': (pages: FramePage[]) => wrapper.setProps({ pages }),
      ...props,
    },
  });
  await flushPromises();
}
const titled = (title: string) =>
  document.querySelector<HTMLElement>(`button[title="${title}"]`)!;
const editor = '.page-editor';
const zone = (title: string) =>
  [...document.querySelectorAll<HTMLElement>('.zone')].find((z) =>
    z.textContent!.includes(title)
  )!;
const pick = async (text: string) => {
  const items = [
    ...document.querySelectorAll<HTMLElement>('.v-overlay .v-list-item'),
  ];
  await click(items.filter((i) => i.textContent!.includes(text)).at(-1)!);
  await flushPromises();
};
const addTo = async (title: string, name: string) => {
  await click(zone(title).querySelector('button')!);
  await flushPromises();
  await pick(name);
};
const form = () => wrapper.findComponent({ name: 'WidgetForm' });

describe('PagesTab', () => {
  it('lists the pages, and has one without a photo shown on the frame', async () => {
    await mountTab({ 'POST devices/1/push': { data: {} } });
    expect(bodyText()).toContain('Dashboard: Date, Value');
    expect(bodyText()).toContain('Overlay: Date, Value');
    // Only the one that needs no photo
    const show = [...document.querySelectorAll('button')].filter(
      (b) => b.textContent!.trim() === 'Show on frame'
    );
    expect(show).toHaveLength(1);
    await click(show[0]);
    await flushPromises();
    expect(backend.calls('POST devices/1/push')[0].body).toEqual({
      page_id: 3,
    });
    expect(snackbar.message).toBe('The frame shows the page.');
  });

  it('asks for the password the frame wants, then shows the page', async () => {
    let refused = true;
    await mountTab({
      'POST devices/1/push': () =>
        refused
          ? { status: 409, data: { code: 'frame_auth_required', error: 'no' } }
          : { data: {} },
    });
    askPassword.mockImplementation(async () => {
      refused = false;
      return true;
    });
    await click(findButton('Show on frame'));
    await flushPromises();
    expect(askPassword).toHaveBeenCalledTimes(1);
    expect(snackbar.message).toBe('The frame shows the page.');
  });

  it('copies a page to another frame', async () => {
    await mountTab({ 'POST devices/2/pages': { data: morning } });
    await click(titled('Copy Morning to another frame'));
    await flushPromises();
    await pick('Study');
    const { id: _, ...page } = morning;
    expect(backend.calls('POST devices/2/pages')[0].body).toEqual(page);
    expect(snackbar.message).toBe('Copied to Study.');
  });

  it('deletes a page only when that is confirmed', async () => {
    await mountTab({ 'DELETE devices/1/pages/3': { data: {} } });
    confirm.mockResolvedValueOnce(false);
    await click(titled('Delete Morning'));
    await flushPromises();
    expect(backend.calls('DELETE devices/1/pages/3')).toHaveLength(0);
    await click(titled('Delete Morning'));
    await flushPromises();
    expect(backend.calls('DELETE devices/1/pages/3')).toHaveLength(1);
    expect(wrapper.emitted('deleted')).toEqual([[3]]);
    expect(bodyText()).not.toContain('Morning');
  });

  it('says when the pages could not be loaded, and tries again', async () => {
    await mountTab({}, { pages: null });
    expect(bodyText()).toContain("Couldn't load the pages");
    await click(findButton('Try again'));
    expect(wrapper.emitted('reload')).toHaveLength(1);
  });
});

describe('PageEditor', () => {
  it('starts a page with the date, and the weather where the frame has it', async () => {
    await mountTab(
      {
        'POST devices/1/pages': (req: any) => ({
          data: { id: 9, ...req.body },
        }),
      },
      { device: { ...frame, weather_lat: 25, weather_lon: 121 } }
    );
    await click(findButton('Add page'));
    await click(findButton('Save page', editor));
    expect(bodyText()).toContain('Give the page a name');
    expect(backend.calls('POST devices/1/pages')).toHaveLength(0);
    await typeInto(inputByLabel('Name'), ' Noon ');
    await click(findButton('Save page', editor));
    await flushPromises();
    expect(backend.calls('POST devices/1/pages')[0].body).toEqual({
      name: 'Noon',
      layout: 'dashboard',
      items: [
        { zone: 'start', widget: 'core/date', size: '', settings: {} },
        {
          zone: 'end',
          widget: 'core/weather',
          size: '',
          settings: { place: { lat: 25, lon: 121 } },
        },
      ],
    });
    expect(bodyText()).toContain('Noon');
  });

  it('customizes the standard page, which the frame then shows', async () => {
    await mountTab(
      {
        'POST devices/1/pages': (req: any) => ({
          data: { id: 9, ...req.body },
        }),
      },
      { device: { ...frame, show_date: true }, modelValue: null }
    );
    await click(findButton('Customize'));
    await click(findButton('Save page', editor));
    await flushPromises();
    expect(backend.calls('POST devices/1/pages')[0].body).toMatchObject({
      name: 'Photo',
      layout: 'photo_overlay',
      items: [{ zone: 'start', widget: 'core/date' }],
    });
    expect(wrapper.emitted('update:modelValue')).toEqual([[9]]);
    expect(bodyText()).toContain('Press Save below');
    // Not so a page added next to it
    await click(findButton('Add page'));
    await typeInto(inputByLabel('Name'), 'Noon');
    await click(findButton('Save page', editor));
    await flushPromises();
    expect(wrapper.emitted('update:modelValue')).toHaveLength(1);
  });

  it('adds a widget with its defaults, and saves it once it has what it needs', async () => {
    await mountTab({
      'PUT devices/1/pages/3': (req: any) => ({ data: { id: 3, ...req.body } }),
    });
    await click(titled('Edit Morning'));
    await addTo('Cards', 'Value');
    await click(findButton('Save page', editor));
    await flushPromises();
    expect(bodyText()).toContain('Not finished: Value');
    expect(bodyText()).toContain('Needed for this widget');
    expect(backend.calls('PUT devices/1/pages/3')).toHaveLength(0);
    const settings = form().props('modelValue');
    expect(settings).toEqual({ hours: 5 });
    form().vm.$emit('update:modelValue', { ...settings, entity: 'sensor.a' });
    await nextTick();
    await click(findButton('Save page', editor));
    await flushPromises();
    const { items } = backend.calls('PUT devices/1/pages/3')[0].body;
    expect(items.slice(0, 2)).toEqual(morning.items);
    expect(items[2]).toEqual({
      zone: 'cards',
      widget: 'core/value',
      size: '',
      settings: { hours: 5, entity: 'sensor.a' },
    });
  });

  it('opens a page with a widget that has no settings', async () => {
    const [date] = morning.items;
    const { settings: _, ...bare } = date;
    await mountTab({}, { pages: [{ ...morning, items: [bare] }] });
    await click(titled('Edit Morning'));
    expect(zone('Heading, left').textContent).toContain('Date');
  });

  it('loses nothing going through the layouts', async () => {
    await mountTab();
    await click(titled('Edit Morning'));
    const layout = (name: string) =>
      click(
        [...document.querySelectorAll<HTMLElement>('.layout')].find((l) =>
          l.textContent!.includes(name)
        )!
      );
    await layout('Overlay');
    expect(bodyText()).toContain('This layout has no place for Value');
    expect(bodyText()).toContain('Bottom left');
    await layout('Dashboard');
    expect(bodyText()).not.toContain('This layout has no place');
    expect(zone('Cards').textContent).toContain('Value');
  });

  it('keeps the page open with what the server says against it', async () => {
    await mountTab({
      'PUT devices/1/pages/3': {
        status: 400,
        data: { error: 'invalid page: enter a name' },
      },
    });
    await click(titled('Edit Morning'));
    await click(findButton('Save page', editor));
    await flushPromises();
    expect(bodyText()).toContain('invalid page: enter a name');
    expect(wrapper.emitted('update:pages')).toBeUndefined();
  });
});
