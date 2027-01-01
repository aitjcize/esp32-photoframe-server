<template>
  <div>
    <p class="text-body-2 mb-4">
      <template v-if="store.settings.home_assistant_app">
        Connected, because this server runs in Home Assistant. Your pages can
        show its charts, values, calendars, to-do lists and cameras.
      </template>
      <template v-else>
        Your pages can show charts, values, calendars, to-do lists and cameras
        of Home Assistant. Create a long-lived access token under your profile
        there, in the <b>Security</b> tab, and enter it with the address you
        open Home Assistant at.
      </template>
    </p>
    <p class="text-body-2 mb-4">
      With the
      <a
        href="https://github.com/aitjcize/ha-esp32-photoframe"
        target="_blank"
        rel="noopener"
        class="text-primary"
        >ESP32 PhotoFrame integration</a
      >
      in Home Assistant you can also control your frames there, and this server
      wakes sleeping ones through Home Assistant's Bluetooth adapters and
      proxies.
      <a
        href="https://github.com/aitjcize/esp32-photoframe-server/blob/main/docs/HOME_ASSISTANT.md"
        target="_blank"
        rel="noopener"
        class="text-primary"
        >How to set it up</a
      >
    </p>

    <template v-if="!store.settings.home_assistant_app">
      <v-text-field
        v-model="url"
        label="Home Assistant address"
        placeholder="http://homeassistant.local:8123"
        variant="outlined"
        density="compact"
        class="mb-2"
      ></v-text-field>

      <v-text-field
        v-model="token"
        label="Access token"
        type="password"
        autocomplete="off"
        variant="outlined"
        density="compact"
        :placeholder="stored ? '(unchanged)' : undefined"
        :persistent-placeholder="stored"
        :append-inner-icon="stored ? 'mdi-delete-outline' : undefined"
        @click:append-inner="removeToken"
        class="mb-4"
      ></v-text-field>
    </template>

    <v-btn color="grey-darken-1" class="mb-2" :loading="busy" @click="save">{{
      store.settings.home_assistant_app ? 'Check connection' : 'Save and check'
    }}</v-btn>
    <ConfirmDialog ref="confirmDialog" />
  </div>
</template>

<script setup lang="ts">
// Connects the server to Home Assistant. Saved on its own: other fields save
// the whole form while they are typed in, and a half-typed address would drop
// the stored token.
import { computed, ref, watch } from 'vue';
import { checkHomeAssistant } from '../api';
import { useSnackbar } from '../composables/useSnackbar';
import { usePagesStore } from '../stores/pages';
import { useSettingsStore } from '../stores/settings';
import { getApiError } from '../utils/errors';
import ConfirmDialog from './ConfirmDialog.vue';

const emit = defineEmits<{ connected: [] }>();
const store = useSettingsStore();
const pages = usePagesStore();
const { showMessage } = useSnackbar();
const confirmDialog = ref<InstanceType<typeof ConfirmDialog>>();

const url = ref('');
const token = ref('');
const busy = ref(false);
const stored = computed(() => !!store.settings.has_home_assistant_token);
watch(
  () => store.settings.home_assistant_url,
  (v) => {
    url.value = v || '';
  },
  { immediate: true }
);

// Those of Home Assistant come and go with it
const offerWidgets = () =>
  pages.loadWidgets().catch((e) => console.error('Failed to load widgets', e));

const save = async () => {
  busy.value = true;
  try {
    if (!store.settings.home_assistant_app) {
      url.value = url.value.trim();
      const entered = token.value.trim();
      // The server drops a token entered for another address
      const moved = url.value !== (store.settings.home_assistant_url || '');
      await store.saveSettings(
        { home_assistant_url: url.value, home_assistant_token: entered },
        moved && !entered ? ['home_assistant_token'] : []
      );
      token.value = '';
      await offerWidgets();
      if (!url.value) {
        showMessage('Home Assistant is not used');
        return;
      }
    }
    await checkHomeAssistant();
    showMessage('Connected: pages can show it, and it can wake frames');
    emit('connected');
  } catch (e: any) {
    // Without its integration it only can't wake frames
    const connected = !!e.response?.data?.connected;
    showMessage(getApiError(e), !connected);
    if (connected) emit('connected');
  } finally {
    busy.value = false;
  }
};

const removeToken = async () => {
  if (!(await confirmDialog.value!.open('Remove the stored token?'))) return;
  try {
    await store.saveSettings({}, ['home_assistant_token']);
    await offerWidgets();
    showMessage('Token removed');
  } catch (e) {
    showMessage(getApiError(e), true);
  }
};
</script>
