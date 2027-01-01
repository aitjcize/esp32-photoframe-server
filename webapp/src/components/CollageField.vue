<template>
  <v-checkbox
    v-model="on"
    label="Collage"
    color="primary"
    density="compact"
    hint="Two portrait photos share a wide space, and two landscape photos a tall one"
    persistent-hint
  />
</template>

<script setup lang="ts">
// Whether two photos of a source go together when one wouldn't fill the space.
const on = defineModel<boolean>({ default: false });
</script>
