<template>
  <div class="d-flex flex-column ga-3">
    <template v-for="s in widget.settings" :key="s.key">
      <v-switch
        v-if="s.type === 'switch'"
        :model-value="!!modelValue[s.key]"
        color="primary"
        v-bind="common(s)"
        @update:model-value="(on: any) => set(s.key, !!on)"
      />
      <v-select
        v-else-if="s.type === 'choice'"
        :model-value="modelValue[s.key] ?? null"
        :items="s.options"
        :clearable="!s.required"
        v-bind="common(s)"
        @update:model-value="(to: any) => set(s.key, to)"
      />
      <v-select
        v-else-if="s.type === 'date_format'"
        :model-value="modelValue[s.key] ?? ''"
        :items="dateFormats(modelValue[s.key])"
        item-title="label"
        item-value="value"
        v-bind="common(s)"
        @update:model-value="(to: any) => set(s.key, to)"
      />
      <v-text-field
        v-else-if="s.type === 'number'"
        :model-value="modelValue[s.key]"
        type="number"
        :min="s.min"
        :max="s.max"
        v-bind="common(s)"
        @update:model-value="
          (to: any) => set(s.key, to === '' || to === null ? null : Number(to))
        "
      />
      <WeatherPlace
        v-else-if="s.type === 'place'"
        :latitude="placeOf(s.key).lat"
        :longitude="placeOf(s.key).lon"
        :name="placeOf(s.key).name"
        :error="problemOf(s)"
        @update:latitude="(lat: any) => setPlace(s.key, { lat })"
        @update:longitude="(lon: any) => setPlace(s.key, { lon })"
        @update:name="(name?: string) => setPlace(s.key, { name })"
      />
      <CalendarPicker
        v-else-if="s.type === 'calendar'"
        :model-value="modelValue[s.key]"
        :setting="s"
        :error="problemOf(s)"
        @update:model-value="(to) => set(s.key, to)"
      />
      <EntityPicker
        v-else-if="s.type === 'ha_entity'"
        :model-value="modelValue[s.key] ?? (s.multiple ? [] : null)"
        :setting="s"
        :error="problemOf(s)"
        @update:model-value="(to) => set(s.key, to)"
      />
      <PhotosPicker
        v-else-if="s.type === 'photos'"
        :model-value="modelValue[s.key]"
        :error="problemOf(s)"
        @update:model-value="(to) => set(s.key, to)"
      />
      <v-text-field
        v-else
        :model-value="modelValue[s.key]"
        v-bind="common(s)"
        @update:model-value="(to: any) => set(s.key, to)"
      />
    </template>
  </div>
</template>

<script setup lang="ts">
// The settings of a widget, a field for each as its manifest has them.
import { ref } from 'vue';
import type { Widget, WidgetSetting } from '../api';
import { DATE_FORMATS } from '../utils/deviceSettings';
import CalendarPicker from './CalendarPicker.vue';
import EntityPicker from './EntityPicker.vue';
import PhotosPicker from './PhotosPicker.vue';
import WeatherPlace from './WeatherPlace.vue';

const props = defineProps<{
  modelValue: Record<string, any>;
  widget: Widget;
  // The settings that are missing, to point out
  missing?: string[];
}>();
const emit = defineEmits<{ 'update:modelValue': [Record<string, any>] }>();

const problemOf = (s: WidgetSetting) => {
  if (props.missing?.includes(s.key)) return 'Needed for this widget';
  const n = props.modelValue[s.key];
  if (s.type !== 'number' || typeof n !== 'number') return '';
  if (s.min !== undefined && n < s.min) return `At least ${s.min}`;
  return s.max !== undefined && n > s.max ? `At most ${s.max}` : '';
};
const common = (s: WidgetSetting) => ({
  label: s.label,
  hint: s.hint,
  persistentHint: !!s.hint,
  errorMessages: problemOf(s),
  hideDetails: !(s.hint || problemOf(s)),
  variant: 'outlined' as const,
  density: 'compact' as const,
});
const dateFormats = (own?: string) =>
  !own || DATE_FORMATS.some((f) => f.value === own)
    ? DATE_FORMATS
    : [...DATE_FORMATS, { label: own, value: own }];

const set = (key: string, value: unknown) =>
  emit('update:modelValue', { ...props.modelValue, [key]: value });

// A place is entered in two parts, and is only one with both
type Place = { lat?: any; lon?: any; name?: string };
const places = ref<Record<string, Place>>({});
const placeOf = (key: string): Place =>
  places.value[key] ?? props.modelValue[key] ?? {};
const setPlace = (key: string, part: Place) => {
  const now = (places.value[key] = { ...placeOf(key), ...part });
  if (!now.name) delete now.name;
  const whole = typeof now.lat === 'number' && typeof now.lon === 'number';
  set(key, whole ? now : null);
};
</script>
