<template>
  <v-dialog v-model="show" max-width="440" :persistent="pushing">
    <v-card>
      <v-card-title>{{
        fixed && device ? `Show on ${device.name}` : 'Show on a frame'
      }}</v-card-title>
      <v-card-text>
        <div v-if="loading" class="d-flex justify-center pa-4">
          <v-progress-circular indeterminate></v-progress-circular>
        </div>
        <div v-else-if="devices.length === 0 && !error">
          No frames yet. Add one in the Frames tab.
        </div>
        <div v-else>
          <PhotoOnFrame
            v-if="device"
            :src="src"
            :device="device"
            :image="image"
          />
          <v-radio-group
            v-if="!fixed"
            v-model="chosen"
            hide-details
            :disabled="pushing"
          >
            <v-radio v-for="dev in devices" :key="dev.id" :value="dev.id">
              <template #label>
                {{ dev.name }} ({{ dev.host }})
                <v-chip
                  v-if="dev.auth_required"
                  size="x-small"
                  color="warning"
                  variant="flat"
                  class="ml-2"
                  prepend-icon="mdi-lock-alert"
                >
                  Password required
                </v-chip>
              </template>
            </v-radio>
          </v-radio-group>

          <v-alert
            v-if="error"
            type="error"
            variant="tonal"
            density="compact"
            class="mt-4"
            :closable="devices.length > 0"
            @click:close="error = ''"
          >
            {{ error }}
          </v-alert>
        </div>
      </v-card-text>
      <v-card-actions>
        <v-spacer></v-spacer>
        <v-btn variant="text" :disabled="pushing" @click="show = false"
          >Cancel</v-btn
        >
        <v-btn
          color="primary"
          :disabled="!device"
          :loading="pushing"
          @click="push"
        >
          Show now
        </v-btn>
      </v-card-actions>
    </v-card>
  </v-dialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { listDevices, pushToDevice, type Device } from '../api';
import { useFramePasswordPrompt } from '../composables/useFramePasswordPrompt';
import { getApiError } from '../utils/errors';
import { isFrameAuthRefusal } from '../utils/frameAuth';
import PhotoOnFrame from './PhotoOnFrame.vue';

// Puts a photo on a frame, having shown what it will look like there.
const props = defineProps<{
  src: string;
  // The server's number for the photo, once it is to be shown
  photo: () => number | Promise<number>;
  // That number, if it has one already
  image?: number;
  // The frame it is meant for, else the one last used
  frame?: number | null;
  // Not on another one
  fixed?: boolean;
}>();
const show = defineModel<boolean>({ required: true });
const emit = defineEmits<{ shown: [] }>();

const { promptFramePassword } = useFramePasswordPrompt();

const devices = ref<Device[]>([]);
const loading = ref(false);
const chosen = ref<number | null>(null);
const device = computed(() => devices.value.find((d) => d.id === chosen.value));
const pushing = ref(false);
const error = ref('');

// The frame last shown on, kept over a reload
const LAST_FRAME = 'photoframe_preferred_device';

let opened = 0;
const open = async () => {
  const mine = ++opened;
  error.value = '';
  chosen.value = null;
  devices.value = [];
  loading.value = true;
  try {
    const list: Device[] = await listDevices();
    if (mine !== opened) return;
    devices.value = list;
    const meant = props.frame ?? Number(sessionStorage.getItem(LAST_FRAME));
    chosen.value =
      (
        list.find((d) => d.id === meant) ??
        (list.length === 1 && !props.fixed ? list[0] : undefined)
      )?.id ?? null;
  } catch (e) {
    if (mine !== opened) return;
    console.error(e);
    error.value = 'Failed to load the frames';
  } finally {
    if (mine === opened) loading.value = false;
  }
};
watch(show, (on) => on && open(), { immediate: true });

const push = async () => {
  const id = chosen.value;
  if (!id || pushing.value) return;
  error.value = '';
  sessionStorage.setItem(LAST_FRAME, String(id));
  pushing.value = true;
  try {
    await pushToDevice(id, await props.photo());
    emit('shown');
    show.value = false;
  } catch (e) {
    if (isFrameAuthRefusal(e)) {
      // The server has just recorded the refusal: reload the list so its chip
      // shows, and stays on "Not now", then ask, and try again.
      pushing.value = false;
      try {
        devices.value = await listDevices();
      } catch {
        // The chip can wait for the next load; the prompt cannot.
      }
      const refused = devices.value.find((d) => d.id === id);
      if (refused && (await promptFramePassword(refused)).saved) {
        await push();
        return;
      }
    }
    // It stays open to say why
    error.value = getApiError(e, 'Failed to show the photo');
  } finally {
    pushing.value = false;
  }
};
</script>
