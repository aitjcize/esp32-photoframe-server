<script setup lang="ts">
// What a schedule shows from this server, or where a page has its photos from.
import { computed, ref } from 'vue';
import AddWidgets from './AddWidgets.vue';
import AiFields from './AiFields.vue';
import AlbumPicker from './AlbumPicker.vue';
import CollageField from './CollageField.vue';
import PageSetup from './PageSetup.vue';
import WebAddressFields from './WebAddressFields.vue';
import type { AiSettings, LayoutSettings, PhotoChoice, Spots } from '../api';
import { AI_PROVIDERS } from '../utils/deviceSettings';
import type { DeviceSourceItem } from '../utils/deviceSettings';
import type { FrameData } from '../utils/pageSetup';
import { photoChoiceOf } from '../utils/photoChoice';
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
  // The frame and what is known of it, for a page to be set up
  panel?: LayoutSettings;
  pageData?: FrameData;
  // For the photos on a page: there is no frame to take anything from
  onPage?: boolean;
  // Albums and pages in a row, where the photos of them are shown below
  chips?: boolean;
}>();

const source = computed(() =>
  props.binding.key ? props.sourceOf(props.binding.key) : ''
);
const albums = computed(() =>
  props.albumOptions(props.binding.key, props.binding.album_ids || [])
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

// The photos it had so far, to start a page with
const before = ref<PhotoChoice>();
const photosOf = (from: string) =>
  photoChoiceOf(props.binding, from, {
    ai: props.frameAi,
    addresses: props.frameAddresses,
  });
const photos = computed(() => photosOf(source.value));
function usePage(id: number, spots: Spots) {
  const b = props.binding;
  void setKey('page');
  b.page_id = id;
  b.setups = { ...b.setups, [id]: spots };
}

async function setKey(key: string) {
  const b = props.binding;
  const from = source.value;
  const to = key ? props.sourceOf(key) : '';
  if (to === 'page' && from && from !== 'page') {
    before.value = photosOf(from);
  }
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
  <div class="binding">
    <v-select
      :model-value="binding.key"
      :items="sourceItems"
      item-title="title"
      item-value="value"
      :label="onPage ? 'Photos from' : 'Source on this server'"
      variant="outlined"
      density="compact"
      hide-details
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
    <PageSetup
      v-if="source === 'page' && panel"
      v-model:page-id="binding.page_id"
      v-model:setups="binding.setups"
      :panel="panel"
      :chips="chips"
      :data="{ ...pageData, photos: before ?? pageData?.photos }"
    />
    <div v-if="orderedSources.includes(source)">
      <div class="text-caption text-grey mb-1">
        {{ onPage || chips ? 'Albums:' : 'Albums for this schedule:' }}
      </div>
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
        :chips="chips"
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
      <CollageField v-model="binding.collage" class="mt-2" />
    </div>
    <WebAddressFields
      v-if="source === 'url_proxy'"
      :model-value="binding.addresses ?? frameAddresses"
      @update:model-value="(own) => (binding.addresses = own)"
    />
    <div v-if="source === 'ai_generation'">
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
          :model-value="ai"
          :providers="aiProviders"
          :prompt-error="
            ai.prompt.trim() ? '' : 'Describe the pictures to make'
          "
          @update:model-value="(own) => (binding.ai = own)"
        />
        <div v-if="!onPage" class="text-caption text-grey mt-1 mb-2">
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
    </div>
    <!-- Not with albums that are not known: it would have all photos -->
    <AddWidgets
      v-if="
        !onPage &&
        panel &&
        source &&
        source !== 'page' &&
        binding.album_ids !== null
      "
      :key="binding.key"
      :of="binding"
      :setups="binding.setups"
      :data="{ ...pageData, photos }"
      @use="usePage"
    />
  </div>
</template>

<style scoped>
/* Its source goes beside the one of the schedule, the rest below both */
.binding {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 12px;
}
.where > .binding {
  display: contents;
}
.where > .binding > :not(:first-child) {
  grid-column: 1 / -1;
}
</style>
