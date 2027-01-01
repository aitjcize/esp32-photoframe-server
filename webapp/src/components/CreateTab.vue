<template>
  <v-card>
    <v-card-text v-if="!providers.length && !picture" class="text-center py-10">
      <v-icon
        icon="mdi-creation"
        size="64"
        color="grey-lighten-1"
        class="mb-4"
      ></v-icon>
      <h3 class="text-h6 mb-2">Describe a picture for your frame</h3>
      <p class="text-body-2 text-medium-emphasis mb-4">
        OpenAI or Google Gemini makes it, with an API key of yours. They may
        charge you for each picture.
      </p>
      <v-btn color="primary" @click="emit('keys')">Add an API key</v-btn>
    </v-card-text>
    <v-card-text v-else>
      <v-row>
        <v-col cols="12" md="6">
          <v-textarea
            v-model="wanted.prompt"
            label="Prompt"
            placeholder="Describe a picture, or start from an example"
            variant="outlined"
            rows="4"
            auto-grow
            hide-details
            @update:model-value="replaced = null"
          >
            <template v-if="replaced !== null" #append-inner>
              <v-btn
                icon="mdi-undo"
                size="small"
                variant="text"
                density="comfortable"
                aria-label="Back to my own words"
                title="Back to my own words"
                @click="undo"
              ></v-btn>
            </template>
          </v-textarea>
          <div
            class="d-flex flex-wrap align-center ga-2 mt-3 mb-5"
            role="group"
            aria-label="Examples"
          >
            <span class="text-caption text-medium-emphasis">Examples</span>
            <v-chip
              v-for="(prompt, name) in EXAMPLE_PROMPTS"
              :key="name"
              size="small"
              @click="take(prompt)"
              >{{ name }}</v-chip
            >
          </div>
          <v-select
            v-if="devices.length"
            v-model="wanted.frame"
            :items="frames"
            label="For"
            variant="outlined"
            density="compact"
            hide-details
            class="mb-4"
          ></v-select>
          <v-btn-toggle
            v-if="!frame"
            v-model="wanted.orientation"
            mandatory
            aria-label="Orientation"
            color="primary"
            variant="outlined"
            density="compact"
            divided
            class="mb-4"
          >
            <v-btn value="landscape">Landscape</v-btn>
            <v-btn value="portrait">Portrait</v-btn>
          </v-btn-toggle>
          <v-select
            v-if="providers.length > 1"
            :model-value="provider"
            :items="providers"
            label="AI provider"
            variant="outlined"
            density="compact"
            hide-details
            class="mb-4"
            @update:model-value="use"
          ></v-select>
          <v-select
            v-model="model"
            :items="models"
            label="Model"
            variant="outlined"
            density="compact"
            hide-details
            class="mb-4"
          ></v-select>
          <v-btn
            color="primary"
            block
            prepend-icon="mdi-creation"
            :loading="making"
            :disabled="!wanted.prompt.trim() || !provider || adding"
            @click="make"
          >
            Create
          </v-btn>
          <v-alert
            v-if="error"
            type="error"
            variant="tonal"
            density="compact"
            class="mt-4"
            closable
            @click:close="error = ''"
          >
            {{ error }}
          </v-alert>
        </v-col>
        <v-col cols="12" md="6" class="d-flex flex-column">
          <template v-if="picture">
            <img
              :src="picture.url"
              alt="The picture created"
              class="picture"
              :class="{ 'picture-old': making }"
            />
            <div class="d-flex flex-wrap justify-center ga-2 mt-4">
              <v-btn
                color="primary"
                prepend-icon="mdi-image-frame"
                :disabled="making"
                @click="showing = true"
                >Show on a frame</v-btn
              >
              <v-btn
                variant="tonal"
                :loading="adding"
                :disabled="making || picture.id !== undefined"
                :prepend-icon="
                  picture.id === undefined ? 'mdi-image-plus' : 'mdi-check'
                "
                @click="add"
                >{{
                  picture.id === undefined
                    ? 'Add to the gallery'
                    : 'In the gallery'
                }}</v-btn
              >
              <v-btn
                variant="text"
                prepend-icon="mdi-download"
                :href="picture.url"
                :download="picture.name"
                >Download</v-btn
              >
            </div>
            <p class="text-caption text-medium-emphasis text-center mt-3">
              Showing it on a frame also adds it to the gallery’s AI album.
            </p>
          </template>
          <div v-else class="empty">
            {{
              making
                ? 'This can take up to two minutes.'
                : 'Your picture shows up here.'
            }}
          </div>
        </v-col>
      </v-row>
    </v-card-text>

    <ShowOnFrameDialog
      v-if="picture"
      v-model="showing"
      :src="picture.url"
      :photo="inGallery"
      :frame="frame?.id"
      @shown="showMessage('The frame shows the picture')"
    />
  </v-card>
</template>

<script setup lang="ts">
import {
  computed,
  onBeforeUnmount,
  reactive,
  ref,
  shallowRef,
  watch,
} from 'vue';
import { createPicture, type Device } from '../api';
import { useSnackbar } from '../composables/useSnackbar';
import { EXAMPLE_PROMPTS } from '../data/examplePrompts';
import { useGalleryStore } from '../stores/gallery';
import { useSettingsStore } from '../stores/settings';
import {
  AI_PROVIDERS,
  aiModelOptionsForProvider,
  defaultAiModel,
  isGrayscaleDisplay,
} from '../utils/deviceSettings';
import { getApiError } from '../utils/errors';
import { previewSize } from '../utils/processingPreview';
import ShowOnFrameDialog from './ShowOnFrameDialog.vue';

// Makes pictures with AI, for a frame or the gallery, with the server's keys.
const props = defineProps<{ devices: Device[] }>();
const emit = defineEmits<{ keys: [] }>();

const settings = useSettingsStore();
const gallery = useGalleryStore();
const { showMessage } = useSnackbar();

// What was asked for last, to start the next from. Any frame is 0, and -1 is
// for none chosen yet.
const LAST = 'photoframe_last_picture';
const wanted = reactive({
  prompt: '',
  provider: '',
  model: '',
  orientation: 'landscape',
  frame: -1,
});
try {
  const last = JSON.parse(localStorage.getItem(LAST) ?? '{}');
  for (const key of Object.keys(wanted) as (keyof typeof wanted)[]) {
    if (typeof last?.[key] === typeof wanted[key]) {
      (wanted as Record<string, unknown>)[key] = last[key];
    }
  }
} catch {
  // Not ours
}

const providers = computed(() =>
  AI_PROVIDERS.filter(({ value }) => settings.settings[`has_${value}_api_key`])
);
const provider = computed(() =>
  providers.value.some((p) => p.value === wanted.provider)
    ? wanted.provider
    : (providers.value[0]?.value ?? '')
);
const use = (to: string) => {
  wanted.provider = to;
  wanted.model = defaultAiModel(to);
};
const models = computed(() => aiModelOptionsForProvider(provider.value));
const model = computed({
  // One no longer offered may be gone
  get: () =>
    models.value.some((m) => m.value === wanted.model)
      ? wanted.model
      : defaultAiModel(provider.value),
  set: (to) => (wanted.model = to),
});

const frames = computed(() => [
  ...props.devices.map((d) => ({ title: d.name || d.host, value: d.id })),
  { title: 'Any frame', value: 0 },
]);
const frame = computed(() => props.devices.find((d) => d.id === wanted.frame));
// Once they are known: the only one is meant, and one that is gone isn't
watch(
  () => props.devices,
  (now) => {
    if (!now.length || frame.value) return;
    wanted.frame = wanted.frame < 0 && now.length === 1 ? now[0]!.id : 0;
  },
  { immediate: true }
);

// One's own words, while an example is in their place
const replaced = ref<string | null>(null);
const take = (example: string) => {
  const now = wanted.prompt;
  const own = now.trim() && !Object.values(EXAMPLE_PROMPTS).includes(now);
  // From one example to the next, the way back stays
  if (own) replaced.value = now;
  wanted.prompt = example;
};
const undo = () => {
  if (replaced.value !== null) wanted.prompt = replaced.value;
  replaced.value = null;
};

type Picture = { blob: Blob; url: string; name: string; id?: number };
const picture = shallowRef<Picture>();
const making = ref(false);
const error = ref('');

// No new picture comes while the last is being added or shown
const make = async () => {
  if (making.value) return;
  error.value = '';
  making.value = true;
  const prompt = wanted.prompt.trim();
  const upright = frame.value
    ? (({ width, height }) => height > width)(
        previewSize({
          width: frame.value.width,
          height: frame.value.height,
          orientation: frame.value.orientation,
        })
      )
    : wanted.orientation === 'portrait';
  localStorage.setItem(
    LAST,
    JSON.stringify({ ...wanted, provider: provider.value, model: model.value })
  );
  try {
    const blob = await createPicture({
      provider: provider.value,
      model: model.value,
      // As the server asks for its frames' own pictures (ai_generation.go)
      prompt: isGrayscaleDisplay(frame.value?.display_type)
        ? `${prompt} Black and white, grayscale, high tonal contrast.`
        : prompt,
      orientation: upright ? 'portrait' : 'landscape',
    });
    if (gone) return;
    // The last one stays until then: it was paid for, and this one may fail
    forget();
    picture.value = {
      blob,
      url: URL.createObjectURL(blob),
      name: `ai-generated-${Date.now()}.jpg`,
    };
  } catch (e) {
    error.value = 'Not created: ' + getApiError(e);
  } finally {
    making.value = false;
  }
};
const forget = () => {
  if (picture.value) URL.revokeObjectURL(picture.value.url);
};
let gone = false;
onBeforeUnmount(() => {
  gone = true;
  forget();
});

// Its number in the gallery, where it is added if it isn't there yet
let filing: Promise<number> | undefined;
const inGallery = async () => {
  const made = picture.value!;
  if (made.id !== undefined) return made.id;
  // Not twice, when asked again meanwhile
  filing ??= gallery.addToAlbum('AI', made.blob, made.name);
  try {
    const id = await filing;
    picture.value = { ...made, id };
    return id;
  } finally {
    filing = undefined;
  }
};

const adding = ref(false);
const add = async () => {
  adding.value = true;
  try {
    await inGallery();
    showMessage('Added to the AI album of the gallery');
  } catch (e) {
    showMessage('Not added: ' + getApiError(e), true);
  } finally {
    adding.value = false;
  }
};
const showing = ref(false);
</script>

<style scoped>
.picture {
  max-width: 100%;
  max-height: 60vh;
  align-self: center;
  border-radius: 8px;
}
.picture-old {
  opacity: 0.4;
}
.empty {
  flex: 1;
  min-height: 220px;
  display: flex;
  align-items: center;
  justify-content: center;
  border: 1px dashed rgba(var(--v-theme-on-surface), 0.25);
  border-radius: 8px;
  color: rgba(var(--v-theme-on-surface), 0.6);
}
</style>
