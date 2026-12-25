<template>
  <!-- A picture as it hangs on the wall: a moulding, a white mat, the
       picture, in the shape of the picture or else of the panel. -->
  <div class="wall">
    <div class="moulding">
      <div class="mat">
        <img
          v-if="src && broken !== src"
          :src="src"
          :alt="alt"
          class="picture"
          @error="broken = src"
        />
        <div v-else class="blank" :style="{ '--shape': shape }">
          No picture yet
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref } from 'vue';

defineProps<{
  src?: string;
  alt?: string;
  // Width over height of the panel as it hangs
  shape: number;
}>();
// The address that did not load
const broken = ref<string>();
</script>

<style scoped>
.wall {
  container-type: inline-size;
  display: flex;
  align-items: center;
  justify-content: center;
  height: 236px;
}
.moulding {
  padding: 5px;
  background: #2a2420;
  border-radius: 2px;
  box-shadow: 0 6px 14px rgba(0, 0, 0, 0.25);
}
.mat {
  padding: 13px;
  background: #fbfbf9;
}
.picture,
.blank {
  /* One long side for all: a panel is as large upright as lying */
  --side: min(176px, 100cqw - 60px);
  display: block;
  max-width: var(--side);
}
.picture {
  max-height: var(--side);
}
.blank {
  width: calc(var(--side) * min(1, var(--shape)));
  aspect-ratio: var(--shape);
  display: flex;
  align-items: center;
  justify-content: center;
  text-align: center;
  background: #d9dcda;
  color: #4f5653;
  font-size: 0.8125rem;
}
</style>
