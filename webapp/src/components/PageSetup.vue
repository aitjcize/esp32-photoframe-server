<template>
  <div class="page-setup">
    <v-select
      :model-value="pageId"
      :items="store.pages"
      item-title="name"
      item-value="id"
      label="Page"
      variant="outlined"
      density="compact"
      no-data-text="No pages yet"
      :hint="store.pages.length ? '' : 'Make one in the Pages tab first'"
      :hide-details="!!store.pages.length"
      persistent-hint
      @update:model-value="choose"
    />
    <div v-if="page" class="columns">
      <div class="look">
        <LayoutPreview
          :settings="panel"
          :page="shown"
          @problem="(text) => (problem = text)"
        >
          <template #default="{ boxes }">
            <button
              v-for="{ item, style } in boxes"
              :key="item.id"
              type="button"
              class="spot"
              :class="{ picked: item.id === pickedId }"
              :style="style"
              :aria-label="`Set up ${nameOf(item.widget)}`"
              @click="pickedId = item.id ?? ''"
            ></button>
          </template>
        </LayoutPreview>
        <div class="text-caption text-center mt-2">
          <span v-if="problem" class="text-error">{{ problem }}</span>
          <span v-else class="text-medium-emphasis">{{
            unfinished.length
              ? 'With examples where something is still to be chosen'
              : 'What is chosen here is for this frame only'
          }}</span>
        </div>
      </div>

      <div v-if="picked">
        <v-btn
          variant="text"
          size="small"
          class="px-1 mb-3"
          prepend-icon="mdi-arrow-left"
          @click="pickedId = ''"
          >All widgets</v-btn
        >
        <v-select
          v-if="picked.zone !== 'photo'"
          :model-value="current?.widget ?? NO_WIDGET"
          :items="choices"
          label="Shows"
          variant="outlined"
          density="compact"
          hide-details
          class="mb-4"
          @update:model-value="swap"
        />
        <WidgetForm
          v-if="current && widgetOf(current.widget)"
          :key="`${pickedId} ${current.widget}`"
          :model-value="current.settings"
          :widget="widgetOf(current.widget)!"
          :missing="missingIn(current)"
          @update:model-value="set"
        />
      </div>
      <v-list v-else density="compact" class="py-0 bg-transparent">
        <v-list-item
          v-for="{ item, now, todo } in list"
          :key="item.id"
          class="px-2"
          rounded
          :prepend-icon="now ? widgetIcon(now.widget) : 'mdi-minus'"
          append-icon="mdi-chevron-right"
          :title="nameOf((now ?? item).widget)"
          :subtitle="now ? todo || aboutOf(now) : 'Not shown'"
          :base-color="todo ? 'error' : undefined"
          @click="pickedId = item.id ?? ''"
        />
      </v-list>
    </div>
  </div>
</template>

<script setup lang="ts">
// The page a frame or a schedule shows, and what it has on it.
import { computed, ref, watch } from 'vue';
import type { LayoutSettings, PageItem, Spots } from '../api';
import { usePagesStore } from '../stores/pages';
import {
  NO_WIDGET,
  firstSpots,
  onPage,
  onSpot,
  settingsFor,
  spotWith,
  unfinishedOn,
  widgetsForSpot,
  type FrameData,
} from '../utils/pageSetup';
import { itemAbout, missingSettings, widgetIcon } from '../utils/pages';
import LayoutPreview from './LayoutPreview.vue';
import WidgetForm from './WidgetForm.vue';

const props = defineProps<{
  pageId: number | null;
  // What it has on each page it showed
  setups: Record<number, Spots>;
  // The frame, for the preview
  panel: LayoutSettings;
  data: FrameData;
}>();
const emit = defineEmits<{
  'update:pageId': [number];
  'update:setups': [Record<number, Spots>];
}>();
const store = usePagesStore();

const page = computed(() => store.byId(props.pageId));
const spots = computed(() => props.setups[props.pageId ?? 0] ?? {});
const change = (id: number, to: Spots) =>
  emit('update:setups', { ...props.setups, [id]: to });

const pickedId = ref('');
const problem = ref('');
const choose = (id: number) => {
  pickedId.value = '';
  problem.value = '';
  const chosen = store.byId(id);
  if (chosen && !props.setups[id]) {
    change(id, firstSpots(chosen, store.widgets, props.data));
  }
  emit('update:pageId', id);
};

const widgetOf = (id: string) => store.widgets.find((w) => w.id === id);
const nameOf = (id: string) => widgetOf(id)?.name ?? id;
const asSetUp = (item: PageItem) =>
  onSpot(
    page.value!,
    item,
    spots.value[item.id ?? ''],
    store.widgets,
    store.layouts
  );
const missingIn = (item: PageItem) => {
  const widget = widgetOf(item.widget);
  return widget ? missingSettings(widget, item).map((s) => s.key) : [];
};
const aboutOf = (item: PageItem) => itemAbout(item, widgetOf(item.widget));

const shown = computed(() => ({
  layout: page.value?.layout ?? '',
  items: page.value
    ? onPage(page.value, spots.value, store.widgets, store.layouts).filter(
        (item) => widgetOf(item.widget)
      )
    : [],
}));
const unfinished = computed(() =>
  page.value
    ? unfinishedOn(page.value, spots.value, store.widgets, store.layouts)
    : []
);
const list = computed(() =>
  (page.value?.items ?? []).map((item) => {
    const now = asSetUp(item);
    const missing = now ? missingIn(now) : [];
    const first = widgetOf(now?.widget ?? '')?.settings.find((s) =>
      missing.includes(s.key)
    );
    return { item, now, todo: first ? `${first.label}: to be chosen` : '' };
  })
);

const picked = computed(() =>
  page.value?.items.find((item) => item.id && item.id === pickedId.value)
);
const current = computed(() => picked.value && asSetUp(picked.value));
const choices = computed(() => [
  ...widgetsForSpot(
    page.value!,
    picked.value!,
    spots.value,
    store.widgets,
    store.layouts
  ).map((w) => ({ title: w.name, value: w.id })),
  { title: 'Nothing', value: NO_WIDGET },
]);
const put = (spot: Spots[string]) =>
  change(props.pageId!, { ...spots.value, [pickedId.value]: spot });
const swap = (id: string) => {
  if (id === NO_WIDGET) return put({ widget: NO_WIDGET });
  const own = picked.value!;
  const start = settingsFor(widgetOf(id)!, props.data);
  put(
    spotWith(own, id, id === own.widget ? { ...start, ...own.settings } : start)
  );
};
const set = (settings: Record<string, any>) =>
  put(spotWith(picked.value!, current.value!.widget, settings));

// The page can have changed since, with places that are new to the frame
watch(page, (now, before) => {
  if (now?.id !== before?.id) pickedId.value = '';
});
</script>

<style scoped>
.page-setup {
  container-type: inline-size;
}
.columns {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 16px;
  margin-top: 16px;
}
@container (min-width: 620px) {
  .columns {
    grid-template-columns: minmax(0, 5fr) minmax(0, 4fr);
    gap: 24px;
  }
}
.look {
  --tall: 260px;
}
.spot {
  position: absolute;
  border: 0;
  border-radius: 4px;
  background: none;
  cursor: pointer;
}
.spot:hover {
  box-shadow: inset 0 0 0 2px rgba(var(--v-theme-primary), 0.5);
}
.spot:focus-visible,
.spot.picked {
  outline: none;
  box-shadow: inset 0 0 0 3px rgb(var(--v-theme-primary));
}
</style>
