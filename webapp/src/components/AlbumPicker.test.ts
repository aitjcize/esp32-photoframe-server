import { describe, it, expect, afterEach } from 'vitest';
import { h } from 'vue';
import AlbumPicker from './AlbumPicker.vue';
import SourcePicker from './SourcePicker.vue';
import { useConnectionsStore } from '../stores/connections';
import {
  bodyText,
  click,
  freshPinia,
  inputByLabel,
  mountWithVuetify,
  typeInto,
} from '../test/helpers';

let wrapper: ReturnType<typeof mountWithVuetify>;
afterEach(() => wrapper?.unmount());

const albums = [
  { id: 1, name: 'Zoo', shared: true },
  { id: 2, name: 'apple' },
  { id: 3, name: 'Beach' },
];

function mountPicker(props: Record<string, any>, slots = {}) {
  wrapper = mountWithVuetify(AlbumPicker, {
    props: {
      albums,
      labelField: 'name',
      ...props,
      'onUpdate:modelValue': (v: any[]) => wrapper.setProps({ modelValue: v }),
    } as any,
    slots,
  });
  return wrapper;
}
const labels = () =>
  Array.from(document.querySelectorAll('.v-list-item label')).map((l) =>
    (l.textContent || '').trim()
  );
const lastEmit = () => {
  const e = wrapper.emitted('update:modelValue') || [];
  return e[e.length - 1]?.[0];
};

describe('AlbumPicker', () => {
  it('lists ticked albums first, then alphabetically', () => {
    mountPicker({ modelValue: [3] });
    expect(labels()).toEqual(['Beach', 'apple', 'Zoo']);
    expect(inputByLabel('Beach').checked).toBe(true);
  });

  it('filters by the search box', async () => {
    mountPicker({ modelValue: [] });
    const search = document.querySelector(
      'input[placeholder="Search albums…"]'
    ) as HTMLInputElement;
    await typeInto(search, 'ZO');
    expect(labels()).toEqual(['Zoo']);
  });

  it('ticking and unticking emits the new selection', async () => {
    mountPicker({ modelValue: [2] });
    await click(inputByLabel('Zoo'));
    expect(lastEmit()).toEqual([2, 1]);
    await click(inputByLabel('apple'));
    expect(lastEmit()).toEqual([1]);
  });

  it('stringifies ids for sources that store them as strings', async () => {
    mountPicker({ modelValue: ['3'], stringify: true });
    expect(inputByLabel('Beach').checked).toBe(true);
    await click(inputByLabel('Zoo'));
    expect(lastEmit()).toEqual(['3', '1']);
  });

  it('"All" is ticked with nothing listed picked, and ticking it keeps unlisted picks', async () => {
    mountPicker({ modelValue: [99], allLabel: 'All photos' });
    expect(inputByLabel('All photos').checked).toBe(true);
    await click(inputByLabel('Beach'));
    expect(lastEmit()).toEqual([99, 3]);
    expect(inputByLabel('All photos').checked).toBe(false);
    await click(inputByLabel('All photos'));
    expect(lastEmit()).toEqual([99]);
  });

  it('marks albums with the badge field and shows the empty text', () => {
    mountPicker({
      modelValue: [],
      badgeField: 'shared',
      badgeText: 'Shared with me',
    });
    expect(document.querySelectorAll('.v-chip')).toHaveLength(1);
    expect(bodyText()).toContain('Shared with me');
    wrapper.unmount();
    mountPicker({ modelValue: [], albums: [], emptyText: 'Nothing here' });
    expect(bodyText()).toContain('Nothing here');
  });

  it('renders the prepend slot above the albums', () => {
    mountPicker(
      { modelValue: [] },
      { prepend: () => h('div', { class: 'extra' }, 'Favorites') }
    );
    expect(document.querySelector('.extra')?.textContent).toBe('Favorites');
  });
});

describe('SourcePicker', () => {
  const conn = (
    id: number,
    source: string,
    name: string,
    connected = true
  ) => ({
    id,
    source,
    name,
    connected,
    enabled: true,
    config: source === 'immich' ? { url: 'http://immich' } : {},
    created_at: '',
  });
  const items = () =>
    (wrapper.findComponent({ name: 'VSelect' }).props('items') as any[]).map(
      (i) => i.type || i.value
    );

  it('lists the built-ins and a hint until a connection exists', () => {
    const pinia = freshPinia();
    useConnectionsStore().loaded = true;
    wrapper = mountWithVuetify(SourcePicker, {
      pinia,
      props: { modelValue: 'gallery' },
    });
    expect(items()).toEqual([
      'subheader',
      'gallery',
      'url',
      'ai_generation',
      'divider',
      'subheader',
      'none',
    ]);
  });

  it('groups the connections by provider, flagging the disconnected ones', () => {
    const pinia = freshPinia();
    const store = useConnectionsStore();
    store.loaded = true;
    store.connections = [
      conn(1, 'immich', 'Home'),
      conn(2, 'pexels', 'Stock', false),
      conn(3, 'google_calendar', 'Cal'),
    ];
    wrapper = mountWithVuetify(SourcePicker, {
      pinia,
      props: { modelValue: 'conn:1' },
    });
    const all = wrapper
      .findComponent({ name: 'VSelect' })
      .props('items') as any[];
    expect(items()).toEqual([
      'subheader',
      'gallery',
      'url',
      'ai_generation',
      'divider',
      'subheader',
      'conn:1',
      'divider',
      'subheader',
      'conn:2',
    ]);
    expect(all.find((i) => i.value === 'conn:1')).toMatchObject({
      subtitle: 'http://immich',
      group: 'Immich',
      notConnected: false,
    });
    expect(all.find((i) => i.value === 'conn:2').notConnected).toBe(true);
    // The selected connection shows with its provider.
    expect(bodyText()).toContain('Home');
  });

  it('asks to add a source from the + button', async () => {
    wrapper = mountWithVuetify(SourcePicker, {
      props: { modelValue: 'gallery' },
    });
    await click(document.querySelector('button[title="Add a photo source"]')!);
    expect(wrapper.emitted('add')).toHaveLength(1);
  });
});
