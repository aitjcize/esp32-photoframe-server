<template>
  <v-card class="frame-tile" variant="flat" border>
    <button
      type="button"
      class="open"
      :aria-label="`Open ${device.name}`"
      @click="emit('open')"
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
        <FrameFacts :device="device" />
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
            title="Settings"
            prepend-icon="mdi-cog"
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
import { deviceURL, formatReportedAt } from '../utils/deviceSettings';
import { pictureOf, shapeOf } from '../utils/framePicture';
import FrameFacts from './FrameFacts.vue';
import FramePicture from './FramePicture.vue';

const props = defineProps<{
  device: Device;
  waking?: boolean;
  // One frame at a time
  wakeBusy?: boolean;
}>();
const emit = defineEmits<{
  open: [];
  edit: [];
  wake: [];
  password: [];
  remove: [];
}>();

const authStore = useAuthStore();
const picture = computed(() => pictureOf(props.device, authStore.token));
const shape = computed(() => shapeOf(props.device));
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
