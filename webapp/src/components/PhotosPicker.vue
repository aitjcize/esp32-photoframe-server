<template>
  <div>
    <ScheduleBindingEditor
      on-page
      :binding="binding"
      :source-items="sourceItems"
      :source-of="sourceOf"
      :album-options="albumOptions"
      :ordered-sources="ORDERED_SOURCES"
      :rotation-order-items="ROTATION_ORDERS"
      :frame-ai="newAi"
      frame-addresses=""
      :ai-services="aiServices"
      :load-albums="async () => []"
    />
    <div v-if="error" class="text-caption text-error mt-1">{{ error }}</div>
  </div>
</template>

<script setup lang="ts">
// Where the photos on a page come from, picked as for a schedule.
import { computed, reactive, ref, watch } from 'vue';
import { api, type AiSettings, type PhotoChoice } from '../api';
import { useConnectionsStore } from '../stores/connections';
import { useSettingsStore } from '../stores/settings';
import {
  AI_PROVIDERS,
  ORDERED_SOURCES,
  ROTATION_ORDERS,
  albumOptionsForDevice,
  connectionIdOfKey,
  defaultAiModel,
  deviceSourceItems,
  deviceSourceKeyFor,
  sourceOfKey,
} from '../utils/deviceSettings';
import { photoChoiceOf } from '../utils/photoChoice';
import { emptyBinding } from '../utils/schedules';
import ScheduleBindingEditor from './ScheduleBindingEditor.vue';

const props = defineProps<{ modelValue?: PhotoChoice; error?: string }>();
const emit = defineEmits<{ 'update:modelValue': [PhotoChoice] }>();
const connections = useConnectionsStore();
const settings = useSettingsStore();

const sourceOf = (key: string) => sourceOfKey(key, connections.connections);
const draftOf = (choice?: PhotoChoice) => ({
  ...emptyBinding(),
  ...(choice?.source && {
    key: deviceSourceKeyFor(
      choice.source,
      choice.connection_id,
      connections.connections
    ),
    rotation_order: choice.rotation_order || 'random',
    collage: !!choice.collage,
    album_ids: [...(choice.album_ids ?? [])],
    ai: choice.ai_prompt
      ? {
          provider: choice.ai_provider || '',
          model: choice.ai_model || '',
          prompt: choice.ai_prompt,
        }
      : null,
    addresses: choice.image_urls?.length ? choice.image_urls.join('\n') : null,
  }),
});
// Kept here while it is open, with what was picked for the other sources
const binding = reactive(draftOf(props.modelValue));

const sourceItems = computed(() =>
  deviceSourceItems(connections.connections, binding.key, false)
);
const aiServices = computed(() =>
  AI_PROVIDERS.map((p) => p.value).filter(
    (p) => !!settings.settings[`has_${p}_api_key`]
  )
);
const newAi = computed<AiSettings>(() => {
  const provider = aiServices.value[0] ?? '';
  return { provider, model: defaultAiModel(provider), prompt: '' };
});

const albums = ref<Record<string, any[]>>({});
const albumOptions = (key: string, selected: number[]) => {
  const source = sourceOf(key);
  const bound = connectionIdOfKey(key);
  const several = !bound && connections.hasSeveral(source);
  return albumOptionsForDevice(
    albums.value[source] ?? [],
    selected,
    bound,
    several
  );
};
watch(
  () => sourceOf(binding.key),
  async (source) => {
    if (!ORDERED_SOURCES.includes(source) || albums.value[source]) return;
    try {
      const { data } = await api.get(`albums?source=${source}`);
      albums.value[source] = data ?? [];
    } catch (e) {
      // All of its photos can still be picked
      console.error('Failed to load the albums of a source', e);
    }
  },
  { immediate: true }
);

watch(binding, (now) =>
  emit('update:modelValue', photoChoiceOf(now, sourceOf(now.key)))
);
</script>
