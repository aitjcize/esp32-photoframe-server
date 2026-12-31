<template>
  <v-alert
    v-if="!accounts.length"
    type="info"
    variant="tonal"
    density="compact"
  >
    Add a Google account under <b>Settings</b> → <b>Calendar</b> first.
  </v-alert>
  <div v-else>
    <v-select
      v-if="accounts.length > 1"
      :model-value="account"
      :items="accounts"
      item-title="name"
      item-value="id"
      label="Google account"
      variant="outlined"
      density="compact"
      @update:model-value="
        (id: number) => emit('update:modelValue', { id: '', connection_id: id })
      "
    />
    <v-select
      :model-value="modelValue?.id || ''"
      :items="calendars"
      :loading="loading"
      item-title="summary"
      item-value="id"
      :label="setting.label"
      :hint="setting.hint"
      :persistent-hint="!!setting.hint"
      :error-messages="problem || error"
      :hide-details="!(setting.hint || problem || error)"
      variant="outlined"
      density="compact"
      @update:model-value="
        (id: string) =>
          emit('update:modelValue', { id, connection_id: account })
      "
    />
  </div>
</template>

<script setup lang="ts">
// A calendar of one of the Google accounts, as {id, connection_id}.
import { computed, ref, watch } from 'vue';
import type { WidgetSetting } from '../api';
import { CALENDAR_SOURCE, useConnectionsStore } from '../stores/connections';

type Picked = { id?: string; connection_id?: number };
const props = defineProps<{
  modelValue?: Picked | null;
  setting: WidgetSetting;
  error?: string;
}>();
const emit = defineEmits<{ 'update:modelValue': [Picked] }>();

const store = useConnectionsStore();
const accounts = computed(() =>
  store.bySource(CALENDAR_SOURCE).filter((c) => c.connected)
);
// The server too takes the first account when none was picked
const account = computed(
  () => props.modelValue?.connection_id || accounts.value[0]?.id
);
const main = { id: '', summary: 'Main calendar' };
const calendars = ref<any[]>([main]);
const loading = ref(false);
const problem = ref('');

let asked = 0;
watch(
  account,
  async (id) => {
    const mine = ++asked;
    calendars.value = [main];
    problem.value = '';
    if (!id) return;
    loading.value = true;
    try {
      const found = await store.calendars(id);
      if (mine === asked) calendars.value = [main, ...found];
    } catch {
      if (mine === asked)
        problem.value = 'Could not load the calendars of this account.';
    } finally {
      if (mine === asked) loading.value = false;
    }
  },
  { immediate: true }
);
</script>
