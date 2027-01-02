<template>
  <!-- Whether a frame is up, what it is and how it does -->
  <div>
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
      <template v-else> Last seen {{ formatAgo(device.seen_at!) }} </template>
    </div>
    <div class="d-flex flex-wrap align-center ga-2">
      <span>{{ device.board_name || `${device.width}x${device.height}` }}</span>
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
</template>

<script setup lang="ts">
import type { Device } from '../api';
import {
  batteryIcon,
  formatAgo,
  formatReportedAt,
  isGrayscaleDisplay,
} from '../utils/deviceSettings';

defineProps<{ device: Device }>();
</script>
