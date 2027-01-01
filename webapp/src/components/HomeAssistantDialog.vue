<template>
  <v-dialog v-model="open" max-width="520">
    <v-card title="Connect Home Assistant">
      <v-card-text class="pb-0">
        <HomeAssistantForm @connected="connected" />
      </v-card-text>
      <v-card-actions>
        <v-spacer />
        <v-btn color="grey" variant="text" @click="open = false">Close</v-btn>
      </v-card-actions>
    </v-card>
  </v-dialog>
</template>

<script setup lang="ts">
// Where something of Home Assistant is wanted and the server has none
import { ref } from 'vue';
import HomeAssistantForm from './HomeAssistantForm.vue';

const emit = defineEmits<{ connected: [] }>();
const open = ref(false);
const connected = () => {
  open.value = false;
  emit('connected');
};
defineExpose({ open: () => (open.value = true) });
</script>
