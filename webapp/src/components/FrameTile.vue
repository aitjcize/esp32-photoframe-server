<template>
  <v-card class="frame-tile" variant="flat" border>
    <button
      type="button"
      class="open"
      :aria-label="`Edit ${device.name}`"
      @click="emit('edit')"
    >
      <FramePicture
        :src="picture"
        :alt="picture ? `The picture on ${device.name}` : ''"
        :shape="shape"
        :title="
          device.picture_at
            ? `Sent ${formatReportedAt(device.picture_at)}`
            : undefined
        "
      />
      <span class="name text-subtitle-1 font-weight-medium">
        {{ device.name }}
      </span>
    </button>

    <div class="d-flex flex-grow-1 align-start pr-2">
      <div class="about text-body-2 text-medium-emphasis">
        <div
          v-if="device.online || device.seen_at"
          class="d-flex align-center"
          :title="
            device.seen_at
              ? `Last heard from ${formatReportedAt(device.seen_at)}`
              : undefined
          "
        >
          <template v-if="device.online">
            <v-icon
              icon="mdi-circle"
              color="success"
              size="10"
              class="mr-1"
            ></v-icon>
            Online
          </template>
          <template v-else>
            Last seen {{ formatAgo(device.seen_at!) }}
          </template>
        </div>
        <div class="d-flex flex-wrap align-center ga-2">
          <span>{{
            device.board_name || `${device.width}x${device.height}`
          }}</span>
          <v-chip v-if="isGrayscaleDisplay(device.display_type)" size="x-small">
            Grayscale
          </v-chip>
          <v-chip
            v-else-if="device.display_type === 'skip-dithering'"
            size="x-small"
            title="The panel dithers on its own and is sent full-color images"
          >
            Dithers on its own
          </v-chip>
        </div>
        <div class="d-flex flex-wrap align-center ga-3">
          <span
            v-if="(device.battery_level ?? -1) >= 0"
            class="d-inline-flex align-center"
            :title="`Last reported ${formatReportedAt(device.battery_reported_at)}`"
          >
            <v-icon
              size="small"
              class="mr-1"
              :color="device.battery_level! <= 20 ? 'error' : undefined"
              :icon="batteryIcon(device.battery_level!)"
            ></v-icon>
            {{ device.battery_level }}%
          </span>
          <span v-if="device.firmware_version" class="text-truncate">
            {{ device.firmware_version }}
          </span>
        </div>
      </div>

      <v-menu>
        <template #activator="{ props: menu }">
          <v-btn
            v-bind="menu"
            icon="mdi-dots-vertical"
            variant="text"
            size="small"
            :aria-label="`More for ${device.name}`"
          ></v-btn>
        </template>
        <v-list density="compact">
          <v-list-item
            title="Edit"
            prepend-icon="mdi-pencil"
            @click="emit('edit')"
          ></v-list-item>
          <v-list-item
            title="Open the frame's own page"
            prepend-icon="mdi-open-in-new"
            :href="deviceURL(device.host)"
            target="_blank"
          ></v-list-item>
          <v-list-item
            title="Remove"
            prepend-icon="mdi-delete"
            base-color="error"
            @click="emit('remove')"
          ></v-list-item>
        </v-list>
      </v-menu>
    </div>

    <div
      v-if="device.bt_wake_ready || device.auth_required"
      class="d-flex flex-wrap align-center ga-1 px-2 pb-2"
    >
      <v-btn
        v-if="device.bt_wake_ready"
        color="primary"
        variant="text"
        size="small"
        prepend-icon="mdi-bluetooth"
        title="Wake via server Bluetooth"
        :loading="waking"
        :disabled="wakeBusy"
        @click="emit('wake')"
        >Wake</v-btn
      >
      <v-btn
        v-if="device.auth_required"
        color="warning"
        variant="tonal"
        size="small"
        prepend-icon="mdi-lock-alert"
        title="The frame refuses the server's password. Click to enter it."
        @click="emit('password')"
        >Password required</v-btn
      >
    </div>
  </v-card>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import type { Device } from '../api';
import { useAuthStore } from '../stores/auth';
import {
  batteryIcon,
  deviceURL,
  formatAgo,
  formatReportedAt,
  isGrayscaleDisplay,
} from '../utils/deviceSettings';
import FramePicture from './FramePicture.vue';

const props = defineProps<{
  device: Device;
  waking?: boolean;
  // One frame at a time
  wakeBusy?: boolean;
}>();
const emit = defineEmits<{
  edit: [];
  wake: [];
  password: [];
  remove: [];
}>();

const authStore = useAuthStore();
const picture = computed(() => {
  const { id, picture_at } = props.device;
  if (!picture_at) return undefined;
  const query = new URLSearchParams({
    at: picture_at,
    token: authStore.token || '',
  });
  return `api/devices/${id}/picture?${query}`;
});

const shape = computed(() => {
  const { width, height, orientation } = props.device;
  if (!width || !height) return 5 / 3;
  const wide = Math.max(width, height) / Math.min(width, height);
  return orientation === 'portrait' ? 1 / wide : wide;
});
</script>

<style scoped>
.frame-tile {
  display: flex;
  flex-direction: column;
}
.open {
  display: block;
  width: 100%;
  text-align: start;
  cursor: pointer;
  background: none;
  border: 0;
  color: inherit;
}
.open:focus-visible {
  outline: 2px solid rgb(var(--v-theme-primary));
  outline-offset: -2px;
}
.name {
  display: block;
  padding: 0 16px;
  overflow-wrap: anywhere;
}
.about {
  flex: 1;
  min-width: 0;
  padding: 2px 8px 12px 16px;
}
</style>
