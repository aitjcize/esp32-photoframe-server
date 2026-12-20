<script setup lang="ts">
// A schedule's own photo source on this server, or the frame's settings.
import { computed } from 'vue';
import AlbumPicker from './AlbumPicker.vue';
import type { DeviceSourceItem } from '../utils/deviceSettings';
import type { ScheduleBindingDraft } from '../utils/schedules';

const props = defineProps<{
  binding: ScheduleBindingDraft;
  // The frame's own source dropdown items
  sourceItems: DeviceSourceItem[];
  // The source type a key stands for
  sourceOf: (key: string) => string;
  // Albums to pick from for a key, as { id, name }
  albumOptions: (key: string, selected: number[]) => any[];
  // Source types that have albums and a rotation order
  orderedSources: string[];
  rotationOrderItems: { value: string; title: string }[];
  // A source's saved selection for this schedule: null when it can't be read
  loadAlbums?: (source: string) => Promise<number[] | null>;
}>();

// Its own value: the list's headings and dividers have ''
const FRAME = 'frame';
const items = computed<DeviceSourceItem[]>(() => [
  { value: FRAME, title: "This frame's photo source", icon: 'mdi-image-frame' },
  { type: 'divider', title: '', value: '' },
  ...props.sourceItems,
]);
const source = computed(() =>
  props.binding.key ? props.sourceOf(props.binding.key) : ''
);
const albums = computed(() =>
  props.albumOptions(props.binding.key, props.binding.album_ids || [])
);

async function setKey(picked: string) {
  const key = picked === FRAME ? '' : picked;
  const b = props.binding;
  const from = source.value;
  const to = key ? props.sourceOf(key) : '';
  b.key = key || '';
  if (to === from) return;
  // Each source keeps its own selection; one not seen yet is loaded first
  if (!b.albums) b.albums = {};
  if (props.orderedSources.includes(from)) b.albums[from] = b.album_ids;
  if (!props.orderedSources.includes(to)) {
    b.album_ids = [];
  } else if (to in b.albums) {
    b.album_ids = b.albums[to];
  } else {
    b.album_ids = null;
    const ids = props.loadAlbums ? await props.loadAlbums(to) : null;
    b.albums[to] = ids;
    if (source.value === to) b.album_ids = ids;
  }
}
</script>

<template>
  <div>
    <v-select
      :model-value="binding.key || FRAME"
      :items="items"
      item-title="title"
      item-value="value"
      label="Photos from this server"
      variant="outlined"
      density="compact"
      hide-details
      class="mb-2"
      :menu-props="{ maxHeight: 420 }"
      @update:model-value="setKey"
    >
      <template #item="{ props: itemProps, item }">
        <v-list-item
          v-bind="itemProps"
          :title="item.raw.title"
          :subtitle="item.raw.subtitle"
          :prepend-icon="item.raw.icon"
        />
      </template>
    </v-select>
    <template v-if="orderedSources.includes(source)">
      <div class="text-caption text-grey mb-1">Albums for this schedule:</div>
      <div
        v-if="binding.album_ids === null"
        class="text-caption text-error mb-2"
      >
        This schedule's albums could not be loaded; saving leaves them as they
        are.
      </div>
      <AlbumPicker
        v-else
        v-model="binding.album_ids"
        all-label="All photos of this source"
        :albums="albums"
        label-field="name"
        :max-height="200"
        empty-text="No synced albums for this source."
      />
      <v-select
        v-model="binding.rotation_order"
        :items="rotationOrderItems"
        item-title="title"
        item-value="value"
        label="Rotation order"
        variant="outlined"
        density="compact"
        hide-details
      />
    </template>
  </div>
</template>
