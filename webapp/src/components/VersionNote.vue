<template>
  <!-- Same style as the device webapp's version footer -->
  <span class="text-body-2 text-grey">
    ESP32 PhotoFrame Server {{ version }} ·
    <a
      href="https://github.com/aitjcize/esp32-photoframe"
      target="_blank"
      rel="noopener"
      class="text-primary text-decoration-none text-no-wrap"
      >Star on GitHub</a
    >
  </span>
</template>

<script setup lang="ts">
defineProps<{ version: string }>();
</script>
