import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { nextTick } from 'vue';
import type { Page } from '../api';
import { useSnackbar } from '../composables/useSnackbar';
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
      setting('entity', 'ha_entity', { required: true }),
      setting('unit', 'choice', { required: true, options: ['C', 'F'] }),
      setting('hours', 'number', { min: 1, max: 9, default: 5 })
    ),
    widget('core/photo', 'Photo', ['photo', 'card'], {
      ...setting('photos', 'photos', { required: true }),
    }),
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
      zones: ['photo', 'start', 'end'],
      sizes: { photo: 'photo', start: 'overlay', end: 'overlay' },
      settings: [
        {
          key: 'backdrop',
          type: 'choice',
          label: 'Backdrop',
          options: ['None', 'Medium', 'Strong'],
          default: 'Medium',
        },
      ],
    },
    {
      id: 'html',
      photo: false,
      zones: ['cards', 'overlay'],
      sizes: { cards: 'card', overlay: 'overlay' },
    },
  ],
};
const date = {
  id: 'a',
  zone: 'start',
  widget: 'core/date',
  size: '',
  settings: {},
};
const value = {
  id: 'b',
  zone: 'cards',
  widget: 'core/value',
  size: 'wide',
  settings: { unit: 'C' },
};
const morning: Page = {
  id: 3,
  name: 'Morning',
  layout: 'dashboard',
  items: [date, value],
  devices: [{ id: 1, name: 'Hall' }],
};
const evening: Page = { ...morning, id: 4, name: 'Evening', devices: [] };
const hall = {
  id: 1,
  name: 'Hall',
  width: 800,
  height: 480,
  page_setups: [{ schedule_id: '', page_id: 3, spots: {} }],
} as any;
const study = { ...hall, id: 2, name: 'Study', page_setups: null };

let wrapper: ReturnType<typeof mountWithVuetify>;
let backend: ReturnType<typeof fakeBackend>;
const { snackbar } = useSnackbar();
const confirm = vi.fn();
const inform = vi.fn();
const askPassword = vi.fn();

beforeEach(() => {
  snackbar.message = '';
  confirm.mockReset().mockResolvedValue(true);
  inform.mockReset().mockResolvedValue(undefined);
  askPassword.mockReset().mockResolvedValue(false);
  vi.spyOn(console, 'error').mockImplementation(() => {});
});
afterEach(() => {
  wrapper?.unmount();
  backend?.restore();
});

async function mountTab(over: Record<string, any> = {}, props: object = {}) {
  backend = fakeBackend({
    'GET pages': { data: [morning, evening] },
    'GET widgets': { data: answer },
    'POST layout-preview': {
      data: { image: '', width: 800, height: 480, boxes: [], old: false },
    },
    ...over,
  });
  wrapper = mountWithVuetify(PagesTab, {
    pinia: freshPinia(),
    props: {
      active: true,
      devices: [hall, study],
      confirm,
      inform,
      askPassword,
      ...props,
    },
  });
  await flushPromises();
}
const labelled = (label: string) =>
  document.querySelector<HTMLElement>(`button[aria-label="${label}"]`)!;
const editor = '.page-editor';
const inMenu = () => [
  ...document.querySelectorAll<HTMLElement>('.v-overlay--active .v-list-item'),
];
// The menu opened last is the last one
const pick = async (text: string) => {
  // A menu can take a moment to open on a busy machine
  const item = await vi.waitFor(() => {
    const found = inMenu().filter((i) => i.textContent!.includes(text));
    expect(found).not.toHaveLength(0);
    return found.at(-1)!;
  });
  await click(item);
  await flushPromises();
};
const more = async (name: string) => {
  // Or else this closes the menu that is still open from before
  await vi.waitFor(() => expect(inMenu()).toHaveLength(0));
  const button = labelled(`More for ${name}`);
  // On a busy machine a click can come while the last menu still closes
  await vi.waitFor(async () => {
    if (button.getAttribute('aria-expanded') !== 'true') await click(button);
    await flushPromises();
    expect(button.getAttribute('aria-expanded')).toBe('true');
  });
};
const start = async (template: string) => {
  await click(findButton('Add page'));
  await flushPromises();
  await click(
    [...document.querySelectorAll<HTMLElement>('.template')].find((t) =>
      t.textContent!.includes(template)
    )!
  );
  await flushPromises();
};
const row = (name: string) =>
  [...document.querySelectorAll<HTMLElement>(`${editor} .item`)].find((i) =>
    i.textContent!.includes(name)
  )!;
const form = () => wrapper.findComponent({ name: 'WidgetForm' });

describe('PagesTab', () => {
  it('lists the pages with the frames that show them', async () => {
    const devices = [
      { id: 1, name: 'Hall', unfinished: true },
      { id: 2, name: 'Study' },
    ];
    await mountTab({
      'GET pages': { data: [{ ...morning, devices }, evening] },
    });
    expect(bodyText()).toContain('On Hall, Study');
    expect(bodyText()).toContain('Not all set up on Hall');
    expect(bodyText()).toContain('Not on a frame yet');
    // Asked again when the tab is opened again
    await wrapper.setProps({ active: false });
    await wrapper.setProps({ active: true });
    await flushPromises();
    expect(backend.calls('GET pages')).toHaveLength(2);
    expect(backend.calls('GET widgets')).toHaveLength(1);
  });

  it('shows a page on a frame that has it set up', async () => {
    await mountTab({ 'POST devices/1/push': { data: {} } });
    await more('Evening');
    expect(bodyText()).not.toContain('Show now on');
    await click(labelled('More for Evening'));
    await more('Morning');
    expect(bodyText()).toContain('Show now on');
    await click(
      inMenu().find((i) => i.textContent!.includes('Hall')) as HTMLElement
    );
    expect(backend.calls('POST devices/1/push')[0].body).toEqual({
      page_id: 3,
    });
    expect(snackbar.message).toBe('Hall shows the page.');
  });

  it('leads to where a frame has what it shows', async () => {
    await mountTab();
    await click(findButton('Hall'));
    expect(wrapper.emitted('openFrame')).toEqual([[1]]);
    // Also for a frame that doesn't have it yet
    await more('Morning');
    expect(bodyText()).toContain('Set up on');
    await pick('Study');
    expect(wrapper.emitted('openFrame')![1]).toEqual([study.id]);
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
    await more('Morning');
    await pick('Hall');
    expect(askPassword).toHaveBeenCalledWith(1);
    expect(snackbar.message).toBe('Hall shows the page.');
  });

  it('makes a copy of a page', async () => {
    await mountTab({ 'POST pages': { data: morning } });
    await more('Morning');
    await pick('Duplicate');
    expect(backend.calls('POST pages')[0].body).toEqual({
      name: 'Morning copy',
      layout: 'dashboard',
      items: morning.items,
    });
    expect(backend.calls('GET pages')).toHaveLength(2);
  });

  it('deletes a page when that is confirmed, and says who still shows it', async () => {
    let inUse = true;
    await mountTab({
      'DELETE pages/3': () =>
        inUse
          ? {
              status: 409,
              data: { code: 'in_use', devices: [{ id: 1, name: 'Hall' }] },
            }
          : { data: {} },
    });
    confirm.mockResolvedValueOnce(false);
    await more('Morning');
    await pick('Delete');
    expect(backend.calls('DELETE pages/3')).toHaveLength(0);
    await more('Morning');
    await pick('Delete');
    await vi.waitFor(() =>
      expect(inform.mock.calls[0]?.[0]).toContain('is used by the frame Hall')
    );
    inUse = false;
    await more('Morning');
    await pick('Delete');
    await vi.waitFor(() => expect(backend.calls('GET pages')).toHaveLength(2));
  });

  it('shows a page without what needs a Home Assistant there is not', async () => {
    const chart = {
      ...answer.widgets[0],
      id: 'core/ha-chart',
      settings: [{ key: 'entity', type: 'ha_entity', label: 'Entity' }],
    };
    const items = [date, { ...date, id: 'z', widget: 'core/ha-chart' }];
    for (const there of [true, false]) {
      await mountTab({
        'GET pages': { data: [{ ...morning, items }] },
        'GET widgets': {
          data: {
            ...answer,
            widgets: [...answer.widgets, chart],
            home_assistant: there,
          },
        },
      });
      const shown = wrapper.findComponent({ name: 'LayoutPreview' });
      expect(shown.props('page').items).toHaveLength(there ? 2 : 1);
      wrapper.unmount();
      backend.restore();
    }
  });

  it('says when the pages could not be loaded, and tries again', async () => {
    await mountTab({ 'GET pages': { status: 500, data: {} } });
    expect(bodyText()).toContain("Couldn't load the pages");
    backend.routes['GET pages'] = { data: [] };
    await click(findButton('Try again'));
    await flushPromises();
    expect(bodyText()).not.toContain("Couldn't load the pages");
    expect(bodyText()).toContain('No pages yet');
  });
});

describe('PageEditor', () => {
  it('starts a page from a template, and wants a name for it', async () => {
    await mountTab({ 'POST pages': { data: morning } });
    await start('Photo with info overlay');
    await click(findButton('Save page', editor));
    expect(bodyText()).toContain('Give the page a name');
    expect(backend.calls('POST pages')).toHaveLength(0);
    await typeInto(inputByLabel('Name'), ' Noon ');
    await click(findButton('Save page', editor));
    await flushPromises();
    const item = (zone: string, id: string) => ({
      zone,
      widget: `core/${id}`,
      size: '',
      settings: {},
    });
    expect(backend.calls('POST pages')[0].body).toEqual({
      name: 'Noon',
      layout: 'photo_overlay',
      items: [
        item('photo', 'photo'),
        item('start', 'date'),
        item('end', 'weather'),
      ],
    });
    expect(backend.calls('GET pages')).toHaveLength(2);
  });

  it('asks for how a widget looks, and leaves the rest to the frames', async () => {
    await mountTab({ 'PUT pages/3': { data: morning } });
    await click(labelled('Edit Morning'));
    await click(findButton('Add widget', editor));
    await flushPromises();
    await pick('Value');
    expect(
      form()
        .props('settings')
        .map((s: any) => s.key)
    ).toEqual(['unit', 'hours']);
    expect(bodyText()).toContain(
      'Chosen on each frame that shows the page: entity.'
    );
    await click(findButton('Save page', editor));
    await flushPromises();
    expect(bodyText()).toContain('Not finished: Value');
    expect(bodyText()).toContain('Needed for this widget');
    expect(backend.calls('PUT pages/3')).toHaveLength(0);
    form().vm.$emit('update:modelValue', { hours: 5, unit: 'F' });
    await nextTick();
    await click(findButton('Short', editor));
    expect(bodyText()).toContain('Two short cards have the space of a small');
    await click(findButton('Tall', editor));
    expect(bodyText()).not.toContain('Two short cards');
    await click(document.querySelector<HTMLElement>('[title="Blue"]')!);
    await click(findButton('Save page', editor));
    await flushPromises();
    const { items } = backend.calls('PUT pages/3')[0].body;
    // Those there were are the same ones, so frames keep what they have there
    expect(items.slice(0, 2)).toEqual(morning.items);
    expect(items[2]).toEqual({
      zone: 'cards',
      widget: 'core/value',
      size: 'tall',
      color: 'blue',
      settings: { hours: 5, unit: 'F' },
    });
  });

  it('gives a card seen on a frame in grays any gray', async () => {
    const page = { ...morning, items: [date, value] };
    await mountTab(
      { 'GET pages': { data: [page] }, 'PUT pages/3': { data: page } },
      { devices: [{ ...hall, display_type: 'gc4' }] }
    );
    await click(labelled('Edit Morning'));
    await click(row('Value'));
    const titled = (title: string) =>
      document.querySelector<HTMLElement>(`[title="${title}"]`);
    expect(titled('Orange')).toBeNull();
    expect(titled('Another color')).toBeNull();
    await click(titled('Gray 22%')!);
    expect(titled('Gray 22%')!.getAttribute('aria-pressed')).toBe('true');
    await click(titled('Another gray')!);
    const slider = wrapper.findComponent({ name: 'VSlider' });
    expect(slider.props('modelValue')).toBe(56);
    slider.vm.$emit('update:modelValue', 200);
    await nextTick();
    expect(titled('Another gray')!.getAttribute('aria-pressed')).toBe('true');
    expect(bodyText()).toContain('from dots of its own');
    slider.vm.$emit('update:modelValue', 0);
    await nextTick();
    expect(titled('Black')!.getAttribute('aria-pressed')).toBe('true');
    expect(bodyText()).not.toContain('from dots of its own');
    slider.vm.$emit('update:modelValue', 200);
    await nextTick();
    await click(findButton('Save page', editor));
    await flushPromises();
    expect(backend.calls('PUT pages/3')[0].body.items[1].color).toBe('#c8c8c8');
  });

  it('gives a card any color', async () => {
    const page = { ...morning, items: [date, value] };
    await mountTab({
      'GET pages': { data: [page] },
      'PUT pages/3': { data: page },
    });
    await click(labelled('Edit Morning'));
    await click(row('Value'));
    const other = document.querySelector<HTMLElement>(
      '[title="Another color"]'
    )!;
    expect(other.getAttribute('aria-pressed')).toBe('false');
    expect(bodyText()).not.toContain('Icon color');
    await click(other);
    const picker = wrapper.findComponent({ name: 'VColorPicker' });
    // As it tells when it opens
    picker.vm.$emit('update:modelValue', picker.props('modelValue'));
    await nextTick();
    expect(other.getAttribute('aria-pressed')).toBe('false');
    picker.vm.$emit('update:modelValue', '#8ECAE6');
    await nextTick();
    expect(other.getAttribute('aria-pressed')).toBe('true');
    expect(bodyText()).toContain('mixes this color');
    await click(findButton('Save page', editor));
    await flushPromises();
    expect(backend.calls('PUT pages/3')[0].body.items[1].color).toBe('#8ecae6');
  });

  it('gives a card colors for its text and what stands out', async () => {
    const page = { ...morning, items: [date, value] };
    await mountTab({
      'GET pages': { data: [page] },
      'PUT pages/3': { data: page },
      'GET widgets': {
        data: {
          ...answer,
          widgets: answer.widgets.map((w) =>
            w.name === 'Value' ? { ...w, accent: 'Icon' } : w
          ),
        },
      },
    });
    await click(labelled('Edit Morning'));
    const group = (name: string) =>
      document.querySelector(`[role="group"][aria-label="${name}"]`);
    await click(row('Value'));
    const swatch = (of: string, title: string) =>
      group(of)!.querySelector<HTMLElement>(`[title="${title}"]`)!;
    const isOn = (of: string, title: string) =>
      swatch(of, title).getAttribute('aria-pressed') === 'true';
    expect(isOn('Text color', 'Automatic')).toBe(true);
    expect(swatch('Text color', 'Automatic').ariaLabel).toBe('Automatic');
    await click(swatch('Text color', 'White'));
    expect(isOn('Text color', 'Automatic')).toBe(false);
    expect(bodyText()).toContain('Hard to read on this card');
    await click(swatch('Card color', 'Black'));
    expect(bodyText()).not.toContain('Hard to read on this card');
    await click(swatch('Icon color', 'Orange'));
    await click(findButton('Save page', editor));
    await flushPromises();
    expect(backend.calls('PUT pages/3')[0].body.items[1]).toMatchObject({
      color: 'black',
      text_color: 'white',
      accent_color: 'orange',
    });
  });

  it('moves and removes a widget', async () => {
    const second = { ...value, id: 'c' };
    const page = { ...morning, items: [date, value, second] };
    await mountTab({
      'GET pages': { data: [page] },
      'PUT pages/3': { data: page },
    });
    await click(labelled('Edit Morning'));
    await click(row('Value'));
    await click(document.querySelector<HTMLElement>('[title="Move back"]')!);
    await click(findButton('All widgets', editor));
    await click(row('Date'));
    await click(findButton('Remove', editor));
    await click(findButton('Save page', editor));
    await flushPromises();
    const { items } = backend.calls('PUT pages/3')[0].body;
    expect(items.map((i: any) => i.id)).toEqual(['c', 'b']);
  });

  it('keeps the page open with what the server says against it', async () => {
    await mountTab({
      'PUT pages/3': {
        status: 400,
        data: { error: 'invalid page: enter a name' },
      },
    });
    await click(labelled('Edit Morning'));
    await click(findButton('Save page', editor));
    await flushPromises();
    expect(bodyText()).toContain('invalid page: enter a name');
    expect(backend.calls('GET pages')).toHaveLength(1);
  });

  const code = () =>
    document.querySelector<HTMLTextAreaElement>(`${editor} textarea.html`)!;

  it('makes a page from HTML, with widgets put in by name', async () => {
    await mountTab({ 'POST pages': { data: morning } });
    await start('Your own HTML');
    expect(code().value).toContain('<placeholder ');
    expect(document.querySelector(`${editor} .layout`)).toBeNull();
    typeInto(code(), '<p>AB</p>');
    await flushPromises();
    code().setSelectionRange(4, 4);
    await click(findButton('Insert'));
    await pick('Value');
    const html = '<p>A<widget type="core/value"></widget>B</p>';
    expect(code().value).toBe(html);
    typeInto(inputByLabel('Name'), 'Mine');
    await flushPromises();
    await click(findButton('Save page'));
    await flushPromises();
    expect(backend.calls('POST pages')[0].body).toEqual({
      name: 'Mine',
      layout: 'html',
      html,
    });
  });

  it('goes on with a page as HTML, and back until that is saved', async () => {
    const html = '<widget id="a" type="core/date"></widget>\n<placeholder/>';
    await mountTab({
      'POST pages/html': { data: { html } },
      'PUT pages/3': { status: 400, data: { error: 'line 2: no' } },
    });
    await click(labelled('Edit Morning'));
    await flushPromises();
    await click(findButton('Edit as HTML'));
    await flushPromises();
    expect(backend.calls('POST pages/html')[0].body).toEqual({
      layout: 'dashboard',
      items: morning.items,
    });
    expect(code().value).toBe(html);
    await click(findButton('Widgets', editor));
    expect(code()).toBeNull();
    expect(row('Date')).toBeTruthy();
    expect(findButton('Add widget')).toBeTruthy();

    // What was written in it stays, with the widgets in that
    await click(findButton('Edit as HTML'));
    await flushPromises();
    typeInto(code(), `<p>Mine</p>${html}`);
    await flushPromises();
    await click(findButton('Widgets', editor));
    expect(code()).toBeNull();
    expect(bodyText()).not.toContain('Add widget');
    expect(row('Any widget')).toBeTruthy();
    await click(findButton('Edit as HTML'));
    expect(backend.calls('POST pages/html')).toHaveLength(2);
    expect(code().value).toBe(`<p>Mine</p>${html}`);
    typeInto(code(), html);
    await flushPromises();
    await click(findButton('Save page'));
    await flushPromises();
    expect(backend.calls('PUT pages/3')[0].body).toEqual({
      name: 'Morning',
      layout: 'html',
      html,
    });
    expect(bodyText()).toContain('line 2: no');
  });

  it('offers what needs Home Assistant only with it', async () => {
    const chart = {
      ...answer.widgets[0],
      id: 'core/ha-chart',
      name: 'Chart',
      description: 'Over time',
      sizes: ['card'],
      settings: [
        { key: 'entity', type: 'ha_entity', label: 'Entity', required: true },
      ],
    };
    let connected = false;
    await mountTab({
      'GET widgets': () => ({
        data: {
          ...answer,
          widgets: [...answer.widgets, chart],
          home_assistant: connected,
        },
      }),
      'POST settings': () => {
        connected = true;
        return { data: {} };
      },
      // Only its integration is missing
      'POST home-assistant/check': {
        status: 502,
        data: { error: 'To also wake frames, install', connected: true },
      },
    });
    await click(labelled('Edit Morning'));
    await flushPromises();
    const rows = () => [
      ...document.querySelectorAll(
        '.v-menu.v-overlay--active .v-list-item-title'
      ),
    ];
    const offered = async () => {
      await vi.waitFor(() => expect(rows()).toHaveLength(0));
      // A dialog that just closed can close the menu again
      await vi.waitFor(async () => {
        const add = findButton('Add widget', editor)!;
        if (add.getAttribute('aria-expanded') !== 'true') await click(add);
        expect(rows()).not.toHaveLength(0);
      });
      return rows().map((i) => i.textContent);
    };
    const before = await offered();
    expect(before).not.toContain('Chart');
    expect(before).toContain('Connect Home Assistant');
    await pick('Connect Home Assistant');
    typeInto(inputByLabel('Home Assistant address'), 'http://ha:8123');
    typeInto(inputByLabel('Access token'), 'tok');
    await flushPromises();
    await click(findButton('Save and check'));
    await flushPromises();
    expect(snackbar.color).toBe('success');
    const after = await offered();
    expect(after).toContain('Chart');
    expect(after).not.toContain('Connect Home Assistant');
  });

  it('rearranges cards by dragging, and says what does not fit', async () => {
    const photo = { ...value, id: 'c', widget: 'core/photo', settings: {} };
    const two = { ...morning, items: [value, photo] };
    await mountTab({ 'GET pages': { data: [two] } });
    await click(labelled('Edit Morning'));
    await flushPromises();
    const cards = () =>
      [
        ...document.querySelectorAll<HTMLElement>(
          `${editor} .item[draggable="true"]`
        ),
      ].map((el) => el.querySelector('.v-list-item-title')!.textContent);
    const before = cards();
    expect(before.length).toBeGreaterThan(1);
    const rows = document.querySelectorAll<HTMLElement>(
      `${editor} .item[draggable="true"]`
    );
    const from = rows[0]!,
      to = rows[before.length - 1]!;
    const fire = (el: HTMLElement, name: string) =>
      el.dispatchEvent(new Event(name, { bubbles: true, cancelable: true }));
    fire(from, 'dragstart');
    expect(fire(from, 'dragover')).toBe(true); // Not on itself
    expect(fire(to, 'dragover')).toBe(false);
    await flushPromises();
    expect(to.className).toContain('target');
    fire(to, 'drop');
    fire(from, 'dragend');
    await flushPromises();
    expect(cards()).toEqual([...before.slice(1), before[0]]);
    expect(document.querySelector(`${editor} .target`)).toBeNull();
    // Nothing is dragged any more: text over a card isn't dropped there
    expect(fire(from, 'dragover')).toBe(true);

    expect(bodyText()).toContain('or drag it to another place');

    const preview = wrapper
      .findAllComponents({ name: 'LayoutPreview' })
      .find((p) => p.element.closest(editor))!;
    preview.vm.$emit('drawn', morning.items, [], [date]);
    await flushPromises();
    expect(bodyText()).toContain("Date doesn't fit here.");
  });

  const ownPage = (html: string) => ({
    ...morning,
    layout: 'html',
    html,
    items: [
      { id: 'top', zone: 'cards', widget: 'core/date', settings: {} },
      { id: 'low', zone: 'cards', widget: 'core/date', settings: {} },
      { ...date, id: 'side', widget: '', open: true, label: 'Side' },
    ],
  });
  const ownHtml = `<setting id="look" type="choice" label="Look" options="Light, Dark"></setting>
<h1>Hi</h1>
<widget id="top" type="core/date"></widget>
<widget id="low" type="core/date" format="2006"></widget>
<placeholder id="side" label="Side"></placeholder>`;
  const field = (label: string) =>
    wrapper
      .findAllComponents({ name: 'VSelect' })
      .find((f) => f.props('label') === label)!;
  const preview = () =>
    wrapper
      .findAllComponents({ name: 'LayoutPreview' })
      .find((p) => p.element.closest(editor))!;

  it('has a list of the widgets in HTML, and changes only their tags', async () => {
    await mountTab({
      'GET pages': { data: [ownPage(ownHtml)] },
      'PUT pages/3': { data: morning },
    });
    await click(labelled('Edit Morning'));
    await flushPromises();
    expect(code()).toBeNull();
    const rows = () =>
      [...document.querySelectorAll(`${editor} .item`)].map((i) =>
        i.textContent!.trim()
      );
    // Two of the same are told apart
    expect(rows()).toEqual(['Datetop', 'Datelow', 'Side']);
    expect(bodyText()).toContain('Click a widget to change it');
    expect(bodyText()).not.toContain('drag it');
    await field('Look').setValue('Dark');

    await click(row('low'));
    expect(bodyText()).not.toContain('Card size');
    expect(bodyText()).toContain('What is behind it on the page shows through');
    await click(document.querySelector<HTMLElement>('[title="Blue"]')!);
    await field('Text size').setValue(1.5);
    form().vm.$emit('update:modelValue', { format: '01' });
    await flushPromises();
    await click(findButton('All widgets'));

    await click(row('Side'));
    typeInto(inputByLabel('Name'), 'On the side');
    await flushPromises();
    expect(
      field('Starts with')
        .props('items')
        .map((i: any) => i.title)
    ).toEqual(['Nothing', 'Date', 'Weather', 'Value', 'Photo']);
    await field('Starts with').setValue('core/weather');
    await flushPromises();
    await click(findButton('All widgets'));
    expect(row('On the side').textContent).toContain('Starts with Weather');

    await click(findButton('Save page'));
    await flushPromises();
    expect(backend.calls('PUT pages/3')[0].body).toEqual({
      name: 'Morning',
      layout: 'html',
      html: ownHtml
        .replace('Dark"', 'Dark" default="Dark"')
        .replace('"2006"', '"01" color="blue" scale="1.5"')
        .replace('"Side"', '"On the side" type="core/weather"'),
    });
  });

  it('goes by the settings in the HTML once a page is that', async () => {
    const over = {
      ...morning,
      layout: 'photo_overlay',
      items: [],
      settings: { backdrop: 'Strong' },
    };
    const html =
      '<setting id="backdrop" type="choice" label="Backdrop" options="None, Strong" default="Strong"></setting>';
    await mountTab({
      'GET pages': { data: [over] },
      'POST pages/html': { data: { html } },
    });
    await click(labelled('Edit Morning'));
    await flushPromises();
    await click(findButton('Edit as HTML'));
    await flushPromises();
    typeInto(code(), `${html}<p></p>`);
    await flushPromises();
    await click(findButton('Widgets', editor));
    await field('Backdrop').setValue('None');
    await flushPromises();
    expect(field('Backdrop').props('modelValue')).toBe('None');
  });

  it('finds the widget of an older preview by its ID', async () => {
    await mountTab({ 'GET pages': { data: [ownPage(ownHtml)] } });
    await click(labelled('Edit Morning'));
    await flushPromises();
    const spotOf = (item: object) =>
      (
        wrapper.findComponent({ name: 'PageEditor' }).vm as any
      ).$.setupState.keyOf(item);
    const { items } = ownPage('');
    preview().vm.$emit('drawn', items, [], []);
    await click(findButton('Edit as HTML'));
    typeInto(code(), `<widget id="new" type="core/value"></widget>${ownHtml}`);
    await flushPromises();
    expect(items.map(spotOf)).toEqual([2, 3, 4]);
    // The server names those without an ID, and one can be gone
    typeInto(code(), '<widget type="core/date"></widget>');
    await flushPromises();
    expect(items.map(spotOf)).toEqual([1, 0, 0]);
    // A page that was none before has keys of its own
    expect(spotOf({ ...items[1], key: 1 })).toBe(0);
  });

  it('leads from a widget to its place in the HTML, and back', async () => {
    const wide = vi
      .spyOn(HTMLElement.prototype, 'clientWidth', 'get')
      .mockReturnValue(400);
    const box = { x: 0, y: 0, width: 9, height: 9, text: '' };
    await mountTab({
      'GET pages': { data: [ownPage(ownHtml)] },
      'POST layout-preview': {
        data: {
          image: 'eA==',
          width: 800,
          height: 480,
          items: ownPage('').items,
          boxes: [0, 1, 2].map((item) => ({ ...box, item })),
          old: false,
        },
      },
    });
    await click(labelled('Edit Morning'));
    await flushPromises();
    wide.mockRestore();
    // From the preview, which has them as the server read them
    const spots = () => document.querySelectorAll(`${editor} .spot`);
    expect(spots()[2]!.getAttribute('aria-label')).toBe('Edit Side');
    await click(spots()[1] as HTMLElement);
    expect(spots()[1]!.className).toContain('picked');
    expect(form().props('modelValue')).toEqual({ format: '2006' });
    await click(findButton('Show in the HTML'));
    await flushPromises();
    const selected = code().value.slice(
      code().selectionStart,
      code().selectionEnd
    );
    expect(selected).toMatch(/^<widget id="low"/);
    expect(preview().props('typing')).toBe(true);
    await click(findButton('Widgets', editor));
    expect(row('low')).toBeTruthy();
    expect(preview().props('typing')).toBe(false);
  });

  it('leads from what is wrong with the HTML to its line', async () => {
    await mountTab({ 'GET pages': { data: [ownPage(ownHtml)] } });
    await click(labelled('Edit Morning'));
    await flushPromises();
    const wrong = () =>
      document.querySelector<HTMLElement>(`${editor} .stage button.text-error`);
    preview().vm.$emit('problem', 'Line 2: not so');
    await flushPromises();
    // There is no line to go to where the widgets are listed
    expect(wrong()).toBeNull();
    expect(bodyText()).toContain('Line 2: not so');
    await click(findButton('Edit as HTML'));
    await flushPromises();
    await click(wrong()!);
    expect(code().value.slice(code().selectionStart, code().selectionEnd)).toBe(
      ownHtml.split('\n')[1]
    );
    preview().vm.$emit('problem', 'No answer');
    await flushPromises();
    expect(wrong()).toBeNull();
    expect(bodyText()).toContain('No answer');
  });

  it('says what can not be seen on a page of HTML', async () => {
    const own = { ...morning, layout: 'html', html: '<p></p>' };
    await mountTab({ 'GET pages': { data: [own] } });
    await click(labelled('Edit Morning'));
    await flushPromises();
    const preview = wrapper
      .findAllComponents({ name: 'LayoutPreview' })
      .find((p) => p.element.closest(editor))!;
    preview.vm.$emit('drawn', own.items, [date], []);
    await flushPromises();
    expect(bodyText()).toContain('Takes no space here: Date.');
    preview.vm.$emit('drawn', own.items, [], []);
    await flushPromises();
    expect(bodyText()).not.toContain('Takes no space');
  });

  it('copies a page of HTML with it', async () => {
    const own = { ...morning, layout: 'html', html: '<p></p>' };
    await mountTab({
      'GET pages': { data: [own] },
      'POST pages': { data: own },
    });
    await more('Morning');
    await pick('Duplicate');
    expect(backend.calls('POST pages')[0].body.html).toBe('<p></p>');
  });

  it('has the settings of the page as a whole', async () => {
    const over = { ...morning, layout: 'photo_overlay', items: [] };
    await mountTab({
      'GET pages': { data: [{ ...over, settings: { backdrop: 'Strong' } }] },
      'PUT pages/3': { data: over },
      'POST pages': { data: over },
    });
    await click(labelled('Edit Morning'));
    await flushPromises();
    const field = wrapper
      .findAllComponents({ name: 'VSelect' })
      .find((f) => f.props('label') === 'Backdrop')!;
    expect(field.props('modelValue')).toBe('Strong');
    await field.setValue('None');
    await flushPromises();
    await click(findButton('Save page', editor));
    await flushPromises();
    expect(backend.calls('PUT pages/3')[0].body.settings).toEqual({
      backdrop: 'None',
    });
    await more('Morning');
    await pick('Duplicate');
    expect(backend.calls('POST pages')[0].body.settings).toEqual({
      backdrop: 'Strong',
    });
  });
});
