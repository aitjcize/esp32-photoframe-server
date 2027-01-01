<template>
  <div class="d-flex flex-column ga-3">
    <template v-for="s in shown" :key="s.key">
      <v-switch
        v-if="s.type === 'switch'"
        :model-value="!!valueOf(s)"
        color="primary"
        v-bind="common(s)"
        @update:model-value="(on: any) => set(s.key, !!on)"
      />
      <v-select
        v-else-if="s.type === 'choice'"
        :model-value="valueOf(s) ?? null"
        :items="s.options"
        :clearable="!s.required && s.default == null"
        v-bind="common(s)"
        @update:model-value="(to: any) => set(s.key, to)"
      />
      <v-select
        v-else-if="s.type === 'date_format'"
        :model-value="valueOf(s) ?? ''"
        :items="dateFormats(valueOf(s))"
        item-title="label"
        item-value="value"
        v-bind="common(s)"
        @update:model-value="(to: any) => set(s.key, to)"
      />
      <v-select
        v-else-if="s.type === 'number' && s.auto"
        :model-value="valueOf(s) ?? 0"
        :items="numbers(s)"
        v-bind="common(s)"
        @update:model-value="(to: any) => set(s.key, to)"
      />
      <v-text-field
        v-else-if="s.type === 'number'"
        :model-value="valueOf(s)"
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
        :model-value="valueOf(s)"
        v-bind="common(s)"
        @update:model-value="(to: any) => set(s.key, to)"
      />
    </template>
  </div>
</template>

<script setup lang="ts">
// Settings to enter: those of a widget, as its manifest has them, or of a page.
import { computed, ref } from 'vue';
import type { WidgetSetting } from '../api';
import { DATE_FORMATS } from '../utils/deviceSettings';
import CalendarPicker from './CalendarPicker.vue';
import EntityPicker from './EntityPicker.vue';
import PhotosPicker from './PhotosPicker.vue';
import WeatherPlace from './WeatherPlace.vue';

const props = defineProps<{
  modelValue: Record<string, any>;
  settings: WidgetSetting[];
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
// One that was never set has its default, one that was emptied has none
const valueOf = (s: WidgetSetting) =>
  props.modelValue[s.key] === undefined ? s.default : props.modelValue[s.key];
const shown = computed(() =>
  props.settings.filter((s) => {
    const on = props.settings.find((one) => one.key === s.with);
    return !on || valueOf(on);
  })
);
const numbers = (s: WidgetSetting) =>
  Array.from({ length: (s.max ?? 0) + 1 }, (_, n) => ({
    title: n ? `${n}` : 'Automatic',
    value: n,
  }));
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
