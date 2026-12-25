<template>
  <div>
    <v-select
      :model-value="modelValue.provider"
      :items="providers"
      label="AI provider"
      variant="outlined"
      density="compact"
      hide-details
      class="mb-3"
      @update:model-value="setProvider"
    ></v-select>
    <template v-if="modelValue.provider">
      <v-select
        :model-value="modelValue.model"
        :items="aiModelOptionsForProvider(modelValue.provider)"
        label="Model"
        variant="outlined"
        density="compact"
        hide-details
        class="mb-3"
        @update:model-value="(model: string) => set({ model })"
      ></v-select>
      <v-textarea
        :model-value="modelValue.prompt"
        label="Prompt"
        variant="outlined"
        density="compact"
        rows="3"
        placeholder="A beautiful landscape painting..."
        :error-messages="promptError"
        :hide-details="!promptError"
        @update:model-value="(prompt: string) => set({ prompt })"
      ></v-textarea>
    </template>
  </div>
</template>

<script setup lang="ts">
import type { AiSettings } from '../api';
import {
  aiModelOptionsForProvider,
  defaultAiModel,
} from '../utils/deviceSettings';

// What AI Generation makes: for a frame, or for one of its schedules.
const props = defineProps<{
  modelValue: AiSettings;
  providers: { title: string; value: string }[];
  promptError?: string;
}>();
const emit = defineEmits<{ 'update:modelValue': [ai: AiSettings] }>();

const set = (change: Partial<AiSettings>) =>
  emit('update:modelValue', { ...props.modelValue, ...change });
const setProvider = (provider: string) => {
  if (provider !== props.modelValue.provider) {
    set({ provider, model: defaultAiModel(provider) });
  }
};
</script>
