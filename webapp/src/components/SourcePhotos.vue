<template>
  <div>
    <v-alert v-if="failed" type="error" variant="tonal" density="compact">
      Couldn't load the photos.
      <template #append>
        <v-btn size="small" variant="text" @click="more">Try again</v-btn>
      </template>
    </v-alert>
    <div
      v-else-if="!loading && !photos.length"
      class="text-body-2 text-medium-emphasis text-center py-6"
    >
      No photos here yet
    </div>
    <div class="photos">
      <button
        v-for="photo in photos"
        :key="photo.id"
        type="button"
        class="photo"
        :aria-label="photo.caption || 'Show this photo'"
        @click="emit('pick', photo)"
      >
        <img :src="thumbnailOf(photo)" alt="" loading="lazy" />
      </button>
    </div>
    <div class="d-flex justify-center mt-4">
      <v-progress-circular
        v-if="loading"
        indeterminate
        color="primary"
      ></v-progress-circular>
      <v-btn v-else-if="photos.length < total" variant="tonal" @click="more">
        Show more
      </v-btn>
    </div>
  </div>
</template>

<script setup lang="ts">
// The photos a frame picks from, the newest first.
import { computed, ref, watch } from 'vue';
import { api, type PhotoChoice } from '../api';
import { useAuthStore } from '../stores/auth';

export interface SourcePhoto {
  id: number;
  thumbnail_url: string;
  caption?: string;
}
const props = defineProps<{ of: PhotoChoice }>();
const emit = defineEmits<{ pick: [SourcePhoto] }>();

const LIMIT = 48;
const photos = ref<SourcePhoto[]>([]);
const total = ref(0);
const loading = ref(false);
const failed = ref(false);

const authStore = useAuthStore();
const thumbnailOf = (photo: SourcePhoto) =>
  `${photo.thumbnail_url}?token=${encodeURIComponent(authStore.token || '')}`;

const query = computed(() => {
  const { source, connection_id, album_ids } = props.of;
  return new URLSearchParams({
    source,
    ...(connection_id && { connection_id: String(connection_id) }),
    ...(album_ids?.length && { album: album_ids.join() }),
  }).toString();
});

let asked = 0;
let offset = 0;
const more = async () => {
  const mine = ++asked;
  failed.value = false;
  loading.value = true;
  try {
    const { data } = await api.get(
      `/gallery/photos?${query.value}&limit=${LIMIT}&offset=${offset}`
    );
    if (mine !== asked) return;
    const got: SourcePhoto[] = data.photos || [];
    offset += got.length;
    // Photos added meanwhile move the others along
    const known = new Set(photos.value.map((p) => p.id));
    photos.value.push(...got.filter((p) => !known.has(p.id)));
    total.value = got.length ? data.total || 0 : photos.value.length;
  } catch (e) {
    if (mine !== asked) return;
    console.error('Failed to load the photos of a source', e);
    failed.value = true;
  } finally {
    if (mine === asked) loading.value = false;
  }
};
watch(
  query,
  () => {
    photos.value = [];
    total.value = offset = 0;
    void more();
  },
  { immediate: true }
);
</script>

<style scoped>
.photos {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(104px, 1fr));
  gap: 6px;
}
.photo {
  aspect-ratio: 1;
  padding: 0;
  overflow: hidden;
  cursor: pointer;
  background: #e4e6e4;
  border: 0;
  border-radius: 6px;
}
.photo:focus-visible {
  outline: 2px solid rgb(var(--v-theme-primary));
  outline-offset: 2px;
}
.photo img {
  display: block;
  width: 100%;
  height: 100%;
  object-fit: cover;
}
</style>
