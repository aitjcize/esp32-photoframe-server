import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import PhotosTab from './PhotosTab.vue';
import { useAuthStore } from '../stores/auth';
import { useConnectionsStore } from '../stores/connections';
import {
  bodyText,
  click,
  fakeBackend,
  findButton,
  flushPromises,
  freshPinia,
  mountWithVuetify,
} from '../test/helpers';

let wrapper: ReturnType<typeof mountWithVuetify>;
let backend: ReturnType<typeof fakeBackend>;
beforeEach(() => {
  vi.spyOn(console, 'error').mockImplementation(() => {});
});
afterEach(() => {
  wrapper?.unmount();
  backend?.restore();
});

const conn = (id: number, source: string, name: string, connected = true) => ({
  id,
  source,
  name,
  connected,
  enabled: true,
  config: {},
  created_at: '',
});

// What each source has, by its query
let has: Record<string, number>;

async function mountTab(props: Record<string, any> = {}, connections: any[]) {
  backend = fakeBackend({
    'GET gallery/photos': (req) => {
      const key = req.query.connection_id || req.query.source;
      if (!(key in has)) return { status: 500, data: {} };
      const photos = [{ id: 1, thumbnail_url: `api/gallery/thumbnail/${key}` }];
      return { data: { photos: has[key] ? photos : null, total: has[key] } };
    },
  });
  const pinia = freshPinia();
  useAuthStore().setToken('tok');
  Object.assign(useConnectionsStore(), { loaded: true, connections });
  wrapper = mountWithVuetify(PhotosTab, {
    pinia,
    props: { modelValue: '', active: true, ...props },
    slots: { default: '<p class="open-source">its photos</p>' },
  });
  await flushPromises();
}
const box = (key: string) =>
  document.querySelector<HTMLElement>(`[data-source="${key}"]`)!;
// Its name and what is said about it
const text = (key: string) =>
  Array.from(box(key).children)
    .slice(1)
    .map((c) => c.textContent!.trim())
    .join(' ')
    .trim();

describe('PhotosTab', () => {
  beforeEach(() => (has = { gallery: 1, 3: 12, 4: 0 }));

  it('shows every photo source as a box with its first photo, by kind', async () => {
    await mountTab({}, [
      conn(3, 'immich', 'Home'),
      conn(4, 'pexels', 'Pexels', false),
      conn(5, 'google_calendar', 'Cal'),
      conn(6, 'immich', 'Work'),
    ]);
    expect(
      Array.from(document.querySelectorAll('.box')).map((b) =>
        b.getAttribute('data-source')
      )
    ).toEqual(['gallery', 'conn:3', 'conn:6', 'conn:4']);
    // Only the kinds there are
    expect(
      Array.from(document.querySelectorAll('.kind')).map((k) => [
        k.querySelector('h3')!.textContent!.trim(),
        k.querySelectorAll('.box').length,
      ])
    ).toEqual([
      ['Built-in', 1],
      ['Immich', 2],
      ['Pexels', 1],
    ]);
    expect(text('gallery')).toBe('Gallery 1 photo');
    expect(text('conn:3')).toBe('Home 12 photos');
    expect(text('conn:4')).toBe('Pexels Not connected, no photos yet');
    // Its photos could not be read: no count is claimed
    expect(text('conn:6')).toBe('Work');
    expect(box('conn:3').querySelector('img')!.getAttribute('src')).toBe(
      'api/gallery/thumbnail/3?token=tok'
    );
    expect(box('conn:4').querySelector('img')).toBeNull();
    expect(document.querySelector('.open-source')).toBeNull();
    expect(bodyText()).not.toContain('No photo sources connected yet');

    await click(box('conn:3'));
    expect(wrapper.emitted('update:modelValue')).toEqual([['conn:3']]);
  });

  it('marks the open source among the others', async () => {
    await mountTab({ modelValue: 'conn:3' }, [conn(3, 'immich', 'Home')]);
    expect(box('conn:3')).toBeNull();
    expect(document.querySelector('.open-source')).not.toBeNull();
    const chips = Array.from(document.querySelectorAll<HTMLElement>('.v-chip'));
    expect(chips.map((c) => c.textContent?.trim())).toEqual([
      'Gallery',
      'Home',
    ]);
    expect(chips.map((c) => c.getAttribute('aria-current'))).toEqual([
      null,
      'true',
    ]);
    // Nothing is counted for boxes that aren't shown
    expect(backend.calls('GET gallery/photos')).toHaveLength(0);
    await click(chips[0]);
    await click(findButton('All sources'));
    expect(wrapper.emitted('update:modelValue')).toEqual([['gallery'], ['']]);
  });

  it('looks again when the boxes come back into view', async () => {
    await mountTab({}, []);
    expect(bodyText()).toContain('No photo sources connected yet');
    has.gallery = 2;
    await wrapper.setProps({ active: false });
    await flushPromises();
    expect(text('gallery')).toBe('Gallery 1 photo');
    await wrapper.setProps({ active: true });
    await flushPromises();
    expect(text('gallery')).toBe('Gallery 2 photos');

    has.gallery = 0;
    await wrapper.setProps({ modelValue: 'gallery' });
    await wrapper.setProps({ modelValue: '' });
    await flushPromises();
    expect(text('gallery')).toBe('Gallery No photos yet');
    await click(findButton('Add source'));
    expect(wrapper.emitted('add')).toHaveLength(1);
  });
});
