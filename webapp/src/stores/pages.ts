import { defineStore } from 'pinia';
import {
  getPages,
  getWidgets,
  type Page,
  type PageLayout,
  type Widget,
} from '../api';

// The pages frames can show, and what can be put on them.
export const usePagesStore = defineStore('pages', {
  state: () => ({
    pages: [] as Page[],
    widgets: [] as Widget[],
    layouts: [] as PageLayout[],
    loaded: false,
    // The last load, which leaves what an earlier one got
    failed: false,
  }),
  getters: {
    byId: (state) => (id?: number | null) =>
      state.pages.find((page) => page.id === id),
  },
  actions: {
    async fetch() {
      try {
        const [pages, known] = await Promise.all([
          getPages(),
          this.widgets.length ? undefined : getWidgets(),
        ]);
        this.pages = pages;
        if (known) {
          this.widgets = known.widgets;
          this.layouts = known.layouts;
        }
        this.loaded = true;
        this.failed = false;
      } catch (e) {
        console.error('Failed to load the pages', e);
        this.failed = true;
      }
    },
  },
});
