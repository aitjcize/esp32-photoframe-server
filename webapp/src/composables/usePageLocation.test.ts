import { afterEach, describe, expect, it } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { defineComponent, nextTick } from 'vue';
import { pageHash, parsePageHash, usePageLocation } from './usePageLocation';

describe('parsePageHash', () => {
  it('leads to all sources when there is no such one', () => {
    for (const hash of [
      '#photos/unknown',
      '#photos/url',
      '#src=url',
      '#photos/conn:x',
    ]) {
      expect(parsePageHash(hash)).toEqual({ tab: 'photos', source: '' });
    }
  });

  it('reads what pageHash writes', () => {
    for (const [tab, source] of [
      ['frames', ''],
      ['pages', ''],
      ['create', ''],
      ['settings', ''],
      ['photos', ''],
      ['photos', 'gallery'],
      ['photos', 'conn:12'],
    ] as const) {
      expect(parsePageHash(pageHash(tab, source))).toEqual({ tab, source });
    }
    expect(pageHash('frames', 'gallery', 7)).toBe('#frames/7');
    expect(parsePageHash('#frames/7')).toEqual({
      tab: 'frames',
      source: '',
      frame: 7,
    });
  });

  it('starts on the frames for anything else', () => {
    for (const hash of ['', '#', '#nowhere', '#frames/conn:1']) {
      expect(parsePageHash(hash)).toEqual({ tab: 'frames', source: '' });
    }
  });

  it('follows the links of earlier versions', () => {
    const photos = (source: string) => ({ tab: 'photos', source });
    expect(parsePageHash('#src=conn:3')).toEqual(photos('conn:3'));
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

  it('asks before the browser leads out of an open frame', async () => {
    window.history.replaceState({}, '', '/#frames/7');
    let may = false;
    let page!: ReturnType<typeof usePageLocation>;
    const wrapper = mount(
      defineComponent(() => {
        page = usePageLocation(async () => may);
        return () => null;
      })
    );
    const go = async (hash: string) => {
      window.history.replaceState({}, '', `/${hash}`);
      window.dispatchEvent(new HashChangeEvent('hashchange'));
      await flushPromises();
    };
    await go('#frames');
    expect(page.frame.value).toBe(7);
    expect(window.location.hash).toBe('#frames/7');
    // The frame stays open behind another tab
    await go('#pages');
    expect(page.tab.value).toBe('pages');
    await go('#frames/8');
    expect(page.tab.value).toBe('frames');
    expect(page.frame.value).toBe(7);
    may = true;
    await go('#frames/8');
    expect(page.frame.value).toBe(8);
    wrapper.unmount();
  });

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
