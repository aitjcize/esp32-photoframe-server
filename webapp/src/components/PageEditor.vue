<template>
  <v-dialog
    v-model="open"
    max-width="1100px"
    :height="smAndDown ? undefined : 'min(92vh, 860px)'"
    :fullscreen="smAndDown"
    persistent
    scrollable
  >
    <v-card v-if="draft" class="page-editor">
      <v-card-title>{{ draft.id ? 'Edit page' : 'New page' }}</v-card-title>
      <v-card-text>
        <div class="columns">
          <div class="preview">
            <LayoutPreview
              :settings="settings"
              :collage="false"
              :frame="device.id!"
              :page="shown"
              @problem="(text) => (previewProblem = text)"
            />
            <v-alert
              v-if="previewProblem"
              type="warning"
              variant="tonal"
              density="compact"
              class="mt-3"
              >{{ previewProblem }}</v-alert
            >
          </div>
          <div>
            <v-text-field
              v-model="draft.name"
              label="Name"
              variant="outlined"
              density="compact"
              maxlength="60"
              :error-messages="
                tried && !draft.name.trim() ? 'Give the page a name' : ''
              "
              class="mt-2"
            />
            <div class="text-body-1 font-weight-medium mb-3">Layout</div>
            <div class="d-flex flex-wrap ga-3 mb-4">
              <v-card
                v-for="opt in layoutOptions"
                :key="opt.value"
                :variant="draft.layout === opt.value ? 'outlined' : 'flat'"
                :color="draft.layout === opt.value ? 'primary' : undefined"
                class="layout pa-2 text-center"
                @click="setLayout(opt.value)"
              >
                <div
                  class="mb-1"
                  v-html="getLayoutPreviewSvg(opt.value, orientation)"
                ></div>
                <div class="text-caption">{{ opt.title }}</div>
              </v-card>
            </div>
            <v-alert
              v-if="lost.length"
              type="info"
              variant="tonal"
              density="compact"
              class="mb-4"
            >
              This layout has no place for
              {{ lost.map((item) => nameOf(item)).join(', ') }}.
            </v-alert>

            <div v-for="zone in layout.zones" :key="zone" class="zone mb-5">
              <div class="d-flex align-center mb-1">
                <div class="text-body-1 font-weight-medium">
                  {{ zoneTitle(layout.id, zone) }}
                </div>
                <v-spacer />
                <v-menu :max-height="420">
                  <template #activator="{ props: menu }">
                    <v-btn
                      v-bind="menu"
                      size="small"
                      variant="text"
                      color="primary"
                      prepend-icon="mdi-plus"
                      :disabled="draft.items.length >= MAX_PAGE_ITEMS"
                      :aria-label="`Add widget: ${zoneTitle(layout.id, zone)}`"
                      >Add widget</v-btn
                    >
                  </template>
                  <v-list max-width="420">
                    <v-list-item
                      v-for="w in widgetsFor(widgets, layout, zone)"
                      :key="w.id"
                      :title="w.name"
                      :subtitle="w.description"
                      @click="add(w, zone)"
                    />
                  </v-list>
                </v-menu>
              </div>
              <v-expansion-panels
                v-if="inZone(zone).length"
                v-model="opened"
                multiple
                variant="accordion"
              >
                <v-expansion-panel
                  v-for="item in inZone(zone)"
                  :key="item.key"
                  :value="item.key"
                  elevation="0"
                  class="item"
                >
                  <v-expansion-panel-title class="py-2">
                    <div class="text-truncate">
                      {{ nameOf(item) }}
                      <span
                        v-if="summaryOf(item)"
                        class="text-body-2 text-grey ml-2"
                        >{{ summaryOf(item) }}</span
                      >
                    </div>
                  </v-expansion-panel-title>
                  <v-expansion-panel-text>
                    <v-select
                      v-if="zone === 'cards'"
                      :model-value="item.size || ''"
                      :items="CARD_SIZES"
                      label="Size of the card"
                      variant="outlined"
                      density="compact"
                      hide-details
                      class="mt-1 mb-3"
                      @update:model-value="
                        (size: string) => change(item, { size })
                      "
                    />
                    <WidgetForm
                      v-if="widgetOf(item)"
                      :model-value="item.settings"
                      :widget="widgetOf(item)!"
                      :missing="tried ? missingIn(item) : []"
                      class="mt-1"
                      @update:model-value="
                        (settings) => change(item, { settings })
                      "
                    />
                    <div v-else class="text-body-2 text-grey">
                      This server no longer has this widget.
                    </div>
                    <div class="d-flex align-center mt-2">
                      <v-btn
                        icon="mdi-arrow-up"
                        size="small"
                        variant="text"
                        title="Move up"
                        :disabled="inZone(zone)[0] === item"
                        @click="move(item, -1)"
                      />
                      <v-btn
                        icon="mdi-arrow-down"
                        size="small"
                        variant="text"
                        title="Move down"
                        :disabled="inZone(zone).at(-1) === item"
                        @click="move(item, 1)"
                      />
                      <v-spacer />
                      <v-btn
                        size="small"
                        variant="text"
                        color="error"
                        prepend-icon="mdi-delete"
                        @click="remove(item)"
                        >Remove</v-btn
                      >
                    </div>
                  </v-expansion-panel-text>
                </v-expansion-panel>
              </v-expansion-panels>
              <div v-else class="text-body-2 text-grey">Nothing here yet.</div>
            </div>
          </div>
        </div>
      </v-card-text>
      <v-card-actions>
        <span v-if="problem" class="text-body-2 text-error ml-2">{{
          problem
        }}</span>
        <v-spacer />
        <v-btn color="grey" variant="text" @click="open = false">Cancel</v-btn>
        <v-btn color="primary" :loading="saving" @click="save">Save page</v-btn>
      </v-card-actions>
    </v-card>
  </v-dialog>
</template>

<script setup lang="ts">
// A page of a frame: its name, layout and the widgets on it.
import { computed, ref } from 'vue';
import { useDisplay } from 'vuetify';
import {
  savePage,
  type Device,
  type FramePage,
  type LayoutSettings,
  type PageItem,
  type PageLayout,
  type Widget,
} from '../api';
import { getLayoutPreviewSvg } from '../utils/deviceSettings';
import { getApiError } from '../utils/errors';
import {
  CARD_SIZES,
  MAX_PAGE_ITEMS,
  defaultSettings,
  fitToLayout,
  missingSettings,
  moveItem,
  pageLayoutsFor,
  widgetsFor,
  zoneTitle,
} from '../utils/pages';
import LayoutPreview from './LayoutPreview.vue';
import WidgetForm from './WidgetForm.vue';

const props = defineProps<{
  device: Partial<Device>;
  settings: LayoutSettings;
  widgets: Widget[];
  layouts: PageLayout[];
}>();
const emit = defineEmits<{ saved: [FramePage] }>();
const { smAndDown } = useDisplay();

// key tells two of the same widget apart
type Item = PageItem & { key: number };
type Draft = Omit<FramePage, 'id' | 'items'> & { id?: number; items: Item[] };

const open = ref(false);
const draft = ref<Draft>();
const opened = ref<number[]>([]);
const lost = ref<Item[]>([]);
const tried = ref(false);
const saving = ref(false);
const problem = ref('');
const previewProblem = ref('');
// What to fit to another layout: the page as it was last edited, so going
// through the layouts loses nothing
let edited: Item[] = [];
let keys = 0;

const edit = (page: Omit<FramePage, 'id'> & { id?: number }) => {
  draft.value = {
    ...page,
    items: page.items.map((item) => ({
      ...item,
      settings: item.settings ?? {},
      key: ++keys,
    })),
  };
  edited = draft.value.items;
  opened.value = [];
  lost.value = [];
  tried.value = false;
  problem.value = '';
  previewProblem.value = '';
  open.value = true;
};
defineExpose({ edit });

const orientation = computed(() => {
  const { orientation, width, height } = props.settings;
  return orientation || (height > width ? 'portrait' : 'landscape');
});
const layoutOptions = computed(() =>
  pageLayoutsFor(orientation.value, draft.value?.layout)
);
const layoutCalled = (id?: string) =>
  props.layouts.find((l) => l.id === id) ?? props.layouts[0];
const layout = computed(() => layoutCalled(draft.value?.layout));

const widgetOf = (item: PageItem) =>
  props.widgets.find((w) => w.id === item.widget);
const nameOf = (item: PageItem) => widgetOf(item)?.name ?? item.widget;
const summaryOf = ({ settings }: PageItem) => {
  const what = settings.title || settings.entity || settings.entities;
  return Array.isArray(what) ? what.join(', ') : what;
};
const missingIn = (item: PageItem) => {
  const widget = widgetOf(item);
  return widget ? missingSettings(widget, item).map((s) => s.key) : [];
};
const inZone = (zone: string) =>
  draft.value!.items.filter((item) => item.zone === zone);

// What the server takes: without the widgets it no longer has
const items = computed<PageItem[]>(() =>
  (draft.value?.items ?? [])
    .filter(widgetOf)
    .map(({ zone, widget, size, settings }) => ({
      zone,
      widget,
      size: size || '',
      settings,
    }))
);
const shown = computed(() => ({
  layout: draft.value?.layout ?? '',
  items: items.value,
}));

const setItems = (next: Item[]) => {
  draft.value!.items = edited = next;
  lost.value = [];
  problem.value = '';
};
const change = (item: Item, to: Partial<Item>) =>
  setItems(
    draft.value!.items.map((one) =>
      one.key === item.key ? { ...one, ...to } : one
    )
  );
const add = (widget: Widget, zone: string) => {
  const key = ++keys;
  setItems([
    ...draft.value!.items,
    { key, zone, widget: widget.id, settings: defaultSettings(widget) },
  ]);
  opened.value = [key];
};
const remove = (item: Item) =>
  setItems(draft.value!.items.filter((one) => one.key !== item.key));
const move = (item: Item, by: -1 | 1) =>
  setItems(
    moveItem(
      draft.value!.items,
      draft.value!.items.findIndex((one) => one.key === item.key),
      by
    )
  );
const setLayout = (id: string) => {
  const fitted = fitToLayout(edited, layoutCalled(id), props.widgets);
  draft.value!.layout = id;
  draft.value!.items = fitted.items;
  lost.value = fitted.lost;
};

const save = async () => {
  const page = draft.value!;
  tried.value = true;
  const unfinished = page.items.filter((item) => missingIn(item).length);
  if (unfinished.length) {
    opened.value = unfinished.map((item) => item.key);
    problem.value = `Not finished: ${unfinished.map(nameOf).join(', ')}`;
    return;
  }
  if (!page.name.trim()) return;
  saving.value = true;
  problem.value = '';
  try {
    const saved = await savePage(props.device.id!, {
      id: page.id,
      name: page.name.trim(),
      ...shown.value,
    });
    emit('saved', saved);
    open.value = false;
  } catch (e) {
    problem.value = getApiError(e, 'Could not save the page');
  } finally {
    saving.value = false;
  }
};
</script>

<style scoped>
.layout {
  width: 100px;
}
.item {
  border: 1px solid rgba(var(--v-border-color), var(--v-border-opacity));
}
/* As large a preview as there is room for beside the options, or above them */
.preview {
  position: sticky;
  top: -16px;
  z-index: 2;
  padding-block: 16px 12px;
  background: rgb(var(--v-theme-surface));
}
@media (min-width: 960px) {
  .columns {
    display: grid;
    grid-template-columns: minmax(0, 440px) minmax(0, 1fr);
    column-gap: 32px;
  }
  .preview {
    --tall: min(560px, 100vh - 260px);
    order: 1;
    align-self: start;
    padding-inline: 12px;
  }
}
</style>
