<template>
  <div class="mb-4" role="group" :aria-label="label">
    <div class="text-body-2 mb-1" aria-hidden="true">{{ label }}</div>
    <div class="swatches">
      <button
        v-if="automatic || none"
        type="button"
        class="swatch other"
        :title="none ? 'None' : 'Automatic'"
        :aria-label="none ? 'None' : 'Automatic'"
        :aria-pressed="!modelValue"
        @click="emit('update:modelValue', '')"
      >
        <v-icon v-if="none" icon="mdi-cancel" size="18" />
        <template v-else>A</template>
      </button>
      <button
        v-for="color in offered"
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
            :style="{ background: own ? shown : '#ffffff' }"
            :title="gray ? 'Another gray' : 'Another color'"
            :aria-pressed="own"
          >
            <v-icon
              icon="mdi-eyedropper-variant"
              size="16"
              :color="onPaint(own ? shown : '#ffffff')"
            />
          </button>
        </template>
        <v-card v-if="gray" width="300" class="px-4 pt-4 pb-2">
          <div class="level" :style="{ background: shown }"></div>
          <v-slider
            :model-value="grayOf(paint)"
            :min="0"
            :max="255"
            :step="1"
            aria-label="How light"
            hide-details
            @update:model-value="(level) => pick(grayHex(level))"
          />
        </v-card>
        <v-color-picker
          v-else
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
import { isGrayscaleDisplay } from '../utils/deviceSettings';
import { cardPaint, colorsFor, grayHex, grayOf, onPaint } from '../utils/pages';

const props = defineProps<{
  label: string;
  // One of CARD_COLORS, any as #rrggbb, or '' where it can be automatic or none
  modelValue: string;
  automatic?: boolean;
  none?: boolean;
  // Of the panel it is seen on, which can have only some colors
  displayType?: string | null;
  note?: string;
}>();
const emit = defineEmits<{ 'update:modelValue': [string] }>();
const gray = computed(() => isGrayscaleDisplay(props.displayType));
const offered = computed(() => colorsFor(props.displayType));
const paint = computed(() => cardPaint(props.modelValue || 'white'));
const own = computed(
  () =>
    !!props.modelValue &&
    !offered.value.some((one) => one.value === props.modelValue)
);
const shown = computed(() => {
  if (!own.value && !gray.value) return '#ffffff';
  return gray.value ? grayHex(grayOf(paint.value)) : paint.value;
});
// The picker tells of its color when it opens too
const pick = (color: string) => {
  const hex = color.slice(0, 7).toLowerCase();
  if (hex === paint.value) return;
  // The ends of the grays are White and Black themselves
  const same = gray.value && offered.value.find((one) => one.paint === hex);
  emit('update:modelValue', same ? same.value : hex);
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
.level {
  height: 40px;
  border: 1px solid rgba(0, 0, 0, 0.35);
  border-radius: 8px;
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
