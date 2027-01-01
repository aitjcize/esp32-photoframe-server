<template>
  <FramePicture
    class="large"
    :src="src"
    :alt="`The photo as ${device.name} would show it`"
    :shape="size.width / size.height"
    :fill="{ ...scaling, at }"
    @load="loaded"
  />
</template>

<script setup lang="ts">
import { computed, ref, shallowRef, watch } from 'vue';
import type { Device } from '../api';
import { scalingOf } from '../utils/deviceSettings';
import { cropAround, previewSize } from '../utils/processingPreview';
import FramePicture from './FramePicture.vue';

// A photo, as large and cropped as a frame would show it.
const props = defineProps<{ src: string; device: Device }>();

const size = computed(() =>
  previewSize({
    width: props.device.width,
    height: props.device.height,
    orientation: props.device.orientation,
  })
);
const scaling = computed(() => scalingOf(props.device));

const photo = shallowRef<HTMLImageElement>();
const loaded = (image: HTMLImageElement) => (photo.value = image);
watch(
  () => props.src,
  () => (photo.value = undefined)
);

// Around the center until the faces are found
const CENTER = { x: 0.5, y: 0.5 };
const at = ref(CENTER);
let looking = 0;
watch([photo, size, () => scaling.value.whole], async () => {
  const mine = ++looking;
  at.value = CENTER;
  if (!photo.value || scaling.value.whole) return;
  try {
    const found = await cropAround(photo.value, size.value);
    if (mine === looking) at.value = found;
  } catch (e) {
    console.error('Failed to look for faces', e);
  }
});
</script>

<style scoped>
.large {
  --longest: 260px;
}
</style>
