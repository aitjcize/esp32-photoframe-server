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
          :class="{ filling: fill }"
          :style="
            fill && {
              '--shape': shape,
              objectFit: fill.whole ? 'contain' : 'cover',
              objectPosition: `${fill.at.x * 100}% ${fill.at.y * 100}%`,
              background: fill.background,
            }
          "
          @load="emit('load', $event.target as HTMLImageElement)"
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
  // For a picture not made for the panel yet: how it fills it, and the share
  // of what is cut off that is cut off at the left and at the top
  fill?: {
    whole: boolean;
    background: string;
    at: { x: number; y: number };
  };
}>();
const emit = defineEmits<{ load: [image: HTMLImageElement] }>();
// The address that did not load
const broken = ref<string>();
</script>

<style scoped>
.wall {
  container-type: inline-size;
  display: flex;
  align-items: center;
  justify-content: center;
  height: calc(var(--longest, 176px) + 60px);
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
  --side: min(var(--longest, 176px), 100cqw - 60px);
  display: block;
  max-width: var(--side);
}
.picture {
  max-height: var(--side);
}
.filling,
.blank {
  width: calc(var(--side) * min(1, var(--shape)));
  aspect-ratio: var(--shape);
}
.blank {
  display: flex;
  align-items: center;
  justify-content: center;
  text-align: center;
  background: #d9dcda;
  color: #4f5653;
  font-size: 0.8125rem;
}
</style>
