<template>
  <div>
    <v-btn
      variant="tonal"
      color="primary"
      prepend-icon="mdi-plus"
      :loading="busy"
      @click="add"
      >Add date, weather or events</v-btn
    >
  </div>
</template>

<script setup lang="ts">
// For photos shown without anything on them: the page that has it, with those
// photos there. It is chosen for the frame, which gets it once that is saved.
import { onBeforeUnmount, ref } from 'vue';
import type { Spots } from '../api';
import { useSnackbar } from '../composables/useSnackbar';
import { usePagesStore } from '../stores/pages';
import { spotsOnPhoto, type FrameData } from '../utils/pageSetup';

const props = defineProps<{
  // What the frame has on each page it showed
  setups: Record<number, Spots>;
  data: FrameData;
  // What gets the page, where the same view goes on to another one
  of?: object;
}>();
const emit = defineEmits<{ use: [number, Spots] }>();
const store = usePagesStore();
const { showMessage } = useSnackbar();

const busy = ref(false);
// Another source or frame is shown by then: it was not for that one
let gone = false;
onBeforeUnmount(() => (gone = true));
const add = async () => {
  if (busy.value) return; // By the keyboard
  busy.value = true;
  const { of } = props;
  const left = () => gone || props.of !== of;
  try {
    const page = await store.onPhoto();
    if (left()) return;
    const { data, setups } = props;
    const { widgets, homeAssistant } = store;
    emit(
      'use',
      page.id,
      spotsOnPhoto(page, setups[page.id], widgets, data, homeAssistant)
    );
  } catch (e: any) {
    if (!left())
      showMessage(`Not added: ${e.response?.data?.error || e.message}`, true);
  } finally {
    busy.value = false;
  }
};
</script>
