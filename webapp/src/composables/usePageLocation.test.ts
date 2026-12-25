import { afterEach, describe, expect, it } from 'vitest';
import { mount } from '@vue/test-utils';
import { defineComponent, nextTick } from 'vue';
import { pageHash, parsePageHash, usePageLocation } from './usePageLocation';

describe('parsePageHash', () => {
  it('leads to all sources when there is no such one', () => {
    for (const hash of ['#photos/unknown', '#src=unknown', '#photos/conn:x']) {
      expect(parsePageHash(hash)).toEqual({ tab: 'photos', source: '' });
    }
  });

  it('reads what pageHash writes', () => {
    for (const [tab, source] of [
      ['frames', ''],
      ['settings', ''],
      ['photos', ''],
      ['photos', 'gallery'],
      ['photos', 'conn:12'],
    ] as const) {
      expect(parsePageHash(pageHash(tab, source))).toEqual({ tab, source });
    }
  });

  it('starts on the frames for anything else', () => {
    for (const hash of ['', '#', '#nowhere', '#frames/conn:1']) {
      expect(parsePageHash(hash)).toEqual({ tab: 'frames', source: '' });
    }
  });

  it('follows the links of earlier versions', () => {
    const photos = (source: string) => ({ tab: 'photos', source });
    expect(parsePageHash('#src=conn:3')).toEqual(photos('conn:3'));
    for (const hash of ['#gtab=url', '#src=url', '#photos/url']) {
      expect(parsePageHash(hash)).toEqual({
        tab: 'settings',
        source: '',
        section: 'urls',
      });
    }
    expect(parsePageHash('#gtab=immich')).toEqual({
      ...photos(''),
      provider: 'immich',
    });
    expect(parsePageHash('#src=ai_generation')).toEqual({
      tab: 'settings',
      source: '',
    });
  });
});

describe('usePageLocation', () => {
  afterEach(() => window.history.replaceState({}, '', '/'));

  const run = () => {
    let page!: ReturnType<typeof usePageLocation>;
    const wrapper = mount(
      defineComponent({
        setup() {
          page = usePageLocation();
          return () => null;
        },
      })
    );
    return { page, wrapper };
  };

  it('keeps the open source in the address, and follows the address', async () => {
    const { page, wrapper } = run();
    expect(window.location.hash).toBe('');
    page.tab.value = 'photos';
    page.source.value = 'conn:3';
    await nextTick();
    expect(window.location.hash).toBe('#photos/conn:3');

    window.history.replaceState({}, '', '#settings');
    window.dispatchEvent(new HashChangeEvent('hashchange'));
    expect(page.tab.value).toBe('settings');
    // Still open there when the user returns to the photos
    expect(page.source.value).toBe('conn:3');

    wrapper.unmount();
    window.history.replaceState({}, '', '#frames');
    window.dispatchEvent(new HashChangeEvent('hashchange'));
    expect(page.tab.value).toBe('settings');
  });
});
