<template>
  <!-- Another one for the page: the photo's is still read from -->
  <FramePicture
    :key="onPage ? 'page' : 'photo'"
    class="large"
    :src="onPage?.picture ?? src"
    :alt="`The photo as ${device.name} would show it`"
    :shape="size.width / size.height"
    :fill="onPage ? undefined : { ...scaling, at }"
    @load="loaded"
  />
  <div v-if="pages" class="text-caption text-medium-emphasis text-center note">
    <template v-if="onPage">On its page “{{ onPage.name }}”</template>
    <template v-else-if="busy">Drawing the frame's page…</template>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue';
import { previewPush, type Device } from '../api';
import { scalingOf } from '../utils/deviceSettings';
import { cropAround, jpegOf, previewSize } from '../utils/processingPreview';
import FramePicture from './FramePicture.vue';

// A photo, as large and cropped as a frame would show it, or on its page.
const props = defineProps<{
  src: string;
  device: Device;
  // The server's number for the photo, if it has one
  image?: number;
}>();

const size = computed(() =>
  previewSize({
    width: props.device.width,
    height: props.device.height,
    orientation: props.device.orientation,
  })
);
const scaling = computed(() => scalingOf(props.device));

const photo = shallowRef<HTMLImageElement>();
const loaded = (image: HTMLImageElement) => {
  if (!onPage.value) photo.value ??= image;
};
watch(
  () => props.src,
  () => (photo.value = undefined)
);

// The photo on the page the frame shows, once it is drawn
const pages = computed(() =>
  [props.device, ...(props.device.schedule_bindings ?? [])].some(
    (shown) => shown.source === 'page'
  )
);
const onPage = ref<{ name: string; picture: string }>();
const busy = ref(false);
let drawing = 0;
onBeforeUnmount(() => drawing++);
watch(
  [() => props.src, () => props.device.id, () => props.image, photo],
  async ([src, id, image], before) => {
    // Only one that isn't on the server has to be there to be sent
    const same = src === before[0] && id === before[1] && image === before[2];
    if (same && image) return;
    const mine = ++drawing;
    onPage.value = undefined;
    busy.value = pages.value;
    if (!pages.value || (!image && !photo.value)) return;
    try {
      const sent = image
        ? { image_id: image }
        : { photo: jpegOf(photo.value!, 1600) };
      // The one drawn before at once, and then as it is now
      for (let fresh = false; ; fresh = true) {
        const made = await previewPush(id, sent, fresh);
        if (mine !== drawing) return;
        if (!made.page) break;
        const picture = `data:image/jpeg;base64,${made.image}`;
        onPage.value = { name: made.page, picture };
        if (!made.old || fresh) break;
      }
    } catch (e) {
      console.error("Failed to draw the frame's page", e);
    }
    if (mine === drawing) busy.value = false;
  },
  { immediate: true }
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
.note {
  min-height: 20px;
}
</style>
