<template>
  <div>
    <!-- Every source as a box to open -->
    <template v-if="!modelValue">
      <div class="d-flex align-center justify-space-between ga-2 mb-4">
        <h2 class="text-h6">Photos</h2>
        <v-btn color="primary" prepend-icon="mdi-plus" @click="emit('add')">
          Add source
        </v-btn>
      </div>

      <v-alert
        v-if="connections.loaded && sources.length === BUILT_IN.length"
        type="info"
        variant="tonal"
        density="compact"
        class="mb-4"
      >
        No photo sources connected yet. Click <b>Add source</b> to add an Immich
        or Nextcloud Memories server, a Synology Photos or Google account, or an
        Unsplash or Pexels key.
      </v-alert>

      <!-- By kind, side by side where they fit -->
      <div class="kinds">
        <section
          v-for="kind in kinds"
          :key="kind.name"
          class="kind"
          :aria-label="kind.name"
        >
          <h3
            class="d-flex align-center ga-2 mb-3 text-subtitle-1 font-weight-medium"
          >
            <v-icon v-if="kind.icon" :icon="kind.icon" size="small"></v-icon>
            {{ kind.name }}
          </h3>
          <div class="boxes">
            <button
              v-for="source in kind.sources"
              :key="source.key"
              type="button"
              class="box"
              :data-source="source.key"
              @click="emit('update:modelValue', source.key)"
            >
              <span class="cover">
                <img
                  v-if="looks[source.key]?.cover"
                  :src="looks[source.key].cover"
                  alt=""
                  loading="lazy"
                />
                <v-icon v-else :icon="source.icon" size="48"></v-icon>
              </span>
              <span class="d-block text-body-1 text-truncate">
                {{ source.name }}
              </span>
              <span
                class="d-block text-body-2 text-medium-emphasis text-truncate"
              >
                {{ aboutOf(source) }}
              </span>
            </button>
          </div>
        </section>
      </div>
    </template>

    <!-- One source open, the others a tap away -->
    <template v-else>
      <div class="d-flex align-center ga-2 mb-4">
        <v-btn
          variant="text"
          class="flex-shrink-0 px-2"
          prepend-icon="mdi-arrow-left"
          @click="emit('update:modelValue', '')"
        >
          All sources
        </v-btn>
        <div ref="row" class="chips" aria-label="Photo sources">
          <v-chip
            v-for="source in sources"
            :key="source.key"
            :prepend-icon="source.icon"
            :color="source.key === modelValue ? 'primary' : undefined"
            :variant="source.key === modelValue ? 'flat' : 'outlined'"
            :aria-current="source.key === modelValue || undefined"
            class="flex-shrink-0"
            @click="emit('update:modelValue', source.key)"
          >
            {{ source.name }}
          </v-chip>
        </div>
      </div>
      <slot></slot>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, reactive, ref, watch } from 'vue';
import { api } from '../api';
import { useAuthStore } from '../stores/auth';
import {
  CONNECTION_SOURCES,
  SOURCE_ICONS,
  SOURCE_LABELS,
  useConnectionsStore,
} from '../stores/connections';

// The photos of the server by where they come from. The default slot is what
// an open source shows.
const props = defineProps<{
  // 'gallery' or 'conn:<id>'; empty shows them all
  modelValue: string;
  // Whether the tab is on screen
  active: boolean;
}>();
const emit = defineEmits<{
  'update:modelValue': [key: string];
  add: [];
}>();

type Source = {
  key: string;
  name: string;
  icon: string;
  connected?: boolean;
  query: string;
};
const BUILT_IN: Source[] = [
  {
    key: 'gallery',
    name: 'Gallery',
    icon: 'mdi-image-multiple',
    query: 'source=gallery',
  },
];

const authStore = useAuthStore();
const connections = useConnectionsStore();
const kinds = computed<{ name: string; icon?: string; sources: Source[] }[]>(
  () =>
    [
      { name: 'Built-in', sources: BUILT_IN },
      ...CONNECTION_SOURCES.map((provider) => ({
        name: SOURCE_LABELS[provider],
        icon: SOURCE_ICONS[provider],
        sources: connections.bySource(provider).map((c) => ({
          key: `conn:${c.id}`,
          name: c.name,
          icon: SOURCE_ICONS[provider],
          connected: c.connected,
          query: `connection_id=${c.id}`,
        })),
      })),
    ].filter((kind) => kind.sources.length)
);
const sources = computed(() => kinds.value.flatMap((kind) => kind.sources));

// How many photos each has, and its first one
const looks = reactive<Record<string, { count: number; cover?: string }>>({});

const look = async (source: Source) => {
  try {
    const { data } = await api.get(`/gallery/photos?${source.query}&limit=1`);
    const thumbnail = data.photos?.[0]?.thumbnail_url;
    looks[source.key] = {
      count: data.total || 0,
      cover:
        thumbnail &&
        `${thumbnail}?token=${encodeURIComponent(authStore.token || '')}`,
    };
  } catch (e) {
    // What was known of it still stands
    console.error('Failed to look into a photo source', e);
  }
};

const aboutOf = ({ key, connected }: Source) => {
  const count = looks[key]?.count;
  const about = [
    connected === false && 'not connected',
    count !== undefined &&
      (count === 0
        ? 'no photos yet'
        : `${count} ${count === 1 ? 'photo' : 'photos'}`),
  ]
    .filter(Boolean)
    .join(', ');
  return about.charAt(0).toUpperCase() + about.slice(1);
};

// Again each time the boxes come into view: another tab or an open source
// can have changed them
const shown = computed(() => props.active && !props.modelValue);
watch(
  () => (shown.value ? sources.value.map((s) => s.key).join() : ''),
  () => {
    if (shown.value) sources.value.forEach(look);
  },
  { immediate: true }
);

const row = ref<HTMLElement>();
watch(
  () => [props.modelValue, props.active, sources.value.length],
  async () => {
    await nextTick();
    row.value
      ?.querySelector('[aria-current]')
      ?.scrollIntoView?.({ block: 'nearest', inline: 'center' });
  },
  { immediate: true }
);
</script>

<style scoped>
.kinds {
  display: flex;
  flex-wrap: wrap;
  gap: 32px 40px;
}
.kind {
  width: 100%;
}
.boxes {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 20px 16px;
}
@media (min-width: 600px) {
  .kind {
    width: auto;
  }
  .boxes {
    display: flex;
    flex-wrap: wrap;
  }
  .box {
    width: 200px;
  }
}
.box {
  min-width: 0;
  text-align: start;
  cursor: pointer;
  background: none;
  border: 0;
  color: inherit;
  border-radius: 8px;
}
.box:focus-visible {
  outline: 2px solid rgb(var(--v-theme-primary));
  outline-offset: 4px;
}
.cover {
  display: flex;
  align-items: center;
  justify-content: center;
  aspect-ratio: 1;
  margin-bottom: 8px;
  border-radius: 8px;
  overflow: hidden;
  background: #e4e6e4;
  color: #767d7a;
}
.cover img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}
.chips {
  display: flex;
  gap: 8px;
  min-width: 0;
  overflow-x: auto;
  scrollbar-width: none;
}
</style>
