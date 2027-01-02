<template>
  <div class="html-field" :class="{ bad: wrong }">
    <div class="text">
      <div class="lines" aria-hidden="true">
        <div
          v-if="wrong"
          class="band"
          :style="{ top: `${PAD + (wrong - 1) * LINE - scrolled}px` }"
        ></div>
        <pre
          :style="{
            transform: `translateY(${-scrolled}px)`,
          }">{{ before }}<b v-if="wrong">{{ wrong }}</b
          >{{ after }}</pre>
      </div>
      <textarea
        ref="field"
        v-model="html"
        class="html"
        aria-label="HTML of the page"
        :aria-invalid="!!wrong"
        spellcheck="false"
        autocapitalize="off"
        autocomplete="off"
        wrap="off"
        @scroll="scrolled = field!.scrollTop"
      ></textarea>
    </div>
    <!-- On a small screen it is above, with the preview -->
    <button
      v-if="wrong"
      type="button"
      class="problem text-body-2 d-none d-md-block"
      title="Go to the line"
      @click="toProblem"
    >
      {{ problem }}
    </button>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, ref } from 'vue';
import { lineIn, tagAt } from '../utils/markup';

// As in the styles below
const LINE = 20;
const PAD = 12;

const props = defineProps<{
  // What the server finds wrong with it
  problem?: string;
}>();
const html = defineModel<string>({ required: true });

const field = ref<HTMLTextAreaElement>();
const scrolled = ref(0);
const count = computed(() => html.value.split('\n').length);
// The line that is wrong, 0 for none. It can be gone before the server says so.
const wrong = computed(() => {
  const line = lineIn(props.problem ?? '');
  return line <= count.value ? line : 0;
});
const numbers = (from: number, to: number) =>
  Array.from({ length: Math.max(0, to - from + 1) }, (_, n) => from + n);
const before = computed(() =>
  numbers(1, wrong.value ? wrong.value - 1 : count.value)
    .map((n) => `${n}\n`)
    .join('')
);
const after = computed(() =>
  wrong.value
    ? numbers(wrong.value + 1, count.value)
        .map((n) => `\n${n}`)
        .join('')
    : ''
);

const select = (from: number, to: number) => {
  const area = field.value!;
  area.focus();
  area.setSelectionRange(from, to);
  // Browsers don't scroll to a selection
  const line = html.value.slice(0, from).split('\n').length - 1;
  area.scrollTop = PAD + (line + 0.5) * LINE - area.clientHeight / 2;
  // Out from under the preview, which stays above it on a small screen
  area.scrollIntoView?.({ block: 'end' });
};
const toProblem = () => {
  if (!wrong.value) return;
  const lines = html.value.split('\n');
  const from = lines
    .slice(0, wrong.value - 1)
    .reduce((sum, line) => sum + line.length + 1, 0);
  select(from, from + lines[wrong.value - 1]!.length);
};
defineExpose({
  toProblem,
  // Selects the tag of the place with that number
  find: (n: number) => {
    const at = tagAt(html.value, n);
    if (at) select(...at);
  },
  // Puts a tag where the cursor is
  insert: async (tag: string) => {
    const area = field.value!;
    const at = area.selectionStart;
    html.value =
      html.value.slice(0, at) + tag + html.value.slice(area.selectionEnd);
    await nextTick();
    area.focus();
    area.setSelectionRange(at + tag.length, at + tag.length);
  },
});
</script>

<style scoped>
.html-field {
  display: flex;
  flex-direction: column;
  min-height: 280px;
  overflow: hidden;
  border: 1px solid rgba(var(--v-border-color), 0.4);
  border-radius: 4px;
}
.html-field:focus-within {
  outline: 2px solid rgb(var(--v-theme-primary));
  outline-offset: -1px;
}
.html-field.bad {
  border-color: rgb(var(--v-theme-error));
}
.html-field.bad:focus-within {
  outline-color: rgb(var(--v-theme-error));
}
.text {
  position: relative;
  display: flex;
  flex: 1;
  min-height: 0;
  overflow: hidden;
}
.lines,
.html {
  /* In whole pixels, for the numbers to stay beside their lines */
  font:
    13px / 20px ui-monospace,
    Menlo,
    Consolas,
    monospace;
}
.lines {
  flex: none;
  padding: 12px 8px;
  background: rgba(var(--v-theme-on-surface), 0.04);
  color: rgba(var(--v-theme-on-surface), 0.55);
  text-align: right;
  user-select: none;
}
.lines pre {
  height: 0;
  min-width: 2ch;
  font: inherit;
}
.lines b {
  color: rgb(var(--v-theme-error));
}
.band {
  position: absolute;
  left: 0;
  right: 0;
  height: 20px;
  background: rgba(var(--v-theme-error), 0.14);
}
.html {
  position: relative;
  flex: 1;
  min-width: 0;
  padding: 12px;
  border: 0;
  outline: none;
  background: none;
  resize: none;
  tab-size: 2;
}
.problem {
  flex: none;
  padding: 8px 12px;
  border-top: 1px solid rgba(var(--v-theme-error), 0.4);
  background: rgba(var(--v-theme-error), 0.06);
  color: rgb(var(--v-theme-error));
  text-align: left;
}
.problem:focus-visible {
  outline: 2px solid rgb(var(--v-theme-error));
  outline-offset: -2px;
}
</style>
