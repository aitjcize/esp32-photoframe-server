<script setup lang="ts">
// A schedule's own photo source on this server.
import { computed } from 'vue';
import AiFields from './AiFields.vue';
import AlbumPicker from './AlbumPicker.vue';
import WebAddressFields from './WebAddressFields.vue';
import type { AiSettings, FramePage } from '../api';
import { AI_PROVIDERS } from '../utils/deviceSettings';
import type { DeviceSourceItem } from '../utils/deviceSettings';
import { pageHasPhoto, schedulePage, schedulePageItems } from '../utils/pages';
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
  // What the frame has AI Generation make
  frameAi: AiSettings;
  // The web addresses it has, for schedules without their own
  frameAddresses: string;
  // The AI services this server has a key for
  aiServices: string[];
  // The pages of the frame, and the one it shows
  pages: FramePage[];
  framePage?: number | null;
}>();

const source = computed(() =>
  props.binding.key ? props.sourceOf(props.binding.key) : ''
);
const albums = computed(() =>
  props.albumOptions(props.binding.key, props.binding.album_ids || [])
);

const pageItems = computed(() =>
  schedulePageItems(props.pages, props.framePage)
);
const page = computed(() =>
  schedulePage(props.pages, props.binding.page_id, props.framePage)
);

// The schedule's own, or else the frame's
const ai = computed(() => props.binding.ai || props.frameAi);
// The one it is set to is offered with or without a key
const aiProviders = computed(() =>
  AI_PROVIDERS.filter(
    ({ value }) =>
      props.aiServices.includes(value) || value === ai.value.provider
  )
);

async function setKey(key: string) {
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
      v-if="pages.length"
      v-model="binding.page_id"
      :items="pageItems"
      label="Page"
      variant="outlined"
      density="compact"
      :hint="pageHasPhoto(page) ? '' : 'Shows no photo'"
      :persistent-hint="!pageHasPhoto(page)"
      :hide-details="pageHasPhoto(page)"
      class="mb-3"
    />
    <template v-if="pageHasPhoto(page)">
      <v-select
        :model-value="binding.key"
        :items="sourceItems"
        item-title="title"
        item-value="value"
        label="Source on this server"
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
          label="Order"
          variant="outlined"
          density="compact"
          hide-details
        />
      </template>
      <WebAddressFields
        v-if="source === 'url_proxy'"
        class="mt-3 mb-2"
        :model-value="binding.addresses ?? frameAddresses"
        @update:model-value="(own) => (binding.addresses = own)"
      />
      <template v-if="source === 'ai_generation'">
        <v-alert
          v-if="!aiServices.length"
          type="warning"
          variant="tonal"
          density="compact"
          class="mb-3"
        >
          This server has no key for an AI service. Add one in
          <b>Settings</b> → <b>General</b> → <b>AI generation</b>.
        </v-alert>
        <template v-if="aiProviders.length">
          <AiFields
            class="mt-3"
            :model-value="ai"
            :providers="aiProviders"
            :prompt-error="
              ai.prompt.trim() ? '' : 'Describe the pictures to make'
            "
            @update:model-value="(own) => (binding.ai = own)"
          />
          <div class="text-caption text-grey mt-1 mb-2">
            <template v-if="!binding.ai">
              As in the frame's AI generation tab. A change here is for this
              schedule only.
            </template>
            <template v-else>
              For this schedule only.
              <v-btn
                v-if="frameAi.provider && frameAi.prompt.trim()"
                variant="text"
                size="x-small"
                color="primary"
                @click="binding.ai = null"
                >Use the frame's</v-btn
              >
            </template>
          </div>
        </template>
      </template>
    </template>
  </div>
</template>
