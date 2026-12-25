<template>
  <div>
    <!-- Gallery Content -->
    <div>
      <!-- Header with Stats and Actions -->
      <div
        class="d-flex flex-column flex-sm-row justify-space-between align-start align-sm-center ga-2 mb-4"
      >
        <div>
          <h2 class="text-h6" :class="{ 'text-capitalize': !activeConnection }">
            {{ galleryTitle }}
          </h2>
          <div class="text-caption text-grey">
            {{ galleryStore.totalPhotos }} photo{{
              galleryStore.totalPhotos !== 1 ? 's' : ''
            }}
            total
          </div>
          <div
            v-if="syncing"
            class="text-caption text-primary d-flex align-center ga-1 mt-1"
          >
            <v-progress-circular
              indeterminate
              size="14"
              width="2"
              color="primary"
            ></v-progress-circular>
            Syncing…
          </div>
        </div>
        <div class="d-flex flex-wrap ga-2">
          <v-btn
            v-if="galleryStore.source === 'gallery'"
            color="primary"
            variant="flat"
            height="40"
            :loading="galleryStore.loading"
            :disabled="galleryStore.loading"
            prepend-icon="mdi-upload"
            @click="triggerUpload"
          >
            {{
              selectedAlbum
                ? `Upload to ${selectedAlbum.name}`
                : 'Upload Photos'
            }}
          </v-btn>
          <input
            ref="uploadInput"
            type="file"
            accept="image/*"
            multiple
            class="d-none"
            @change="onFilesSelected"
          />
          <!-- Google: the picker imports into the account being viewed. -->
          <v-btn
            v-if="galleryStore.source === 'google_photos'"
            color="primary"
            variant="flat"
            height="40"
            :loading="galleryStore.loading"
            :disabled="galleryStore.loading"
            prepend-icon="mdi-google"
            @click="startPicker"
          >
            Add Photos via Google
          </v-btn>
          <v-btn
            v-if="galleryStore.photos.length > 0 && !selecting"
            variant="outlined"
            height="40"
            prepend-icon="mdi-checkbox-multiple-marked-outline"
            @click="selecting = true"
          >
            Select
          </v-btn>
          <slot name="actions"></slot>
        </div>
      </div>

      <!-- Notification -->
      <v-alert
        v-if="galleryStore.importMessage"
        :type="
          galleryStore.importMessage.includes('Error') ||
          galleryStore.importMessage.includes('Failed')
            ? 'error'
            : 'success'
        "
        variant="tonal"
        class="mb-4"
        density="compact"
        closable
        @click:close="galleryStore.importMessage = ''"
      >
        {{ galleryStore.importMessage }}
      </v-alert>

      <!-- Last sync failure (from the source's sync-status endpoint) -->
      <v-alert
        v-if="syncError && syncError !== dismissedSyncError && !syncing"
        type="error"
        variant="tonal"
        class="mb-4"
        density="compact"
        closable
        @click:close="dismissedSyncError = syncError"
      >
        Last sync failed: {{ syncError }}
      </v-alert>

      <!-- Album Chips (Immich / Synology) -->
      <div
        v-if="showAlbumChips && albumChips.length > 0"
        class="d-flex align-center flex-wrap ga-2 mb-4"
      >
        <v-chip
          :color="galleryStore.album === null ? 'primary' : undefined"
          :variant="galleryStore.album === null ? 'flat' : 'outlined'"
          @click="selectAlbum(null)"
        >
          All
        </v-chip>
        <v-chip
          v-for="album in albumChips"
          :key="album.id"
          :color="galleryStore.album === album.id ? 'primary' : undefined"
          :variant="galleryStore.album === album.id ? 'flat' : 'outlined'"
          @click="selectAlbum(album.id)"
        >
          {{ album.name
          }}<span v-if="album.asset_count != null" class="ml-1 text-caption"
            >({{ album.asset_count }})</span
          >
        </v-chip>
      </div>

      <!-- What to do with the photos selected -->
      <v-sheet
        v-if="selecting"
        class="selection-bar d-flex align-center flex-wrap ga-2 mb-4 py-2"
        role="toolbar"
        aria-label="Selected photos"
      >
        <span class="text-body-2 mr-2">{{ selected.length }} selected</span>
        <v-btn variant="text" size="small" @click="toggleShown">
          {{ allShownSelected ? 'Select none' : 'Select all on this page' }}
        </v-btn>
        <v-spacer />
        <v-btn
          v-if="galleryStore.source === 'gallery' && albumChips.length > 0"
          variant="outlined"
          size="small"
          prepend-icon="mdi-folder-move-outline"
          :disabled="selected.length === 0"
          @click="requestMovePhotos(selected)"
        >
          Move to album
        </v-btn>
        <v-btn
          color="error"
          variant="outlined"
          size="small"
          prepend-icon="mdi-delete"
          :disabled="selected.length === 0"
          @click="requestDeletePhotos(selected)"
        >
          Delete
        </v-btn>
        <v-btn variant="text" size="small" @click="stopSelecting">
          Cancel
        </v-btn>
      </v-sheet>

      <!-- Loading Spinner -->
      <div
        v-if="galleryStore.loading"
        class="d-flex justify-center align-center pa-10"
      >
        <v-progress-circular
          indeterminate
          color="primary"
        ></v-progress-circular>
      </div>

      <!-- Photo Grid -->
      <v-row v-else-if="galleryStore.photos.length > 0">
        <v-col
          v-for="photo in galleryStore.photos"
          :key="photo.id"
          class="v-col-6 v-col-sm-4 v-col-md-3 v-col-lg-custom"
        >
          <v-card
            variant="outlined"
            class="position-relative photo-card"
            :class="{ selected: selecting && selected.includes(photo.id) }"
            @click="selecting ? toggle(photo.id) : openPushDialog(photo.id)"
          >
            <v-img
              :src="getThumbnailUrl(photo.thumbnail_url)"
              :lazy-src="getThumbnailUrl(photo.thumbnail_url)"
              aspect-ratio="1"
              contain
              class="bg-grey-lighten-3 rounded"
            >
              <template v-slot:placeholder>
                <div class="d-flex align-center justify-center fill-height">
                  <v-progress-circular
                    color="grey-lighten-4"
                    indeterminate
                  ></v-progress-circular>
                </div>
              </template>
            </v-img>
            <v-checkbox-btn
              v-if="selecting"
              :model-value="selected.includes(photo.id)"
              class="select-box"
              color="primary"
              aria-label="Select photo"
              @click.stop
              @update:model-value="toggle(photo.id)"
            />
            <div v-if="!selecting" class="delete-hotspot">
              <v-btn
                icon="mdi-delete"
                size="x-small"
                color="error"
                class="delete-overlay"
                title="Delete photo"
                aria-label="Delete photo"
                @click.stop="requestDeletePhotos([photo.id])"
              />
            </div>
            <div
              v-if="
                !selecting &&
                galleryStore.source === 'gallery' &&
                albumChips.length > 0
              "
              class="move-hotspot"
            >
              <v-btn
                icon="mdi-folder-move-outline"
                size="x-small"
                color="primary"
                class="delete-overlay"
                title="Move to album"
                aria-label="Move to album"
                @click.stop="requestMovePhotos([photo.id])"
              />
            </div>
          </v-card>
        </v-col>
      </v-row>

      <!-- Delete Image Dialog -->
      <v-dialog v-model="deleteDialog.show" max-width="400">
        <v-card>
          <v-card-title>
            <v-icon icon="mdi-delete" color="error" class="mr-2" />
            {{
              deleteDialog.ids.length > 1
                ? `Delete ${deleteDialog.ids.length} photos?`
                : 'Delete photo?'
            }}
          </v-card-title>
          <v-card-text>
            <div class="mb-3">
              {{
                SYNCING_SOURCES.includes(galleryStore.source)
                  ? 'Removed from this server only. A sync brings back what is still in a synced album.'
                  : "This can't be undone."
              }}
            </div>
            <div v-if="deletedPhoto" class="d-flex justify-center">
              <img
                :src="getThumbnailUrl(deletedPhoto.thumbnail_url)"
                alt=""
                class="confirm-thumb"
              />
            </div>
          </v-card-text>
          <v-card-actions>
            <v-spacer />
            <v-btn variant="text" @click="deleteDialog.show = false">
              Cancel
            </v-btn>
            <v-btn
              color="error"
              :loading="deleteDialog.loading"
              @click="confirmDeletePhotos"
            >
              Delete
            </v-btn>
          </v-card-actions>
        </v-card>
      </v-dialog>

      <!-- Move to album (gallery only) -->
      <v-dialog v-model="moveDialog.show" max-width="400">
        <v-card>
          <v-card-title>
            <v-icon icon="mdi-folder-move-outline" class="mr-2" />
            {{
              moveDialog.ids.length > 1
                ? `Move ${moveDialog.ids.length} photos to album`
                : 'Move to album'
            }}
          </v-card-title>
          <v-card-text>
            <v-radio-group v-model="moveDialog.albumId" hide-details>
              <v-radio label="No album" :value="0"></v-radio>
              <v-radio
                v-for="album in albumChips"
                :key="album.id"
                :label="album.name"
                :value="album.id"
              ></v-radio>
            </v-radio-group>
          </v-card-text>
          <v-card-actions>
            <v-spacer />
            <v-btn variant="text" @click="moveDialog.show = false">
              Cancel
            </v-btn>
            <v-btn
              color="primary"
              :loading="moveDialog.loading"
              @click="confirmMovePhotos"
            >
              Move
            </v-btn>
          </v-card-actions>
        </v-card>
      </v-dialog>

      <!-- Push Dialog -->
      <v-dialog v-model="pushDialog.show" max-width="400">
        <v-card>
          <v-card-title>Push to Device</v-card-title>
          <v-card-text>
            <div v-if="loadingDevices" class="d-flex justify-center pa-4">
              <v-progress-circular indeterminate></v-progress-circular>
            </div>
            <div v-else-if="devices.length === 0">
              No frames yet. Add one in the Frames tab.
            </div>
            <div v-else>
              <v-radio-group v-model="pushDialog.selectedDevice" hide-details>
                <v-radio v-for="dev in devices" :key="dev.id" :value="dev.id">
                  <template #label>
                    {{ dev.name }} ({{ dev.host }})
                    <v-chip
                      v-if="dev.auth_required"
                      size="x-small"
                      color="warning"
                      variant="flat"
                      class="ml-2"
                      prepend-icon="mdi-lock-alert"
                    >
                      Password required
                    </v-chip>
                  </template>
                </v-radio>
              </v-radio-group>

              <v-alert
                v-if="pushDialog.error"
                type="error"
                variant="tonal"
                density="compact"
                class="mt-4"
                closable
                @click:close="pushDialog.error = ''"
              >
                {{ pushDialog.error }}
              </v-alert>
            </div>
          </v-card-text>
          <v-card-actions>
            <v-spacer></v-spacer>
            <v-btn variant="text" @click="pushDialog.show = false"
              >Cancel</v-btn
            >
            <v-btn
              color="primary"
              :disabled="!pushDialog.selectedDevice"
              :loading="pushDialog.loading"
              @click="confirmPush"
            >
              Push
            </v-btn>
          </v-card-actions>
        </v-card>
      </v-dialog>

      <!-- Pagination Controls -->
      <div
        v-if="galleryStore.totalPhotos > galleryStore.limit"
        class="d-flex justify-center mt-6"
      >
        <v-pagination
          v-model="galleryStore.page"
          :length="galleryStore.totalPages"
          :total-visible="5"
          rounded="circle"
          @update:model-value="galleryStore.fetchPhotos"
        ></v-pagination>
      </div>

      <!-- Empty State -->
      <div
        v-if="!galleryStore.loading && galleryStore.totalPhotos === 0"
        class="text-center py-10"
      >
        <v-icon
          icon="mdi-image-off-outline"
          size="64"
          color="grey-lighten-1"
          class="mb-4"
        ></v-icon>
        <h3 class="text-h6 text-grey-darken-1 mb-2">No photos</h3>
        <p class="text-body-2 text-grey mb-4">
          <span v-if="galleryStore.source === 'google_photos'">
            Get started by adding photos from Google Photos.
          </span>
          <span v-else-if="galleryStore.source === 'gallery' && selectedAlbum">
            This album is empty. Upload photos into it, or move some here with
            the folder button on a photo.
          </span>
          <span v-else-if="galleryStore.source === 'gallery'">
            Upload photos here, or send them to your Telegram bot.
          </span>
          <span v-else-if="ALBUM_SOURCES.includes(galleryStore.source)">
            Choose the albums to sync below and click <b>Sync Now</b> to import
            photos.
          </span>
          <span
            v-else-if="
              galleryStore.source === 'unsplash' ||
              galleryStore.source === 'pexels'
            "
          >
            Add some search topics below and click <b>Sync Now</b> to import
            photos.
          </span>
        </p>
        <v-btn
          v-if="galleryStore.source === 'google_photos'"
          color="primary"
          prepend-icon="mdi-plus"
          @click="startPicker"
        >
          Add Photos
        </v-btn>
        <v-btn
          v-else-if="galleryStore.source === 'gallery'"
          color="primary"
          prepend-icon="mdi-upload"
          @click="triggerUpload"
        >
          Upload Photos
        </v-btn>
      </div>
    </div>
  </div>
</template>

<style scoped>
.photo-card {
  cursor: pointer;
  transition:
    transform 0.2s,
    box-shadow 0.2s;
}

.photo-card:hover {
  transform: translateY(-2px);
  box-shadow: 0 4px 12px rgba(0, 0, 0, 0.15);
}

.photo-card.selected {
  outline: 3px solid rgb(var(--v-theme-primary));
  outline-offset: -1px;
}

/* Stays in sight while the page is scrolled for more photos */
.selection-bar {
  position: sticky;
  top: var(--v-layout-top, 0);
  z-index: 3;
}

.select-box {
  position: absolute;
  top: 4px;
  left: 4px;
  z-index: 1;
  background: rgb(var(--v-theme-surface));
  border-radius: 50%;
}

.delete-hotspot {
  position: absolute;
  top: 0;
  right: 0;
  width: 48px;
  height: 48px;
  z-index: 1;
}

.move-hotspot {
  position: absolute;
  top: 0;
  left: 0;
  width: 48px;
  height: 48px;
  z-index: 1;
}

.delete-overlay {
  position: absolute;
  top: 4px;
  right: 4px;
  opacity: 0;
  transition: opacity 0.2s;
}

.move-hotspot .delete-overlay {
  right: auto;
  left: 4px;
}

/* Reveal the button as soon as the thumbnail itself is hovered or focused,
   not only its top-right corner (which nobody found). */
.photo-card:hover .delete-overlay,
.photo-card:focus-within .delete-overlay,
.delete-overlay:focus-visible {
  opacity: 1;
}

/* Touch screens have no hover: keep the button visible, with a larger target. */
@media (hover: none) {
  .photo-card .delete-overlay {
    opacity: 0.92;
    width: 36px;
    height: 36px;
  }
}

.confirm-thumb {
  max-width: 100%;
  max-height: 60vh;
  display: block;
}

@media (min-width: 1280px) {
  .v-col-lg-custom {
    flex: 0 0 16.6667%;
    max-width: 16.6667%;
  }
}
</style>

<style>
/* Their overflow: hidden would keep the bar from sticking to the window */
.v-window:has(.selection-bar),
.v-card:has(.selection-bar) {
  overflow: clip;
}
</style>

<script setup lang="ts">
import { onMounted, onUnmounted, ref, reactive, computed, watch } from 'vue';
import { useAuthStore } from '../stores/auth';
import { useGalleryStore } from '../stores/gallery';
import {
  ALBUM_SOURCES,
  SYNCING_SOURCES,
  useConnectionsStore,
} from '../stores/connections';
import { api, listDevices, pushToDevice, type Device } from '../api';
import { useFramePasswordPrompt } from '../composables/useFramePasswordPrompt';
import { isFrameAuthRefusal } from '../utils/frameAuth';
import { getApiError } from '../utils/errors';
import { newestAlbumsFirst } from '../utils/albums';

const authStore = useAuthStore();
const galleryStore = useGalleryStore();
const connectionsStore = useConnectionsStore();
const { promptFramePassword } = useFramePasswordPrompt();

// The connection being viewed, when the source is one (the gallery shows a
// connection-backed source one connection at a time).
const activeConnection = computed(() =>
  galleryStore.connectionId != null
    ? connectionsStore.byId(galleryStore.connectionId)
    : undefined
);
const galleryTitle = computed(() =>
  activeConnection.value
    ? activeConnection.value.name
    : galleryStore.source === 'gallery'
      ? 'Gallery'
      : `${galleryStore.source.replace('_', ' ')} Gallery`
);

// Google: import into the account being viewed.
const startPicker = () =>
  galleryStore.startPicker(galleryStore.connectionId ?? undefined);

// Album chips (shown for the syncing sources and the gallery).
const albumChips = ref<any[]>([]);

// Sources whose photos are grouped in albums (topic sources' synced topics
// behave exactly like albums; the gallery's albums are the user's folders).
const showAlbumChips = computed(
  () =>
    SYNCING_SOURCES.includes(galleryStore.source) ||
    galleryStore.source === 'gallery'
);
const selectedAlbum = computed(() =>
  galleryStore.album != null
    ? albumChips.value.find((a: any) => a.id === galleryStore.album)
    : undefined
);

const fetchAlbumChips = async () => {
  if (!showAlbumChips.value) {
    albumChips.value = [];
    return;
  }
  try {
    const scope =
      galleryStore.connectionId != null
        ? `connection_id=${galleryStore.connectionId}`
        : `source=${galleryStore.source}`;
    const res = await api.get(`/albums?${scope}&synced=true`);
    // Only show albums that currently have photos — hide ones emptied
    // upstream. A gallery album is shown empty: it is a folder to fill.
    const albums = res.data || [];
    albumChips.value = newestAlbumsFirst(
      galleryStore.source === 'gallery'
        ? albums
        : albums.filter((a: any) => (a.asset_count ?? 0) > 0)
    );
  } catch (e) {
    console.error('Failed to fetch album chips', e);
    albumChips.value = [];
  }
};

const selectAlbum = (id: number | null) => {
  galleryStore.setAlbum(id);
};

// When the viewed source or connection changes, reset album selection and
// refetch chips.
watch(
  () => [galleryStore.source, galleryStore.connectionId],
  () => {
    prevSyncing = false;
    syncError.value = '';
    dismissedSyncError.value = '';
    fetchAlbumChips();
    checkSyncStatus();
  }
);

// --- Auto-refresh while a background sync is running ---
const syncing = ref(false);
// Failure message of the source's most recent sync run ("" on success), from
// the sync-status endpoint. Without it a failed sync silently looks like
// "0 new photos" (issue #44). Dismissing hides that message until it changes.
const syncError = ref('');
const dismissedSyncError = ref('');
let syncPollTimer: number | null = null;
let prevSyncing = false;

// Sync state of the connection being viewed. Without one (a source viewed as
// a whole) the status of every connection of that type is folded into one:
// any running; errors joined, named by connection when there is more than one.
const fetchSyncStatus = async (): Promise<{
  running: boolean;
  last_error: string;
} | null> => {
  const source = galleryStore.source;
  if (!SYNCING_SOURCES.includes(source)) return null;
  if (galleryStore.connectionId != null) {
    return connectionsStore.syncStatus(galleryStore.connectionId);
  }
  const conns = (await api.get(`/connections?source=${source}`)).data || [];
  const statuses = await Promise.all(
    conns.map(async (c: any) => {
      const res = await api.get(`/connections/${c.id}/sync-status`);
      return { name: c.name, ...res.data };
    })
  );
  const errors = statuses
    .filter((st: any) => typeof st.last_error === 'string' && st.last_error)
    .map((st: any) =>
      statuses.length > 1 ? `${st.name}: ${st.last_error}` : st.last_error
    );
  return {
    running: statuses.some((st: any) => !!st.running),
    last_error: errors.join('; '),
  };
};

const checkSyncStatus = async () => {
  if (!SYNCING_SOURCES.includes(galleryStore.source)) {
    syncing.value = false;
    prevSyncing = false;
    syncError.value = '';
    return;
  }
  try {
    const status = await fetchSyncStatus();
    if (!status) return;
    const running = status.running;
    syncError.value = status.last_error;
    // Refresh while syncing (new photos appear) and once more right after it
    // finishes, so the gallery + album counts stay current without a manual reload.
    if (running || prevSyncing) {
      await galleryStore.fetchPhotos();
      await fetchAlbumChips();
      // The connection card's "N photos synced" too.
      if (galleryStore.connectionId != null) {
        await connectionsStore.fetchCount(galleryStore.connectionId);
      }
    }
    syncing.value = running;
    prevSyncing = running;
  } catch {
    // ignore transient errors
  }
};

// Settings bumps refreshSignal right after a sync/delete is triggered, so we
// detect it immediately instead of waiting for the next background poll.
watch(
  () => galleryStore.refreshSignal,
  () => {
    // A sync or delete just happened — refetch immediately (a delete is instant
    // and has no sync status to poll, so we can't rely on checkSyncStatus alone)...
    galleryStore.fetchPhotos();
    fetchAlbumChips();
    // ...then poll in case a background sync is still importing more photos.
    syncing.value = true;
    prevSyncing = true;
    checkSyncStatus();
  }
);

// --- Selecting photos, kept over the pages of what is viewed ---
const selecting = ref(false);
const selected = ref<number[]>([]);
const shownIds = computed<number[]>(() =>
  galleryStore.photos.map((p: any) => p.id)
);
const allShownSelected = computed(
  () =>
    shownIds.value.length > 0 &&
    shownIds.value.every((id) => selected.value.includes(id))
);
const toggle = (id: number) => {
  selected.value = selected.value.includes(id)
    ? selected.value.filter((x) => x !== id)
    : [...selected.value, id];
};
const toggleShown = () => {
  selected.value = allShownSelected.value
    ? []
    : [...new Set([...selected.value, ...shownIds.value])];
};
const stopSelecting = () => {
  selecting.value = false;
  selected.value = [];
};
watch(
  // The last changes when photos may have been deleted elsewhere on the page
  () => [
    galleryStore.source,
    galleryStore.connectionId,
    galleryStore.album,
    galleryStore.refreshSignal,
  ],
  stopSelecting
);

const uploadInput = ref<HTMLInputElement | null>(null);

const triggerUpload = () => {
  uploadInput.value?.click();
};

const onFilesSelected = async (e: Event) => {
  const target = e.target as HTMLInputElement;
  if (!target.files || target.files.length === 0) return;
  // Uploads land in the album being viewed, or unfiled under "All".
  await galleryStore.uploadFiles(target.files, '', galleryStore.album);
  target.value = '';
  await fetchAlbumChips();
};

// Move gallery photos into another album (or out of every album).
const moveDialog = reactive({
  show: false,
  ids: [] as number[],
  albumId: 0,
  loading: false,
});
const requestMovePhotos = (ids: number[]) => {
  moveDialog.ids = [...ids];
  moveDialog.albumId = galleryStore.album ?? 0;
  moveDialog.show = true;
};
const confirmMovePhotos = async () => {
  moveDialog.loading = true;
  try {
    await galleryStore.setPhotosAlbum(
      moveDialog.ids,
      moveDialog.albumId || null
    );
    stopSelecting();
    moveDialog.show = false;
    await fetchAlbumChips();
  } catch (e) {
    moveDialog.show = false;
    galleryStore.importMessage =
      'Failed to move: ' + getApiError(e, 'unknown error');
  } finally {
    moveDialog.loading = false;
  }
};

const deleteDialog = reactive({
  show: false,
  ids: [] as number[],
  loading: false,
});
// Shown when it is the only one
const deletedPhoto = computed(() =>
  deleteDialog.ids.length === 1
    ? galleryStore.photos.find((p: any) => p.id === deleteDialog.ids[0])
    : undefined
);

const requestDeletePhotos = (ids: number[]) => {
  deleteDialog.ids = [...ids];
  deleteDialog.show = true;
};

const confirmDeletePhotos = async () => {
  deleteDialog.loading = true;
  try {
    await galleryStore.deletePhotos(deleteDialog.ids);
    stopSelecting();
    deleteDialog.show = false;
    await fetchAlbumChips();
  } catch (e) {
    deleteDialog.show = false;
    galleryStore.importMessage =
      'Failed to delete: ' + getApiError(e, 'unknown error');
  } finally {
    deleteDialog.loading = false;
  }
};

// Push Dialog State
const devices = ref<Device[]>([]);
const loadingDevices = ref(false);
const pushDialog = reactive({
  show: false,
  imageId: 0,
  selectedDevice: null as number | null,
  loading: false,
  error: '',
});

// The frame last pushed to, kept over a reload
const SESSION_KEY_PREFERRED_DEVICE = 'photoframe_preferred_device';

const openPushDialog = async (imageId: number) => {
  pushDialog.imageId = imageId;
  pushDialog.error = ''; // Clear previous error

  pushDialog.show = true;
  loadingDevices.value = true;

  try {
    const list = await listDevices();
    devices.value = list;

    const last = Number(sessionStorage.getItem(SESSION_KEY_PREFERRED_DEVICE));
    const preselected =
      list.find((d: Device) => d.id === last) ??
      (list.length === 1 ? list[0] : undefined);
    pushDialog.selectedDevice = preselected?.id ?? null;
  } catch (e) {
    console.error(e);
    pushDialog.error = 'Failed to load devices';
  } finally {
    loadingDevices.value = false;
  }
};

const confirmPush = async () => {
  if (!pushDialog.selectedDevice) return;

  pushDialog.error = ''; // Clear previous error

  sessionStorage.setItem(
    SESSION_KEY_PREFERRED_DEVICE,
    String(pushDialog.selectedDevice)
  );

  pushDialog.loading = true;
  try {
    await pushToDevice(pushDialog.selectedDevice, pushDialog.imageId);
    galleryStore.importMessage = 'Image pushed to device successfully';
    pushDialog.show = false;
  } catch (e: any) {
    if (isFrameAuthRefusal(e)) {
      // The frame wants its password. The server has just recorded the
      // refusal: reload the list so its chip shows -- and stays, on "Not
      // now" -- then ask, and push again once the password is in.
      pushDialog.loading = false;
      try {
        devices.value = await listDevices();
      } catch {
        // The chip can wait for the next load; the prompt cannot.
      }
      const refused = devices.value.find(
        (d) => d.id === pushDialog.selectedDevice
      );
      if (refused && (await promptFramePassword(refused)).saved) {
        await confirmPush();
        return;
      }
    }
    pushDialog.error = getApiError(e, 'Failed to push image');
    // Keep dialog open to show error
  } finally {
    pushDialog.loading = false;
  }
};

const getThumbnailUrl = (url: string) => {
  const token = authStore.token;
  if (!token) return url;
  // If url already has params, append with &
  const separator = url.includes('?') ? '&' : '?';
  return `${url}${separator}token=${token}`;
};

onMounted(async () => {
  // store.fetchSettings() is called by parent (Settings.vue) or app init.
  // Calling it here triggers a loading state loop if this component is mounted inside Settings.vue
  galleryStore.fetchPhotos();
  fetchAlbumChips();
  checkSyncStatus();
  syncPollTimer = window.setInterval(checkSyncStatus, 6000);
  if (!connectionsStore.loaded) connectionsStore.fetch();
});

onUnmounted(() => {
  if (syncPollTimer != null) {
    window.clearInterval(syncPollTimer);
    syncPollTimer = null;
  }
});
</script>
