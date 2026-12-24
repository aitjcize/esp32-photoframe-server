import { defineStore } from 'pinia';
import { getSettings, updateSettings } from '../api';

// The server never returns these, only has_<key>: whether one is stored.
const SECRET_SETTINGS = [
  'google_client_secret',
  'home_assistant_token',
  'telegram_bot_token',
  'openai_api_key',
  'google_api_key',
];

export const useSettingsStore = defineStore('settings', {
  state: () => ({
    settings: {} as Record<string, any>,
    loading: false,
    error: null as string | null,
  }),
  actions: {
    async fetchSettings() {
      this.loading = true;
      try {
        this.settings = await getSettings();
      } catch (err: any) {
        this.error = err.message;
      } finally {
        this.loading = false;
      }
    },
    async saveSettings(
      newSettings: Record<string, string>,
      clear: string[] = []
    ) {
      // NOTE: deliberately does NOT toggle `loading`. The settings panel is
      // gated on `loading` for the INITIAL fetch only; flipping it on every
      // save (e.g. the debounced album auto-save) would unmount/remount the
      // whole panel and reset the user's scroll position.
      try {
        await updateSettings(newSettings, clear);
        const next = { ...this.settings, ...newSettings };
        for (const key of SECRET_SETTINGS) {
          if (newSettings[key]) next[`has_${key}`] = true;
          if (clear.includes(key)) next[`has_${key}`] = false;
          delete next[key];
        }
        this.settings = next;
      } catch (err: any) {
        this.error = err.message;
        throw err;
      }
    },
  },
});
