<template>
  <div class="page-setup">
    <v-select
      :model-value="page?.id"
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
      <!-- Beside all of a schedule's settings where its window has the room -->
      <Teleport :to="side" :disabled="!side">
        <div class="look">
          <LayoutPreview
            :settings="panel"
            :page="shown"
            @problem="(text) => (problem = text)"
          >
            <template #default="{ boxes }">
              <button
                v-for="{ item, style } in boxes.filter((b) =>
                  canPick(b.item.id)
                )"
                :key="item.id"
                type="button"
                class="spot"
                :class="{ picked: item.id === pickedId }"
                :style="style"
                :aria-label="`Set up ${nameOf(item.widget)}`"
                @click="pick(item.id)"
              ></button>
            </template>
          </LayoutPreview>
          <div v-if="problem" class="text-caption text-error text-center mt-3">
            {{ problem }}
          </div>
          <div
            v-else-if="unfinished.length"
            class="text-caption text-medium-emphasis text-center mt-3"
          >
            With examples where something is still to be chosen
          </div>
        </div>
      </Teleport>

      <div class="widgets">
        <div class="d-flex align-center ga-2 mb-1">
          <div class="text-body-2 text-medium-emphasis">
            Widgets on this frame
          </div>
          <v-spacer />
          <v-btn
            variant="text"
            size="small"
            color="primary"
            prepend-icon="mdi-pencil"
            title="Add, swap or move widgets, for every frame with this page"
            @click="editor!.edit(page)"
            >Edit page</v-btn
          >
        </div>
        <div
          v-for="{ item, now, as, todo, opens } in list"
          :key="item.id"
          :ref="(row) => (rows[item.id ?? ''] = row as HTMLElement | null)"
          class="widget"
          :class="{ off: !now }"
        >
          <div class="row">
            <button
              type="button"
              class="name"
              :disabled="!!now && !opens"
              :aria-expanded="opens ? item.id === pickedId : undefined"
              :aria-label="now ? undefined : `Show ${nameOf(as.widget)}`"
              @click="press(item, !!now)"
            >
              <v-icon :icon="widgetIcon(as.widget)" size="20" />
              <span class="texts">
                <span class="text-body-1">{{ nameOf(as.widget) }}</span>
                <span
                  v-if="todo || (now && aboutOf(now))"
                  class="about text-body-2"
                  :class="todo ? 'text-error' : 'text-medium-emphasis'"
                  >{{ todo || aboutOf(now!) }}</span
                >
              </span>
              <v-icon
                v-if="opens"
                :icon="
                  item.id === pickedId ? 'mdi-chevron-up' : 'mdi-chevron-down'
                "
                size="20"
              />
            </button>
            <v-switch
              v-if="item.zone !== 'photo'"
              :model-value="!!now"
              :aria-label="`${nameOf(as.widget)} on this frame`"
              color="primary"
              density="compact"
              hide-details
              class="flex-grow-0"
              @update:model-value="(on) => turn(item, !!on)"
            />
          </div>
          <WidgetForm
            v-if="now && opens && item.id === pickedId"
            :key="now.widget"
            :model-value="now.settings"
            :widget="widgetOf(now.widget)!"
            :missing="missingIn(now)"
            class="settings"
            @update:model-value="
              (settings) => put(item, spotWith(item, now!.widget, settings))
            "
          />
        </div>
      </div>
    </div>
    <PageEditor
      ref="editor"
      :widgets="store.widgets"
      :layouts="store.layouts"
      :panels="[{ key: 'frame', title: 'This frame', settings: panel }]"
      @saved="reload"
    />
  </div>
</template>

<script setup lang="ts">
// The page a frame or a schedule shows, and what it has on it.
import { computed, inject, nextTick, ref, watch } from 'vue';
import type { LayoutSettings, PageItem, Spots } from '../api';
import { useSnackbar } from '../composables/useSnackbar';
import { usePagesStore } from '../stores/pages';
import {
  NO_WIDGET,
  firstSpots,
  onPage,
  onSpot,
  settingsFor,
  spotWith,
  unfinishedOn,
  type FrameData,
} from '../utils/pageSetup';
import { itemAbout, missingSettings, widgetIcon } from '../utils/pages';
import { PREVIEW_SIDE } from '../utils/previewSide';
import LayoutPreview from './LayoutPreview.vue';
import PageEditor from './PageEditor.vue';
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
const { showMessage } = useSnackbar();
const side = inject(PREVIEW_SIDE, ref(null));
const editor = ref<InstanceType<typeof PageEditor>>();

const page = computed(() => store.byId(props.pageId));
const spots = computed(() => props.setups[props.pageId ?? 0] ?? {});
const change = (id: number, to: Spots) =>
  emit('update:setups', { ...props.setups, [id]: to });

// The widget whose settings are open
const pickedId = ref('');
const rows: Record<string, HTMLElement | null> = {};
// The picture can still be of what was there before
const canPick = (id?: string) =>
  list.value.some((one) => one.item.id === id && one.opens);
const pick = async (id = '') => {
  if (!canPick(id)) return;
  pickedId.value = id;
  await nextTick();
  rows[id]?.scrollIntoView?.({ block: 'nearest', behavior: 'smooth' });
};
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
// The settings of those turned off since this was opened, to have them back
const wasOn = ref<Spots>({});
const list = computed(() =>
  (page.value?.items ?? []).map((item) => {
    const now = asSetUp(item);
    const missing = now ? missingIn(now) : [];
    const first = widgetOf(now?.widget ?? '')?.settings.find((s) =>
      missing.includes(s.key)
    );
    return {
      item,
      now,
      as: now ?? item,
      opens: !!now && !!widgetOf(now.widget)?.settings.length,
      todo: first ? `${first.label}: to be chosen` : '',
    };
  })
);

const put = (item: PageItem, spot: Spots[string]) =>
  change(props.pageId!, { ...spots.value, [item.id ?? '']: spot });
const turn = (item: PageItem, on: boolean) => {
  const id = item.id ?? '';
  if (!on) {
    if (pickedId.value === id) pickedId.value = '';
    // Another widget was put there through the API: this leads back to its own
    const spot = spots.value[id] ?? {};
    if (!spot.widget || spot.widget === item.widget) wasOn.value[id] = spot;
    return put(item, { widget: NO_WIDGET });
  }
  const widget = widgetOf(item.widget);
  const start = widget ? settingsFor(widget, props.data) : {};
  const spot =
    wasOn.value[id] ??
    spotWith(item, item.widget, { ...start, ...item.settings });
  put(item, spot);
  const now = { ...item, settings: { ...item.settings, ...spot.settings } };
  // It can't be shown before that is chosen
  if (missingIn(now).length) pickedId.value = id;
};
// A row opens its settings, after turning on what is off
const press = (item: PageItem, on: boolean) => {
  if (!on) turn(item, true);
  if (on && pickedId.value === item.id) pickedId.value = '';
  else void nextTick(() => pick(item.id));
};
const reload = async () => {
  await store.fetch();
  if (store.failed) showMessage('Could not load the page again', true);
};

// The page can have changed since, with places that are new to the frame
watch(page, (now, was) => {
  if (now?.id === was?.id) return;
  pickedId.value = '';
  wasOn.value = {};
});
</script>

<style scoped>
.page-setup {
  container-type: inline-size;
}
.columns {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  align-items: start;
  gap: 16px;
  margin-top: 16px;
}
.look {
  --tall: 260px;
}
@container (min-width: 620px) {
  .columns {
    grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
    gap: 24px;
  }
  .columns > .look {
    --tall: 360px;
    position: sticky;
    top: 16px;
    grid-area: 1 / 2;
  }
}
.widget {
  border-top: 1px solid rgba(var(--v-border-color), var(--v-border-opacity));
}
.row {
  display: flex;
  align-items: center;
  gap: 12px;
  min-height: 44px;
  /* The knob of a switch reaches over its edge */
  padding-right: 8px;
}
.name {
  display: flex;
  flex: 1;
  align-items: center;
  gap: 16px;
  min-width: 0;
  min-height: 44px;
  padding: 4px;
  border: 0;
  border-radius: 4px;
  background: none;
  color: inherit;
  text-align: start;
  cursor: pointer;
}
.name:disabled {
  cursor: default;
}
.name:not(:disabled):hover {
  background: rgba(var(--v-theme-on-surface), 0.04);
}
.name:focus-visible {
  outline: 2px solid rgb(var(--v-theme-primary));
}
.texts {
  display: flex;
  flex: 1;
  flex-wrap: wrap;
  align-items: baseline;
  column-gap: 12px;
  min-width: 0;
}
.about {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.off .name {
  opacity: 0.6;
}
.settings {
  padding: 8px 4px 20px 40px;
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
