<template>
  <v-dialog
    v-model="open"
    max-width="1240px"
    :height="smAndDown ? undefined : 'min(94vh, 900px)'"
    :fullscreen="smAndDown"
    persistent
    scrollable
  >
    <v-card v-if="draft" class="page-editor">
      <v-card-text class="pa-0">
        <div class="columns" :class="{ code: inHtml }">
          <div class="stage">
            <v-select
              v-if="panels.length > 1"
              v-model="panelKey"
              :items="panels"
              item-title="title"
              item-value="key"
              label="Seen on"
              variant="outlined"
              density="compact"
              hide-details
              class="seen-on"
            />
            <div class="center">
              <LayoutPreview
                :settings="panel.settings"
                :page="shown"
                @drawn="
                  (items, none, cut) => {
                    inPage = items;
                    unseen = none;
                    cramped = cut;
                  }
                "
                @problem="(text) => (previewProblem = text)"
              >
                <template #default="{ boxes }">
                  <!-- Not a button: Firefox can't drag those -->
                  <div
                    v-for="{ item, style } in boxes"
                    :key="(item as Item).key ?? item.id"
                    role="button"
                    tabindex="0"
                    class="spot"
                    :class="{
                      picked: picked && picked.key === (item as Item).key,
                      target: over === (item as Item).key,
                    }"
                    :style="style"
                    :aria-label="`Edit ${nameOf(item)}`"
                    v-bind="inHtml ? {} : dragging(item as Item)"
                    @click="inHtml ? find(item.id) : pick((item as Item).key)"
                    @keydown.enter.space.prevent="
                      inHtml ? find(item.id) : pick((item as Item).key)
                    "
                  ></div>
                </template>
              </LayoutPreview>
            </div>
            <div class="text-body-2 text-medium-emphasis text-center">
              <span v-if="previewProblem" class="text-error">{{
                previewProblem
              }}</span>
              <template v-else-if="unseen.length"
                >Takes no space here: {{ unseen.map(nameOf).join(', ') }}. To be
                seen it needs a size.</template
              >
              <span v-else-if="cramped.length" class="text-warning"
                >{{ cramped.map(nameOf).join(', ') }}
                {{ cramped.length > 1 ? "don't" : "doesn't" }} fit here. Give
                {{ cramped.length > 1 ? 'them' : 'it' }} more space, or the page
                fewer widgets.</span
              >
              <template v-else>{{
                inHtml
                  ? 'Click a widget to find it in the HTML'
                  : canArrange
                    ? 'Click a widget to change it, or drag it to another place'
                    : 'Click a widget to change it'
              }}</template>
            </div>
          </div>

          <div class="options">
            <!-- One widget -->
            <template v-if="picked && !inHtml">
              <v-btn
                variant="text"
                size="small"
                class="px-1 mb-3"
                prepend-icon="mdi-arrow-left"
                @click="pickedKey = 0"
                >All widgets</v-btn
              >
              <div class="d-flex align-center ga-3 mb-1">
                <v-icon :icon="widgetIcon(picked.widget)" />
                <div class="text-h6">{{ nameOf(picked) }}</div>
              </div>
              <p class="text-body-2 text-medium-emphasis mb-4">
                {{
                  pickedWidget?.description ??
                  'This server no longer has this widget.'
                }}
              </p>
              <template v-if="pickedWidget">
                <v-select
                  v-if="places.length > 1"
                  :model-value="picked.zone"
                  :items="places"
                  label="Place"
                  variant="outlined"
                  density="compact"
                  hide-details
                  class="mb-4"
                  @update:model-value="place"
                />
                <template v-if="picked.zone === 'cards'">
                  <div id="card-size" class="text-body-2 mb-1">Card size</div>
                  <v-btn-toggle
                    :model-value="picked.size || ''"
                    mandatory
                    divided
                    variant="outlined"
                    density="compact"
                    color="primary"
                    class="mb-4 sizes"
                    aria-labelledby="card-size"
                    @update:model-value="(size: string) => change({ size })"
                  >
                    <v-btn
                      v-for="size in CARD_SIZES"
                      :key="size.value"
                      :value="size.value"
                      size="small"
                      >{{ size.title }}</v-btn
                    >
                  </v-btn-toggle>
                  <template v-if="!pickedWidget.edge">
                    <div class="text-body-2 mb-1">Card color</div>
                    <div class="d-flex flex-wrap ga-2">
                      <button
                        v-for="color in CARD_COLORS"
                        :key="color.value"
                        type="button"
                        class="swatch"
                        :style="{ background: color.paint }"
                        :title="color.title"
                        :aria-pressed="colorOf(picked) === color.value"
                        @click="change({ color: color.value })"
                      ></button>
                      <v-menu :close-on-content-click="false">
                        <template #activator="{ props: menu }">
                          <button
                            v-bind="menu"
                            type="button"
                            class="swatch other"
                            :style="{ background: paintOf(picked) }"
                            title="Another color"
                            :aria-pressed="colorOf(picked).startsWith('#')"
                          >
                            <v-icon
                              icon="mdi-eyedropper-variant"
                              size="16"
                              :color="onPaint(paintOf(picked))"
                            />
                          </button>
                        </template>
                        <v-color-picker
                          :model-value="paintOf(picked)"
                          mode="hex"
                          :modes="['hex']"
                          @update:model-value="paint"
                        />
                      </v-menu>
                    </div>
                    <p class="text-caption text-medium-emphasis mt-2 mb-4">
                      {{
                        isMixed(colorOf(picked))
                          ? 'The frame mixes this color from dots of its own. On a black and white or gray frame the card is white or black.'
                          : 'The frame’s own colors, which are the clearest.'
                      }}
                    </p>
                  </template>
                </template>
                <WidgetForm
                  :key="picked.key"
                  :model-value="picked.settings"
                  :widget="lookOf(pickedWidget)"
                  :missing="tried ? missingIn(picked) : []"
                  @update:model-value="(settings) => change({ settings })"
                />
                <p
                  v-if="ofFrame.length"
                  class="text-body-2 text-medium-emphasis mt-3"
                >
                  Chosen on each frame that shows the page:
                  {{ ofFrame.map((s) => s.label.toLowerCase()).join(', ') }}.
                </p>
              </template>
              <div class="d-flex align-center mt-4">
                <template v-if="inZone(picked.zone).length > 1">
                  <v-btn
                    icon="mdi-arrow-up"
                    size="small"
                    variant="text"
                    title="Move forward"
                    :disabled="inZone(picked.zone)[0] === picked"
                    @click="move(-1)"
                  />
                  <v-btn
                    icon="mdi-arrow-down"
                    size="small"
                    variant="text"
                    title="Move back"
                    :disabled="inZone(picked.zone).at(-1) === picked"
                    @click="move(1)"
                  />
                </template>
                <v-spacer />
                <v-btn
                  v-if="picked.zone !== 'photo'"
                  size="small"
                  variant="text"
                  color="error"
                  prepend-icon="mdi-delete"
                  @click="remove"
                  >Remove</v-btn
                >
              </div>
            </template>

            <!-- The page -->
            <template v-else>
              <div class="text-h6 mb-4">
                {{ draft.id ? 'Edit page' : 'New page' }}
              </div>
              <v-text-field
                v-model="draft.name"
                label="Name"
                variant="outlined"
                density="compact"
                maxlength="60"
                :error-messages="
                  tried && !draft.name.trim() ? 'Give the page a name' : ''
                "
                class="mb-2"
              />
              <p
                v-if="draft.devices?.length"
                class="text-body-2 text-medium-emphasis mb-4"
              >
                Changes show on every frame with this page:
                {{ draft.devices.map((d) => d.name).join(', ') }}.
              </p>
              <template v-if="inHtml">
                <div class="d-flex align-center ga-2 mb-2">
                  <v-btn
                    v-if="asLayout"
                    variant="text"
                    size="small"
                    class="px-1"
                    prepend-icon="mdi-arrow-left"
                    title="Without the changes made to the HTML"
                    @click="backToLayout"
                    >Back</v-btn
                  >
                  <v-spacer />
                  <v-menu :max-height="460">
                    <template #activator="{ props: menu }">
                      <v-btn
                        v-bind="menu"
                        variant="tonal"
                        size="small"
                        color="primary"
                        prepend-icon="mdi-plus"
                        >Insert</v-btn
                      >
                    </template>
                    <v-list max-width="380">
                      <v-list-item
                        prepend-icon="mdi-plus-box-outline"
                        title="Placeholder"
                        subtitle="Each frame with the page chooses what is there"
                        @click="insert(tagFor())"
                      />
                      <v-divider class="my-1" />
                      <v-list-item
                        v-for="widget in widgets.filter(offered)"
                        :key="widget.id"
                        :prepend-icon="widgetIcon(widget.id)"
                        :title="widget.name"
                        :subtitle="widget.description"
                        @click="insert(tagFor(widget))"
                      />
                      <v-list-item
                        v-if="!widgets.every(offered)"
                        prepend-icon="mdi-home-assistant"
                        :title="CONNECT_HOME.title"
                        :subtitle="CONNECT_HOME.about"
                        @click="connectHome!.open()"
                      />
                    </v-list>
                  </v-menu>
                </div>
                <textarea
                  ref="code"
                  v-model="draft.html"
                  class="html"
                  aria-label="HTML of the page"
                  spellcheck="false"
                  autocapitalize="off"
                  autocomplete="off"
                  wrap="off"
                ></textarea>
                <p class="text-body-2 text-medium-emphasis mt-2">
                  Any HTML and CSS, without scripts.
                  <a
                    :href="GUIDE"
                    target="_blank"
                    rel="noopener"
                    class="text-primary"
                    >How to write a page</a
                  >, also for an AI assistant to read.
                </p>
              </template>
              <template v-else>
                <div
                  id="page-layout"
                  class="text-body-2 text-medium-emphasis mb-1"
                >
                  Layout
                </div>
                <div
                  class="layouts mb-5"
                  role="group"
                  aria-labelledby="page-layout"
                >
                  <button
                    v-for="one in layoutChoices(layouts, edited.layout)"
                    :key="one.id"
                    type="button"
                    class="layout"
                    :aria-pressed="
                      draft.layout === one.id ||
                      (!!PAGE_LAYOUTS[one.id] &&
                        PAGE_LAYOUTS[draft.layout] === PAGE_LAYOUTS[one.id])
                    "
                    @click="setLayout(one.id)"
                  >
                    <span
                      class="d-flex justify-center"
                      v-html="layoutSketch(one.id)"
                    ></span>
                    <span class="text-caption">{{ PAGE_LAYOUTS[one.id] }}</span>
                  </button>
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

                <template v-for="zone in layout.zones" :key="zone">
                  <template v-if="inZone(zone).length">
                    <div class="text-body-2 text-medium-emphasis">
                      {{ zoneTitle(layout.id, zone) }}
                    </div>
                    <v-list density="compact" class="mb-2 py-0 bg-transparent">
                      <v-list-item
                        v-for="item in inZone(zone)"
                        :key="item.key"
                        class="item px-2"
                        :class="{ target: over === item.key }"
                        rounded
                        v-bind="dragging(item)"
                        :prepend-icon="widgetIcon(item.widget)"
                        :append-icon="
                          inZone(zone).length > 1
                            ? 'mdi-drag'
                            : 'mdi-chevron-right'
                        "
                        :title="nameOf(item)"
                        :subtitle="
                          tried && missingIn(item).length
                            ? 'Not finished'
                            : itemAbout(item)
                        "
                        :base-color="
                          tried && missingIn(item).length ? 'error' : undefined
                        "
                        @click="pick(item.key)"
                      />
                    </v-list>
                  </template>
                </template>
                <v-menu :max-height="460" location="top">
                  <template #activator="{ props: menu }">
                    <v-btn
                      v-bind="menu"
                      variant="tonal"
                      color="primary"
                      block
                      class="mt-2"
                      prepend-icon="mdi-plus"
                      :disabled="!choices.length"
                      >Add widget</v-btn
                    >
                  </template>
                  <v-list max-width="380">
                    <v-list-item
                      v-for="{ widget, zone } in choices.filter((c) =>
                        offered(c.widget)
                      )"
                      :key="widget.id"
                      :prepend-icon="widgetIcon(widget.id)"
                      :title="widget.name"
                      :subtitle="widget.description"
                      @click="add(widget, zone)"
                    />
                    <v-list-item
                      v-if="!choices.every((c) => offered(c.widget))"
                      prepend-icon="mdi-home-assistant"
                      :title="CONNECT_HOME.title"
                      :subtitle="CONNECT_HOME.about"
                      @click="connectHome!.open()"
                    />
                  </v-list>
                </v-menu>
                <v-btn
                  variant="text"
                  block
                  class="mt-2"
                  prepend-icon="mdi-code-tags"
                  :loading="turning"
                  title="For a page that looks any way you like"
                  @click="toHtml"
                  >Edit as HTML</v-btn
                >
              </template>
            </template>
          </div>
        </div>
      </v-card-text>
      <v-divider />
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
  <ConfirmDialog ref="confirmDialog" />
  <HomeAssistantDialog ref="connectHome" />
</template>

<script setup lang="ts">
// A page, edited on a preview of it: a click on a widget opens its settings.
import { computed, nextTick, ref } from 'vue';
import { useDisplay } from 'vuetify';
import {
  pageAsHtml,
  savePage,
  type Page,
  type PageItem,
  type PageLayout,
  type Widget,
} from '../api';
import { usePagesStore } from '../stores/pages';
import { getLayoutPreviewSvg } from '../utils/deviceSettings';
import { getApiError } from '../utils/errors';
import {
  CARD_COLORS,
  CARD_SIZES,
  CONNECT_HOME,
  HTML_LAYOUT,
  PAGE_LAYOUTS,
  addable,
  cardPaint,
  defaultSettings,
  fitToLayout,
  isMixed,
  isOfFrame,
  itemAbout,
  lookOf,
  missingSettings,
  layoutChoices,
  moveItem,
  moveTo,
  needsHome,
  onPaint,
  panelFor,
  tagAt,
  tagFor,
  widgetIcon,
  zoneTitle,
  type Panel,
} from '../utils/pages';
import ConfirmDialog from './ConfirmDialog.vue';
import HomeAssistantDialog from './HomeAssistantDialog.vue';
import LayoutPreview from './LayoutPreview.vue';
import WidgetForm from './WidgetForm.vue';

const props = defineProps<{
  widgets: Widget[];
  layouts: PageLayout[];
  // What the page can be looked at on
  panels: Panel[];
}>();
const emit = defineEmits<{ saved: [Page] }>();
const { smAndDown } = useDisplay();

// key tells two of the same widget apart
type Item = PageItem & { key: number };
type Edited = Omit<Page, 'id'> & { id?: number };
type Draft = Omit<Edited, 'items'> & { items: Item[] };

const open = ref(false);
const draft = ref<Draft>();
const pickedKey = ref(0);
const panelKey = ref('');
const lost = ref<Item[]>([]);
const tried = ref(false);
const saving = ref(false);
const problem = ref('');
const previewProblem = ref('');
// What to fit to another layout: the page as it was last edited, so going
// through the layouts loses nothing
const edited = ref<{ layout: string; items: Item[] }>({
  layout: '',
  items: [],
});
let keys = 0;
const keyed = (item: PageItem | Item): Item =>
  'key' in item
    ? item
    : { ...item, settings: item.settings ?? {}, key: ++keys };

const edit = (page: Edited) => {
  draft.value = { ...page, items: page.items.map((item) => keyed(item)) };
  edited.value = { layout: page.layout, items: draft.value.items };
  panelKey.value = panelFor(props.panels, page.devices).key;
  pickedKey.value = 0;
  lost.value = [];
  tried.value = false;
  problem.value = '';
  previewProblem.value = '';
  asLayout.value = undefined;
  unseen.value = [];
  cramped.value = [];
  dragged.value = over.value = 0;
  open.value = true;
};
defineExpose({ edit });

const panel = computed(
  () => props.panels.find((p) => p.key === panelKey.value) ?? props.panels[0]
);
const layoutCalled = (id?: string) =>
  props.layouts.find((l) => l.id === id) ?? props.layouts[0];
const layout = computed(() => layoutCalled(draft.value?.layout));

const widgetOf = (item: PageItem) =>
  props.widgets.find((w) => w.id === item.widget);
const nameOf = (item: PageItem) =>
  widgetOf(item)?.name ?? (item.widget || item.label || 'the placeholder');
const missingIn = (item: PageItem) => {
  const widget = widgetOf(item);
  return widget ? missingSettings(lookOf(widget), item).map((s) => s.key) : [];
};
const colorOf = (item: PageItem) =>
  item.color || widgetOf(item)?.color || 'white';
const paintOf = (item: PageItem) => cardPaint(colorOf(item));
// The picker tells of its color when it opens too
const paint = (color: string) => {
  const hex = color.slice(0, 7).toLowerCase();
  if (picked.value && hex !== paintOf(picked.value)) change({ color: hex });
};
const inZone = (zone: string) =>
  draft.value!.items.filter((item) => item.zone === zone);

const picked = computed(() =>
  draft.value?.items.find((item) => item.key === pickedKey.value)
);
const pickedWidget = computed(() => picked.value && widgetOf(picked.value));
const ofFrame = computed(
  () => pickedWidget.value?.settings.filter(isOfFrame) ?? []
);
const pick = (key: number) => {
  if (placed(key)) pickedKey.value = key;
};
// Where else on the page it can go
const places = computed(() =>
  layout.value.zones
    .filter((zone) =>
      pickedWidget.value?.sizes.includes(layout.value.sizes[zone])
    )
    .map((zone) => ({ title: zoneTitle(layout.value.id, zone), value: zone }))
);

// Without the widgets the server no longer has, which it would refuse. The
// preview hands the keys back with the places.
const items = computed(() => (draft.value?.items ?? []).filter(widgetOf));
const shown = computed(() =>
  inHtml.value
    ? { layout: HTML_LAYOUT, html: draft.value?.html ?? '' }
    : { layout: draft.value?.layout ?? '', items: items.value }
);

// The page as HTML
const GUIDE =
  'https://github.com/aitjcize/esp32-photoframe-server/blob/main/skills/photoframe-pages/PAGE_HTML.md';
const inHtml = computed(() => draft.value?.layout === HTML_LAYOUT);
const code = ref<HTMLTextAreaElement>();
// The page before it was made HTML, until that is saved
const asLayout = ref<Draft>();
const pagesStore = usePagesStore();
const connectHome = ref<InstanceType<typeof HomeAssistantDialog>>();
const offered = (widget: Widget) =>
  pagesStore.homeAssistant || !needsHome(widget);

const turning = ref(false);
let turnedInto = ''; // Before anything was written in it
const confirmDialog = ref<InstanceType<typeof ConfirmDialog>>();
const toHtml = async () => {
  const page = draft.value!;
  turning.value = true;
  problem.value = '';
  try {
    const sent = items.value.map(({ key: _key, ...item }) => item);
    const html = await pageAsHtml({ layout: page.layout, items: sent });
    if (draft.value !== page) return;
    asLayout.value = page;
    turnedInto = html;
    lost.value = [];
    draft.value = { ...page, layout: HTML_LAYOUT, html };
  } catch (e) {
    problem.value = getApiError(e, 'Could not make HTML of the page');
  } finally {
    turning.value = false;
  }
};
const backToLayout = async () => {
  const page = draft.value!;
  if (
    page.html !== turnedInto &&
    !(await confirmDialog.value!.open(
      'Your changes to the HTML will be lost, because HTML can’t be turned back into widgets. To keep them, save the page as HTML.',
      'Go back to the widgets?'
    ))
  ) {
    return;
  }
  if (draft.value !== page) return;
  const { name } = page;
  draft.value = { ...asLayout.value!, name };
  asLayout.value = undefined;
  unseen.value = [];
  cramped.value = [];
  problem.value = '';
};
// What the preview was last drawn of
const inPage = ref<PageItem[]>([]);
// Those of it that can't be seen, for want of a size
const unseen = ref<PageItem[]>([]);
// And those that have too little of it
const cramped = ref<PageItem[]>([]);
const find = (id?: string) => {
  const html = draft.value?.html ?? '';
  const at = tagAt(
    html,
    inPage.value.findIndex((item) => item.id === id)
  );
  const field = code.value;
  if (!at || !field) return;
  field.focus();
  field.setSelectionRange(...at);
  // Browsers don't scroll to a selection
  const line = html.slice(0, at[0]).split('\n').length - 1;
  const lines = html.split('\n').length;
  field.scrollTop =
    (field.scrollHeight * line) / lines - field.clientHeight / 2;
};
const insert = async (tag: string) => {
  const field = code.value!;
  const html = draft.value!.html ?? '';
  const at = field.selectionStart;
  draft.value!.html = html.slice(0, at) + tag + html.slice(field.selectionEnd);
  await nextTick();
  field.focus();
  field.setSelectionRange(at + tag.length, at + tag.length);
};

const setItems = (next: Item[]) => {
  draft.value!.items = next;
  edited.value = { layout: draft.value!.layout, items: next };
  lost.value = [];
  problem.value = '';
};
const change = (to: Partial<Item>) =>
  setItems(
    draft.value!.items.map((one) =>
      one.key === pickedKey.value ? { ...one, ...to } : one
    )
  );
const place = (zone: string) =>
  change(zone === 'cards' ? { zone } : { zone, size: '', color: '' });
const choices = computed(() =>
  draft.value ? addable(props.widgets, layout.value, draft.value.items) : []
);
const add = (widget: Widget, zone: string) => {
  const item = keyed({
    zone,
    widget: widget.id,
    settings: defaultSettings(widget),
  });
  setItems([...draft.value!.items, item]);
  pick(item.key);
};
const remove = () => {
  setItems(draft.value!.items.filter((one) => one.key !== pickedKey.value));
  pickedKey.value = 0;
};
const move = (by: -1 | 1) =>
  setItems(
    moveItem(
      draft.value!.items,
      draft.value!.items.findIndex((one) => one.key === pickedKey.value),
      by
    )
  );
// Dragged to where another one is, on the preview or in the list. The arrows do
// the same without a mouse.
const dragged = ref(0);
const over = ref(0);
const canArrange = computed(() =>
  layout.value.zones.some((zone) => inZone(zone).length > 1)
);
// The preview can still be of what was there before
const placed = (key: number) =>
  draft.value?.items.find((one) => one.key === key);
const canDrop = (item: Item) => {
  const from = placed(dragged.value);
  const to = placed(item.key);
  return !!from && !!to && from !== to && from.zone === to.zone;
};
const dragging = (item: Item) => ({
  draggable: inZone(item.zone).length > 1,
  onDragstart: (e: DragEvent) => {
    dragged.value = item.key;
    e.dataTransfer?.setData('text/plain', nameOf(item)); // Firefox needs some
    if (e.dataTransfer) e.dataTransfer.effectAllowed = 'move';
  },
  onDragover: (e: DragEvent) => {
    if (!canDrop(item)) return;
    e.preventDefault();
    over.value = item.key;
  },
  onDragleave: () => {
    if (over.value === item.key) over.value = 0;
  },
  onDrop: (e: DragEvent) => {
    if (!canDrop(item)) return;
    e.preventDefault();
    const at = (key: number) =>
      draft.value!.items.findIndex((one) => one.key === key);
    setItems(moveTo(draft.value!.items, at(dragged.value), at(item.key)));
    // The browser doesn't tell of the end where its element is gone
    dragged.value = over.value = 0;
  },
  onDragend: () => {
    dragged.value = over.value = 0;
  },
});
const layoutSketch = (id: string) => {
  if (PAGE_LAYOUTS[id] !== PAGE_LAYOUTS.side_panel) {
    return getLayoutPreviewSvg(id, 'landscape');
  }
  const { width, height, orientation } = panel.value.settings;
  const upright = orientation ? orientation === 'portrait' : height > width;
  return upright
    ? getLayoutPreviewSvg('photo_info', 'portrait')
    : getLayoutPreviewSvg('side_panel', 'landscape');
};
const setLayout = (id: string) => {
  const fitted =
    id === edited.value.layout
      ? { items: edited.value.items, lost: [] }
      : fitToLayout(edited.value.items, layoutCalled(id), props.widgets);
  draft.value!.layout = id;
  draft.value!.items = fitted.items.map((item) => keyed(item));
  lost.value = fitted.lost;
};

const save = async () => {
  const page = draft.value!;
  tried.value = true;
  const unfinished = inHtml.value
    ? []
    : page.items.filter((item) => missingIn(item).length);
  if (unfinished.length) {
    pick(unfinished[0]!.key);
    problem.value = `Not finished: ${unfinished.map(nameOf).join(', ')}`;
    return;
  }
  if (!page.name.trim()) {
    pickedKey.value = 0;
    return;
  }
  saving.value = true;
  problem.value = '';
  try {
    const saved = await savePage({
      id: page.id,
      name: page.name.trim(),
      ...(inHtml.value
        ? { layout: page.layout, html: page.html }
        : {
            layout: page.layout,
            items: items.value.map(({ key: _key, ...item }) => item),
          }),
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
.columns {
  display: flex;
  flex-direction: column;
}
.stage {
  position: sticky;
  top: 0;
  z-index: 2;
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 12px 16px;
  background: #e6e9e6;
}
.center {
  flex: 1;
  display: flex;
  align-items: center;
  min-height: 0;
}
.seen-on {
  flex: none;
  width: 240px;
  max-width: 100%;
}
.options {
  padding: 16px;
}
@media (min-width: 960px) {
  .columns {
    display: grid;
    grid-template-columns: 380px minmax(0, 1fr);
    height: 100%;
  }
  .code {
    grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
  }
  .code > .options {
    display: flex;
    flex-direction: column;
  }
  .code > .options > * {
    flex: none;
  }
  .code > .options > .html {
    flex: 1;
  }
  /* On the right, as where a frame is set up */
  .stage {
    grid-area: 1 / 2;
    --tall: min(720px, 94vh - 220px);
    position: static;
    padding: 16px 32px;
  }
  .options {
    overflow-y: auto;
    padding: 20px 24px;
  }
}
.html {
  width: 100%;
  min-height: 280px;
  padding: 12px;
  border: 1px solid rgba(var(--v-border-color), 0.4);
  border-radius: 4px;
  font:
    13px / 1.5 ui-monospace,
    Menlo,
    Consolas,
    monospace;
  resize: none;
  tab-size: 2;
}
.html:focus-visible {
  outline: 2px solid rgb(var(--v-theme-primary));
  outline-offset: -1px;
}
/* A widget on the preview */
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
.spot[draggable='true'] {
  cursor: grab;
}
.spot.target {
  background: rgba(var(--v-theme-primary), 0.3);
}
.item.target {
  box-shadow: inset 0 0 0 2px rgb(var(--v-theme-primary));
}
.spot:focus-visible,
.spot.picked {
  outline: none;
  box-shadow: inset 0 0 0 3px rgb(var(--v-theme-primary));
}
.sizes {
  width: 100%;
}
.sizes > .v-btn {
  flex: 1;
}
.swatch {
  width: 32px;
  height: 32px;
  border: 1px solid rgba(0, 0, 0, 0.35);
  border-radius: 50%;
  cursor: pointer;
}
.other {
  display: grid;
  place-items: center;
}
.swatch[aria-pressed='true'],
.swatch:focus-visible {
  outline: 3px solid rgb(var(--v-theme-primary));
  outline-offset: 2px;
}
.layouts {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 8px;
}
.layout {
  padding: 8px 4px;
  border: 1px solid rgba(var(--v-border-color), var(--v-border-opacity));
  border-radius: 6px;
  line-height: 1.2;
  cursor: pointer;
}
.layout :deep(svg) {
  max-width: 100%;
  height: auto;
}
.layout[aria-pressed='true'],
.layout:focus-visible {
  outline: 2px solid rgb(var(--v-theme-primary));
  border-color: transparent;
}
</style>
