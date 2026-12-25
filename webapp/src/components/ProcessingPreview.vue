<template>
  <!-- What the processing settings do to a photo on this frame -->
  <section
    class="preview"
    aria-label="Preview"
    :style="{ '--shape': shape || firstShape }"
  >
    <div
      class="picture"
      role="slider"
      tabindex="0"
      aria-label="How much of the original to show"
      aria-valuemin="0"
      aria-valuemax="100"
      :aria-valuenow="Math.round(split)"
      @pointerdown="grab"
      @pointermove="drag"
      @pointerup="letGo"
      @pointercancel="letGo"
      @click="slide"
      @keydown="step"
    >
      <canvas ref="before" :class="{ ready }"></canvas>
      <canvas
        ref="after"
        class="after"
        :class="{ ready }"
        :style="{ clipPath: `inset(0 0 0 ${split}%)` }"
      ></canvas>
      <div v-if="ready" class="line" :style="{ left: `${split}%` }">
        <div class="handle">
          <v-icon size="small">mdi-arrow-left-right</v-icon>
        </div>
      </div>
      <v-progress-circular
        v-if="!ready && !problem"
        indeterminate
        size="28"
        class="waiting"
      ></v-progress-circular>
    </div>
    <p
      v-if="problem"
      class="text-body-2 text-center text-error mt-2 mb-0"
      role="alert"
    >
      {{ problem }}
    </p>
    <div class="below d-flex align-center justify-space-between mt-2">
      <span class="text-caption">← Original</span>
      <div class="d-flex flex-wrap justify-center">
        <v-btn
          v-if="ownPhoto"
          size="small"
          variant="text"
          @click="ownPhoto = undefined"
        >
          Sample
        </v-btn>
        <v-btn
          size="small"
          variant="text"
          color="primary"
          class="px-2"
          @click="input?.click()"
        >
          {{ ownPhoto ? 'Another photo' : 'Try your photo' }}
        </v-btn>
        <input
          ref="input"
          type="file"
          accept="image/*"
          class="d-none"
          aria-label="Photo to preview"
          @change="pick"
        />
      </div>
      <span class="text-caption">On frame →</span>
    </div>
  </section>
</template>

<script lang="ts">
import { shallowRef } from 'vue';
// Kept while the page is open, to try it on another frame too. The server only
// gets a small copy, to look for faces, and keeps none.
const ownPhoto = shallowRef<HTMLCanvasElement>();
</script>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue';
import sample from '../assets/sample.jpg';
import { cropPosition } from '../api';
import {
  cropTo,
  decodePhoto,
  previewSize,
  renderPreview,
  type Panel,
} from '../utils/processingPreview';

const props = defineProps<{ panel: Panel; settings: Record<string, any> }>();

const before = ref<HTMLCanvasElement>();
const after = ref<HTMLCanvasElement>();
const input = ref<HTMLInputElement>();
// How much of the original covers the picture, from the left, in percent
const split = ref(0);
const ready = ref(false);
const problem = ref('');
const NO_SAMPLE = 'The sample photo could not be loaded.';
const samplePhoto = shallowRef<HTMLCanvasElement>();
const photo = computed(() => ownPhoto.value ?? samplePhoto.value);
// The sample is for its colors, so it is shown lying down on any frame. One's
// own is cropped as the frame hangs.
const shownPanel = computed<Panel>(() =>
  ownPhoto.value ? props.panel : { ...props.panel, orientation: 'landscape' }
);
// Of the picture on show; a new photo can change it
const shape = ref(0);
const firstShape = computed(() => {
  const { width, height } = previewSize(shownPanel.value);
  return width / height;
});

let sampleFailed = false;
const loadSample = async () => {
  try {
    const response = await fetch(sample);
    if (!response.ok) throw new Error(`HTTP ${response.status}`);
    samplePhoto.value = await decodePhoto(await response.blob());
  } catch (e) {
    console.error('Failed to load the sample photo', e);
    sampleFailed = true;
    if (!ownPhoto.value) problem.value = NO_SAMPLE;
  }
};
loadSample();

let picked = 0;
const pick = async () => {
  const file = input.value?.files?.[0];
  // The same file can be picked again
  if (input.value) input.value.value = '';
  if (!file) return;
  const mine = ++picked;
  try {
    const decoded = await decodePhoto(file);
    if (mine === picked) ownPhoto.value = decoded;
  } catch (e) {
    console.error('Failed to open a photo', e);
    if (mine === picked) {
      problem.value =
        'This browser can not open that photo. Try a JPEG or PNG.';
    }
  }
};

const draw = (made: ReturnType<typeof renderPreview>) => {
  for (const [view, from] of [
    [before.value, made.originalCanvas],
    [after.value, made.canvas],
  ] as const) {
    if (!view) return;
    view.width = from.width;
    view.height = from.height;
    view.getContext('2d')?.drawImage(from, 0, 0);
  }
  shape.value = made.canvas.width / made.canvas.height;
  ready.value = true;
};
const moveTo = (percent: number) => {
  split.value = Math.max(0, Math.min(100, percent));
};
const slide = (event: MouseEvent) => {
  const box = (event.currentTarget as HTMLElement).getBoundingClientRect();
  if (box.width) moveTo(((event.clientX - box.left) / box.width) * 100);
};
// The pointer that went down on the picture, until it lets go. A finger may be
// about to scroll: it moves the slider sideways, or with a tap.
let held: { id: number; x: number; y: number; slides: boolean } | undefined;
const grab = (event: PointerEvent) => {
  // Not a second finger
  if (event.button !== 0 || event.isPrimary === false) return;
  // Past the edges too
  (event.currentTarget as HTMLElement).setPointerCapture?.(event.pointerId);
  held = {
    id: event.pointerId,
    x: event.clientX,
    y: event.clientY,
    slides: event.pointerType !== 'touch',
  };
  if (held.slides) slide(event);
};
const drag = (event: PointerEvent) => {
  if (held?.id !== event.pointerId) return;
  const aside = Math.abs(event.clientX - held.x);
  held.slides ||= aside > 6 && aside > Math.abs(event.clientY - held.y);
  if (held.slides) slide(event);
};
const letGo = (event: PointerEvent) => {
  if (held?.id === event.pointerId) held = undefined;
};
const step = (event: KeyboardEvent) => {
  const to = {
    ArrowLeft: split.value - 5,
    ArrowDown: split.value - 5,
    ArrowRight: split.value + 5,
    ArrowUp: split.value + 5,
    Home: 0,
    End: 100,
  }[event.key];
  if (to === undefined) return;
  event.preventDefault();
  moveTo(to);
};
// The photo as cover crops it: the server finds the faces
let cropped:
  | { photo: HTMLCanvasElement; size: string; canvas: HTMLCanvasElement }
  | undefined;
const keepFaces = async (from: HTMLCanvasElement, to: Panel) => {
  const size = previewSize(to);
  const key = `${size.width}x${size.height}`;
  if (cropped?.photo === from && cropped.size === key) return cropped.canvas;
  const small = document.createElement('canvas');
  const scale = Math.min(1, 640 / Math.max(from.width, from.height));
  small.width = Math.max(1, Math.round(from.width * scale));
  small.height = Math.max(1, Math.round(from.height * scale));
  small.getContext('2d')?.drawImage(from, 0, 0, small.width, small.height);
  const data = small.toDataURL('image/jpeg', 0.9).split(',')[1] ?? '';
  const at = await cropPosition(data, size.width, size.height);
  // Around the center is what the converter does
  const canvas = at.x === 0.5 && at.y === 0.5 ? from : cropTo(from, size, at);
  cropped = { photo: from, size: key, canvas };
  return canvas;
};

let rendering = 0;
const render = async () => {
  const mine = ++rendering;
  if (!photo.value) {
    // Back from one's own to a sample that did not load
    if (sampleFailed) problem.value = NO_SAMPLE;
    ready.value = false;
    return;
  }
  try {
    let source = photo.value;
    // The sample has no faces
    if (ownPhoto.value && props.settings.scaleMode !== 'fit') {
      try {
        source = await keepFaces(source, shownPanel.value);
      } catch (e) {
        console.error('Failed to look for faces', e);
      }
      if (mine !== rendering) return;
    }
    draw(renderPreview(source, shownPanel.value, { ...props.settings }));
    problem.value = '';
  } catch (e) {
    console.error('Failed to make the preview', e);
    problem.value = 'The preview could not be made.';
  }
};

// A slider changes the settings at each step, and this blocks the page
let soon: ReturnType<typeof setTimeout> | undefined;
watch(
  () => [photo.value, shownPanel.value, props.settings],
  () => {
    rendering++; // One waiting for its faces is of the settings before
    clearTimeout(soon);
    soon = setTimeout(render, 150);
  },
  { deep: true, immediate: true }
);
onBeforeUnmount(() => {
  rendering++;
  clearTimeout(soon);
});
</script>

<style scoped>
.preview {
  --tall: min(300px, 32vh);
}
.picture {
  position: relative;
  aspect-ratio: var(--shape);
  width: min(100%, calc(var(--tall) * var(--shape)));
  margin-inline: auto;
  border-radius: 6px;
  overflow: hidden;
  background: #e4e6e4;
  cursor: ew-resize;
  user-select: none;
  /* A finger moving up or down still scrolls the settings */
  touch-action: pan-y;
}
.picture:focus-visible {
  outline: 2px solid rgb(var(--v-theme-primary));
  outline-offset: 2px;
}
.picture canvas {
  display: block;
  width: 100%;
  height: 100%;
  visibility: hidden;
}
.picture canvas.ready {
  visibility: visible;
}
.picture canvas.after {
  position: absolute;
  inset: 0;
}
.line {
  position: absolute;
  inset-block: 0;
  width: 3px;
  background: white;
  transform: translateX(-50%);
  box-shadow: 0 0 4px rgba(0, 0, 0, 0.3);
}
.handle {
  position: absolute;
  top: 50%;
  left: 50%;
  transform: translate(-50%, -50%);
  width: 32px;
  height: 32px;
  background: white;
  border-radius: 50%;
  display: flex;
  align-items: center;
  justify-content: center;
  box-shadow: 0 2px 8px rgba(0, 0, 0, 0.2);
}
.below {
  width: min(100%, max(340px, calc(var(--tall) * var(--shape))));
  margin-inline: auto;
}
.below > span {
  white-space: nowrap;
}
.waiting {
  position: absolute;
  inset: 0;
  margin: auto;
}
</style>
