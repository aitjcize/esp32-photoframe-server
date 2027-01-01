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
    // Whether the server has one, for the widgets that need it
    homeAssistant: true,
    loaded: false,
    // The last load, which leaves what an earlier one got
    failed: false,
  }),
  getters: {
    byId: (state) => (id?: number | null) =>
      state.pages.find((page) => page.id === id),
  },
  actions: {
    async loadWidgets() {
      const known = await getWidgets();
      this.widgets = known.widgets;
      this.layouts = known.layouts;
      this.homeAssistant = known.home_assistant !== false;
    },
    async fetch() {
      try {
        const [pages] = await Promise.all([
          getPages(),
          this.widgets.length ? undefined : this.loadWidgets(),
        ]);
        this.pages = pages;
        this.loaded = true;
        this.failed = false;
      } catch (e) {
        console.error('Failed to load the pages', e);
        this.failed = true;
      }
    },
  },
});
