<template>
  <div>
    <v-row v-if="byHand" dense>
      <v-col cols="12" sm="6">
        <v-text-field
          v-model.number="latitude"
          label="Latitude"
          variant="outlined"
          density="compact"
          hide-details
          type="number"
          @update:model-value="name = ''"
        ></v-text-field>
      </v-col>
      <v-col cols="12" sm="6">
        <v-text-field
          v-model.number="longitude"
          label="Longitude"
          variant="outlined"
          density="compact"
          hide-details
          type="number"
          @update:model-value="name = ''"
        ></v-text-field>
      </v-col>
    </v-row>
    <v-autocomplete
      v-else
      :model-value="chosen"
      :items="found"
      :loading="busy"
      :hide-no-data="!looked || busy"
      :error-messages="problem || error"
      item-title="title"
      item-value="key"
      return-object
      no-filter
      no-data-text="No place found with this name."
      label="Weather for"
      placeholder="City or town"
      variant="outlined"
      density="compact"
      hint="Places and weather from Open-Meteo"
      persistent-hint
      @update:search="typed"
      @update:model-value="choose"
    ></v-autocomplete>
    <v-btn
      size="small"
      variant="text"
      color="primary"
      class="px-2 mt-1"
      @click="byHand = !byHand"
    >
      {{ byHand ? 'Search for a town' : 'Enter coordinates instead' }}
    </v-btn>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue';
import { findPlaces, type WeatherPlace } from '../api';

type Choice = WeatherPlace & { title: string; key: string };

defineProps<{ error?: string }>();
const latitude = defineModel<number | null>('latitude');
const longitude = defineModel<number | null>('longitude');
// What it was found as: none for one entered by its coordinates
const name = defineModel<string>('name');

const byHand = ref(false);
const busy = ref(false);
const looked = ref(false);
const problem = ref('');
const found = ref<Choice[]>([]);
const picked = ref<Choice>();

const choiceOf = (place: WeatherPlace): Choice => ({
  ...place,
  title: [...new Set([place.name, place.region, place.country])]
    .filter(Boolean)
    .join(', '),
  key: `${place.lat},${place.lon}`,
});
// The server takes 0 for none
const off = (degrees: number) => degrees || 0.0001;

const chosen = computed<Choice | null>(() => {
  const lat = latitude.value,
    lon = longitude.value;
  if (!lat || !lon) return null;
  const last = picked.value;
  const same =
    last &&
    off(last.lat) === lat &&
    off(last.lon) === lon &&
    last.name === name.value;
  if (same) return last;
  const called = name.value || `${lat.toFixed(2)}, ${lon.toFixed(2)}`;
  return choiceOf({ name: called, region: '', country: '', lat, lon });
});

const choose = (place: Choice | null) => {
  if (!place) return;
  // The field's text becomes its name, which is not a search
  clearTimeout(soon);
  picked.value = place;
  latitude.value = off(place.lat);
  longitude.value = off(place.lon);
  name.value = place.name;
};

let soon: ReturnType<typeof setTimeout> | undefined;
let wanted = '';
const typed = (text: string) => {
  clearTimeout(soon);
  const sought = (text ?? '').trim();
  wanted = sought;
  busy.value = false;
  // What was said of the last search is not about this text
  looked.value = false;
  problem.value = '';
  // The field also says so when it shows the one chosen
  const shown = [chosen.value?.title, picked.value?.title];
  if (!sought || shown.includes(sought)) return;
  soon = setTimeout(() => look(sought), 400);
};
const look = async (sought: string) => {
  busy.value = true;
  problem.value = '';
  try {
    const places = await findPlaces(sought);
    if (sought !== wanted) return;
    found.value = places.map(choiceOf);
    looked.value = true;
  } catch (e: any) {
    if (sought !== wanted) return;
    found.value = [];
    looked.value = false;
    problem.value = e.response?.data?.error || 'Could not search for places.';
  }
  busy.value = false;
};
onBeforeUnmount(() => clearTimeout(soon));
</script>
