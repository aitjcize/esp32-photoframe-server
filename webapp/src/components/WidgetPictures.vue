<template>
  <div class="pictures">
    <figure v-for="picture in pictures" :key="picture.size">
      <img
        :src="`data:image/jpeg;base64,${picture.image}`"
        :alt="`${name}, ${SIZES[picture.size] ?? picture.size}`"
      />
      <figcaption class="text-caption">
        {{ SIZES[picture.size] ?? picture.size }}
        <span
          v-for="problem in picture.problems"
          :key="problem"
          class="d-block text-error"
          >{{ problem }}</span
        >
      </figcaption>
    </figure>
  </div>
</template>

<script setup lang="ts">
// A widget with made-up data, in each kind of space it is for
import type { WidgetPicture } from '../api';

defineProps<{ name: string; pictures: WidgetPicture[] }>();
const SIZES: Record<string, string> = {
  card: 'On cards',
  panel: 'In a panel',
  strip: 'In a strip',
  overlay: 'On a photo',
};
</script>

<style scoped>
.pictures {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
  gap: 12px;
}
.pictures img {
  display: block;
  width: 100%;
  border: 1px solid rgba(var(--v-border-color), var(--v-border-opacity));
  border-radius: 4px;
}
</style>
