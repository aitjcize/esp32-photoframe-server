<template>
  <!-- The page the server makes the frame's pictures from, shrunk -->
  <div
    ref="box"
    class="layout-preview-box"
    :style="{ aspectRatio: String(shape), '--shape': shape }"
  >
    <v-progress-linear
      v-if="page && busy"
      indeterminate
      absolute
      height="3"
      color="primary"
      class="busy"
      aria-label="Drawing the page"
    />
    <img v-if="page && picture" :src="picture" :alt="says" class="picture" />
    <iframe
      v-else-if="!page && html"
      :srcdoc="html"
      :style="{
        width: `${size.width}px`,
        height: `${size.height}px`,
        transform: `scale(${scale})`,
      }"
      title="How the picture is laid out"
      sandbox="allow-scripts"
      tabindex="-1"
    ></iframe>
    <!-- What is where on a page, for the editor -->
    <slot v-if="page && picture" :boxes="boxes"></slot>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import {
  api,
  previewLayout,
  previewPage,
  type LayoutSettings,
  type PageBox,
  type PageContent,
  type PageItem,
} from '../api';
import sample from '../assets/sample.jpg';
import { useAuthStore } from '../stores/auth';
import { getApiError } from '../utils/errors';

const props = defineProps<{
  settings: LayoutSettings;
  collage?: boolean;
  // Whose photo to show
  frame?: number;
  // In place of the layout settings and the photo
  page?: PageContent;
  // Its HTML is being written, and wrong most of the time
  typing?: boolean;
}>();
const emit = defineEmits<{
  problem: [string];
  // The items, those that take no space, and those with too little
  drawn: [PageItem[], PageItem[], PageItem[]];
}>();

const box = ref<HTMLElement>();
const html = ref('');
// Of a page
const picture = ref('');
const busy = ref(false);
const size = ref({ width: 1, height: 1 });
const drawn = ref<{ items: PageItem[]; boxes: PageBox[] }>();
// Each item with its place on the preview
const boxes = computed(() =>
  (drawn.value?.boxes ?? []).map((box) => ({
    item: drawn.value!.items[box.item],
    style: {
      left: `${box.x * scale.value}px`,
      top: `${box.y * scale.value}px`,
      width: `${box.width * scale.value}px`,
      height: `${box.height * scale.value}px`,
    },
  }))
);
const says = computed(
  () =>
    (drawn.value?.boxes ?? [])
      .map((box) => box.text.trim())
      .filter(Boolean)
      .join(', ') || 'How the page looks'
);
const wide = ref(0);
const scale = computed(() => wide.value / size.value.width);
// As it will hang, before the server has answered too
const shape = computed(() => {
  const { width, height, orientation } = props.settings;
  const long = Math.max(width, height) / Math.min(width, height);
  if (orientation === 'portrait') return 1 / long;
  return orientation === 'landscape' ? long : width / height;
});

const load = (url: string) =>
  new Promise<HTMLImageElement | undefined>((resolve) => {
    const image = new Image();
    image.onload = () => resolve(image);
    image.onerror = () => resolve(undefined);
    image.src = url;
  });
// The one the frame shows, or the sample until it was sent one. Asked for each
// time: the page's list of frames can be older than the picture.
const loadPhoto = async () => {
  const token = encodeURIComponent(useAuthStore().token || '');
  const own = `${api.defaults.baseURL}/devices/${props.frame}/photo?at=${Date.now()}&token=${token}`;
  return (await load(own)) || load(sample);
};
let photo: Promise<HTMLImageElement | undefined> | undefined;

// The photo as a JPEG in base64: whole, for the layout to crop, or twice side
// by side in the shape of the frame
const draw = (image: HTMLImageElement | undefined) => {
  const canvas = document.createElement('canvas');
  const context = canvas.getContext('2d');
  if (!image || !context) return '';
  const as = props.collage ? shape.value : image.width / image.height;
  const width = (canvas.width = Math.round(as > 1 ? 800 : 800 * as));
  const height = (canvas.height = Math.round(as > 1 ? 800 / as : 800));
  const [across, down] = !props.collage ? [1, 1] : as > 1 ? [2, 1] : [1, 2];
  const w = width / across,
    h = height / down;
  const zoom = Math.max(w / image.width, h / image.height);
  const seenW = w / zoom,
    seenH = h / zoom;
  for (let i = 0; i < across * down; i++) {
    context.drawImage(
      image,
      (image.width - seenW) / 2,
      (image.height - seenH) / 2,
      seenW,
      seenH,
      across > 1 ? i * w : 0,
      down > 1 ? i * h : 0,
      w,
      h
    );
  }
  return canvas.toDataURL('image/jpeg', 0.85).split(',')[1] ?? '';
};

let asked = 0;
let late = false;
const update = async () => {
  // On a hidden tab the page can't tell which events fit
  late = !wide.value;
  if (late) return;
  const mine = ++asked;
  if (props.page) return updatePage(mine, props.page);
  try {
    const loaded = await (photo ??= loadPhoto());
    if (mine !== asked) return;
    const jpeg = draw(loaded);
    const cover = props.settings.display_mode !== 'fit';
    const made = await previewLayout(
      props.settings,
      (cover && jpeg) || undefined
    );
    if (mine !== asked) return;
    emit('problem', '');
    const empty = 'data:image/jpeg;base64,"';
    html.value = made.html.split(empty).join(`data:image/jpeg;base64,${jpeg}"`);
    size.value = { width: made.width, height: made.height };
  } catch (e) {
    failed(mine, e);
  }
};
// Only a preview: the settings work without it
const failed = (mine: number, e: unknown) => {
  console.error('Failed to preview the layout', e);
  if (mine === asked) emit('problem', getApiError(e));
};
const updatePage = async (mine: number, page: PageContent) => {
  busy.value = true;
  try {
    // The one drawn before at once, and then as it is now
    for (let fresh = false; ; fresh = true) {
      const made = await previewPage(props.settings, page, fresh);
      if (mine !== asked) return;
      emit('problem', '');
      picture.value = `data:image/jpeg;base64,${made.image}`;
      size.value = { width: made.width, height: made.height };
      const items = made.items ?? page.items ?? [];
      drawn.value = { items, boxes: made.boxes };
      const unseen = items.filter((i) => made.unseen?.includes(i.id ?? ''));
      const cut = made.boxes.filter((b) => b.cut).map((b) => items[b.item]!);
      emit('drawn', items, unseen, cut);
      if (!made.old) break;
    }
  } catch (e) {
    failed(mine, e);
  } finally {
    if (mine === asked) busy.value = false;
  }
};
let soon: ReturnType<typeof setTimeout> | undefined;
watch(
  () => [props.settings, props.collage, props.frame, props.page],
  (now, before) => {
    if (now[2] !== before?.[2]) {
      photo = undefined;
      asked++;
    }
    clearTimeout(soon);
    const typing =
      props.typing && props.page?.html !== (before?.[3] as PageContent)?.html;
    const wait = typing ? 700 : props.page ? 150 : 100;
    soon = setTimeout(update, before ? wait : 0);
  },
  { immediate: true }
);

const measure = () => {
  wide.value = box.value?.clientWidth ?? 0;
  if (late && wide.value) update();
};
const resized = new ResizeObserver(measure);
onMounted(() => {
  measure();
  if (box.value) resized.observe(box.value);
});
onBeforeUnmount(() => {
  asked++;
  clearTimeout(soon);
  resized.disconnect();
});
</script>

<style scoped>
.layout-preview-box {
  position: relative;
  width: min(100%, calc(var(--tall, min(220px, 28vh)) * var(--shape)));
  margin-inline: auto;
  overflow: hidden;
  border-radius: 4px;
  background: #d9dcda;
  box-shadow: 0 2px 10px rgba(0, 0, 0, 0.3);
}
.picture {
  display: block;
  width: 100%;
}
.busy {
  z-index: 1;
}
iframe {
  display: block;
  border: 0;
  transform-origin: 0 0;
  pointer-events: none;
}
</style>
