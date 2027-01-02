<template>
  <div>
    <div class="d-flex align-center justify-space-between ga-2 mb-4">
      <h2 class="text-h6">Frames</h2>
      <v-btn color="primary" prepend-icon="mdi-plus" @click="emit('add')">
        Add frame
      </v-btn>
    </div>

    <v-alert v-if="failed" type="error" variant="tonal" class="mb-4">
      Couldn't load the frames.
      <template #append>
        <v-btn size="small" variant="text" @click="emit('retry')"
          >Try again</v-btn
        >
      </template>
    </v-alert>

    <div v-if="!loaded && !failed" class="d-flex justify-center pa-10">
      <v-progress-circular indeterminate color="primary"></v-progress-circular>
    </div>
    <div v-else-if="devices.length" class="frames">
      <FrameTile
        v-for="device in devices"
        :key="device.id"
        :device="device"
        :waking="wakingDevice === device.id"
        :wake-busy="wakingDevice !== null"
        @open="emit('open', device)"
        @edit="emit('edit', device)"
        @wake="emit('wake', device)"
        @password="emit('password', device)"
        @remove="emit('remove', device)"
      />
    </div>
    <div v-else-if="loaded" class="text-center py-10">
      <v-icon
        icon="mdi-image-frame"
        size="64"
        color="grey-lighten-1"
        class="mb-4"
      ></v-icon>
      <h3 class="text-h6 mb-2">No frames yet</h3>
      <p class="text-body-2 text-medium-emphasis">
        Add a frame by its address to see its picture and change its settings
        here.
      </p>
    </div>
  </div>
</template>

<script setup lang="ts">
import type { Device } from '../api';
import FrameTile from './FrameTile.vue';

defineProps<{
  devices: Device[];
  loaded: boolean;
  // The last load, which leaves the frames of an earlier one shown
  failed: boolean;
  wakingDevice: number | null;
}>();
const emit = defineEmits<{
  add: [];
  retry: [];
  open: [device: Device];
  edit: [device: Device];
  wake: [device: Device];
  password: [device: Device];
  remove: [device: Device];
}>();
</script>

<style scoped>
.frames {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(min(100%, 280px), 1fr));
  gap: 16px;
}
</style>
