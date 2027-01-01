<template>
  <div>
    <v-alert
      v-if="!connected"
      type="info"
      variant="tonal"
      density="compact"
      class="mb-2"
    >
      This needs Home Assistant.
      <template #append>
        <v-btn size="small" variant="text" @click="connectHome!.open()"
          >Connect</v-btn
        >
      </template>
    </v-alert>
    <v-autocomplete
      :model-value="modelValue"
      :items="items"
      :custom-filter="matches"
      :loading="loading"
      :multiple="setting.multiple"
      :chips="setting.multiple"
      :closable-chips="setting.multiple"
      :label="setting.label"
      :hint="setting.hint"
      :persistent-hint="!!setting.hint"
      :error-messages="problem || error"
      :hide-details="!(setting.hint || problem || error)"
      item-title="name"
      item-value="id"
      no-data-text="Nothing found."
      variant="outlined"
      density="compact"
      clearable
      @update:model-value="(picked: any) => emit('update:modelValue', picked)"
    >
      <template #item="{ props: itemProps, item }">
        <v-list-item
          v-bind="itemProps"
          :title="item.raw.name"
          :subtitle="item.raw.id"
        />
      </template>
    </v-autocomplete>
    <HomeAssistantDialog ref="connectHome" @connected="load" />
  </div>
</template>

<script setup lang="ts">
// Something of Home Assistant to show, or several.
import { computed, onMounted, ref } from 'vue';
import { getHomeEntities, type HomeEntity, type WidgetSetting } from '../api';
import { getApiError } from '../utils/errors';
import HomeAssistantDialog from './HomeAssistantDialog.vue';

const props = defineProps<{
  modelValue?: string | string[] | null;
  setting: WidgetSetting;
  error?: string;
}>();
const emit = defineEmits<{ 'update:modelValue': [any] }>();

const connectHome = ref<InstanceType<typeof HomeAssistantDialog>>();
const found = ref<HomeEntity[]>([]);
const connected = ref(true);
const loading = ref(true);
const problem = ref('');

// With the ones picked that are gone, by their IDs
const items = computed(() => {
  const known = new Set(found.value.map((e) => e.id));
  const picked = [props.modelValue ?? []].flat();
  return [
    ...found.value,
    ...picked.filter((id) => !known.has(id)).map((id) => ({ id, name: id })),
  ];
});
const matches = (_: string, typed: string, item: any) => {
  const text = `${item.raw.name} ${item.raw.id}`.toLowerCase();
  return typed
    .toLowerCase()
    .split(/\s+/)
    .every((word) => text.includes(word));
};

const load = async () => {
  loading.value = true;
  problem.value = '';
  try {
    const answer = await getHomeEntities(props.setting.domain);
    found.value = answer.entities;
    connected.value = answer.connected;
  } catch (e) {
    problem.value = getApiError(e);
  } finally {
    loading.value = false;
  }
};
onMounted(load);
</script>
