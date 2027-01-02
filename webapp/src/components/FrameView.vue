<template>
  <div class="frame-view">
    <div class="d-flex align-center ga-2 mb-4">
      <v-btn
        variant="text"
        class="flex-shrink-0 px-2"
        prepend-icon="mdi-arrow-left"
        :disabled="saving"
        @click="emit('close')"
      >
        All frames
      </v-btn>
      <v-spacer />
      <v-btn
        v-if="device.bt_wake_ready"
        variant="text"
        color="primary"
        prepend-icon="mdi-bluetooth"
        title="Wake via server Bluetooth"
        :loading="waking"
        @click="emit('wake')"
        >Wake</v-btn
      >
      <v-btn
        variant="tonal"
        prepend-icon="mdi-cog"
        :disabled="saving"
        @click="emit('edit')"
      >
        Settings
      </v-btn>
    </div>

    <div class="columns">
      <div class="frame">
        <FramePicture
          class="hung"
          :src="picture"
          :alt="picture ? `The picture on ${device.name}` : ''"
          :shape="shapeOf(device)"
        />
        <h2 class="text-h6 name">{{ device.name }}</h2>
        <FrameFacts
          :device="device"
          class="text-body-2 text-medium-emphasis mt-1"
        />
        <v-btn
          v-if="device.auth_required"
          class="mt-3"
          color="warning"
          variant="tonal"
          size="small"
          prepend-icon="mdi-lock-alert"
          title="The frame refuses the server's password. Click to enter it."
          @click="emit('password')"
          >Password required</v-btn
        >
      </div>

      <v-card variant="flat" border class="shows">
        <v-card-text>
          <div class="d-flex align-center ga-2 mb-3">
            <h3 class="text-subtitle-1 font-weight-medium">
              What this frame shows
            </h3>
            <v-spacer />
            <v-btn
              v-if="state === 'ready' && (served || canSave)"
              color="primary"
              variant="flat"
              :disabled="!canSave"
              :loading="saving"
              @click="emit('save')"
              >Save</v-btn
            >
          </div>

          <div v-if="state === 'loading'" class="d-flex justify-center pa-10">
            <v-progress-circular
              indeterminate
              color="primary"
            ></v-progress-circular>
          </div>
          <v-alert
            v-else-if="state === 'failed'"
            type="error"
            variant="tonal"
            density="compact"
          >
            Couldn't load what this frame shows.
            <template #append>
              <v-btn size="small" variant="text" @click="emit('retry')"
                >Try again</v-btn
              >
            </template>
          </v-alert>
          <template v-else>
            <div
              v-if="schedules.length > 1"
              class="d-flex flex-wrap ga-2 mb-4"
              role="group"
              aria-label="Schedules"
            >
              <v-chip
                v-for="(one, i) in schedules"
                :key="i"
                :color="i === schedule ? 'primary' : undefined"
                :variant="i === schedule ? 'flat' : 'outlined'"
                role="button"
                :aria-pressed="i === schedule"
                :disabled="saving"
                @click="emit('update:schedule', i)"
              >
                {{ one.when }}: {{ one.shows }}
              </v-chip>
            </div>
            <p v-if="!autoRotate" class="text-body-2 text-medium-emphasis mb-4">
              Auto rotate is off: its picture changes only when you show it
              another one.
            </p>
            <div v-if="served" :inert="saving"><slot></slot></div>
            <div v-else class="text-body-2 text-medium-emphasis">
              <p class="mb-3">{{ note }}</p>
              <v-btn variant="tonal" @click="emit('edit')"
                >Change in settings</v-btn
              >
            </div>

            <template v-if="photos">
              <v-divider class="my-5" />
              <h3 class="text-subtitle-1 font-weight-medium">
                {{ onPage ? 'Photos for this page' : 'Photos it picks from' }}
              </h3>
              <p class="text-body-2 text-medium-emphasis mb-3">
                Choose one to show it now.
              </p>
              <SourcePhotos :of="photos" @pick="pick" />
            </template>
          </template>
        </v-card-text>
      </v-card>
    </div>

    <ShowOnFrameDialog
      v-if="picked"
      v-model="showing"
      :src="srcOf(picked)"
      :photo="() => picked!.id"
      :image="picked.id"
      :frame="device.id"
      fixed
      @shown="emit('shown')"
    />
  </div>
</template>

<script setup lang="ts">
// One frame: its picture, and what it shows with the photos there are for it.
// The default slot is where that is chosen.
import { computed, ref } from 'vue';
import type { Device, PhotoChoice } from '../api';
import { useAuthStore } from '../stores/auth';
import { pictureOf, shapeOf } from '../utils/framePicture';
import FrameFacts from './FrameFacts.vue';
import FramePicture from './FramePicture.vue';
import ShowOnFrameDialog from './ShowOnFrameDialog.vue';
import SourcePhotos, { type SourcePhoto } from './SourcePhotos.vue';

const props = defineProps<{
  device: Device;
  waking?: boolean;
  state: 'loading' | 'ready' | 'failed';
  // When each schedule is, and what it shows
  schedules: { when: string; shows: string }[];
  // The one looked at
  schedule: number;
  autoRotate: boolean;
  // Whether what that shows is chosen here, and else what it does show
  served: boolean;
  note?: string;
  photos?: PhotoChoice;
  onPage?: boolean;
  canSave: boolean;
  saving: boolean;
}>();
const emit = defineEmits<{
  close: [];
  edit: [];
  wake: [];
  password: [];
  retry: [];
  save: [];
  shown: [];
  'update:schedule': [number];
}>();

const authStore = useAuthStore();
const picture = computed(() => pictureOf(props.device, authStore.token));

const picked = ref<SourcePhoto>();
const showing = ref(false);
const pick = (photo: SourcePhoto) => {
  picked.value = photo;
  showing.value = true;
};
// As large as it is drawn
const srcOf = (photo: SourcePhoto) =>
  `${photo.thumbnail_url}?size=large&token=${encodeURIComponent(authStore.token || '')}`;
</script>

<style scoped>
.columns {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  align-items: start;
  gap: 24px;
}
.frame .hung {
  --longest: 280px;
  height: auto;
  margin-bottom: 24px;
}
.name {
  overflow-wrap: anywhere;
}
@media (min-width: 960px) {
  .columns {
    grid-template-columns: 340px minmax(0, 1fr);
  }
  .frame {
    position: sticky;
    top: 64px;
  }
}
</style>
