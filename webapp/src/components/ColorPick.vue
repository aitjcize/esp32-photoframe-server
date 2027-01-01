<template>
  <div class="mb-4" role="group" :aria-label="label">
    <div class="text-body-2 mb-1" aria-hidden="true">{{ label }}</div>
    <div class="swatches">
      <button
        v-if="automatic"
        type="button"
        class="swatch other"
        title="Automatic"
        aria-label="Automatic"
        :aria-pressed="!modelValue"
        @click="emit('update:modelValue', '')"
      >
        A
      </button>
      <button
        v-for="color in CARD_COLORS"
        :key="color.value"
        type="button"
        class="swatch"
        :style="{ background: color.paint }"
        :title="color.title"
        :aria-pressed="modelValue === color.value"
        @click="emit('update:modelValue', color.value)"
      ></button>
      <v-menu :close-on-content-click="false">
        <template #activator="{ props: menu }">
          <button
            v-bind="menu"
            type="button"
            class="swatch other"
            :style="{ background: shown }"
            title="Another color"
            :aria-pressed="own"
          >
            <v-icon
              icon="mdi-eyedropper-variant"
              size="16"
              :color="onPaint(shown)"
            />
          </button>
        </template>
        <v-color-picker
          :model-value="paint"
          mode="hex"
          :modes="['hex']"
          @update:model-value="pick"
        />
      </v-menu>
    </div>
    <p v-if="note" class="text-caption text-medium-emphasis mt-2 mb-0">
      {{ note }}
    </p>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { CARD_COLORS, cardPaint, onPaint } from '../utils/pages';

const props = defineProps<{
  label: string;
  // One of CARD_COLORS, any as #rrggbb, or '' where it can be automatic
  modelValue: string;
  automatic?: boolean;
  note?: string;
}>();
const emit = defineEmits<{ 'update:modelValue': [string] }>();
const paint = computed(() => cardPaint(props.modelValue || 'white'));
const own = computed(() => props.modelValue.startsWith('#'));
const shown = computed(() => (own.value ? paint.value : '#ffffff'));
// The picker tells of its color when it opens too
const pick = (color: string) => {
  const hex = color.slice(0, 7).toLowerCase();
  if (hex !== paint.value) emit('update:modelValue', hex);
};
</script>

<style scoped>
/* All of them fit beside each other in the editor */
.swatches {
  display: flex;
  flex-wrap: wrap;
  gap: 5px;
}
.swatch {
  width: 32px;
  height: 32px;
  border: 1px solid rgba(0, 0, 0, 0.35);
  border-radius: 50%;
  cursor: pointer;
}
.other {
  display: grid;
  place-items: center;
}
.swatch[aria-pressed='true'],
.swatch:focus-visible {
  outline: 3px solid rgb(var(--v-theme-primary));
  outline-offset: 2px;
}
</style>
