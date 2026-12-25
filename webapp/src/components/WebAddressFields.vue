<template>
  <v-textarea
    :model-value="modelValue"
    label="Addresses"
    variant="outlined"
    density="compact"
    rows="3"
    auto-grow
    placeholder="https://example.com/picture.jpg"
    hint="One on each line. With several, one of them is picked at random each time."
    persistent-hint
    :error-messages="modelValue.trim() ? addressProblem(modelValue) : ''"
    @update:model-value="(text: string) => emit('update:modelValue', text)"
  ></v-textarea>
</template>

<script setup lang="ts">
import { addressProblem } from '../utils/webAddresses';

// Where the pictures of a frame, or of one of its schedules, are on the web.
defineProps<{ modelValue: string }>();
const emit = defineEmits<{ 'update:modelValue': [text: string] }>();
</script>
