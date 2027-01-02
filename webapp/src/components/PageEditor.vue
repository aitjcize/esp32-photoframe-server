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
        <div class="columns" :class="{ code: inCode }">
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
                :typing="inCode"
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
                    :key="keyOf(item)"
                    role="button"
                    tabindex="0"
                    class="spot"
                    :class="{
                      picked: picked && picked.key === keyOf(item),
                      target: over && over === keyOf(item),
                    }"
                    :style="style"
                    :aria-label="`Edit ${titleOf(item)}`"
                    v-bind="inHtml ? {} : dragging(item as Item)"
                    @click="press(item)"
                    @keydown.enter.space.prevent="press(item)"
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
                inCode
                  ? 'Click a widget to find it in the HTML'
                  : canArrange
                    ? 'Click a widget to change it, or drag it to another place'
                    : 'Click a widget to change it'
              }}</template>
            </div>
          </div>

          <div class="options">
            <!-- One widget -->
            <template v-if="picked && !inCode">
              <v-btn
                variant="text"
                size="small"
                class="px-1 mb-3"
                prepend-icon="mdi-arrow-left"
                @click="pickedKey = 0"
                >All widgets</v-btn
              >
              <div class="d-flex align-center ga-3 mb-1">
                <v-icon :icon="iconOf(picked)" />
                <div class="text-h6">{{ titleOf(picked) }}</div>
              </div>
              <p class="text-body-2 text-medium-emphasis mb-4">
                {{
                  picked.open
                    ? 'A place that each frame with the page fills, with any widget or none'
                    : (pickedWidget?.description ??
                      'This server no longer has this widget.')
                }}
              </p>
              <template v-if="picked.open">
                <v-text-field
                  :model-value="picked.label"
                  label="Name"
                  variant="outlined"
                  density="compact"
                  maxlength="60"
                  hide-details
                  class="mb-4"
                  @update:model-value="(label: string) => change({ label })"
                />
                <v-select
                  :model-value="picked.widget"
                  :items="starts"
                  label="Starts with"
                  variant="outlined"
                  density="compact"
                  hide-details
                  class="mb-4"
                  @update:model-value="
                    (widget: string) =>
                      change({ widget, settings: {}, accent_color: '' })
                  "
                />
              </template>
              <template v-if="pickedWidget">
                <v-select
                  v-if="places.length > 1 && !inHtml"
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
                  <div v-if="!inHtml" id="card-size" class="text-body-2 mb-1">
                    Card size
                  </div>
                  <v-btn-toggle
                    v-if="!inHtml"
                    :model-value="picked.size || ''"
                    mandatory
                    divided
                    variant="outlined"
                    density="compact"
                    color="primary"
                    class="sizes"
                    :class="picked.size === 'short' ? 'mb-1' : 'mb-4'"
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
                  <div
                    v-if="picked.size === 'short'"
                    class="text-caption text-medium-emphasis mb-4"
                  >
                    Two short cards have the space of a small one. One alone
                    fills it.
                  </div>
                  <template v-if="!pickedWidget.edge">
                    <ColorPick
                      label="Card color"
                      :none="inHtml"
                      :model-value="colorOf(picked)"
                      :display-type="seenType"
                      :note="cardNote(colorOf(picked))"
                      @update:model-value="(color) => change({ color })"
                    />
                    <ColorPick
                      label="Text color"
                      automatic
                      :model-value="picked.text_color ?? ''"
                      :display-type="seenType"
                      :note="textNote(picked)"
                      @update:model-value="
                        (text_color) => change({ text_color })
                      "
                    />
                    <ColorPick
                      v-if="pickedWidget.accent"
                      :label="`${pickedWidget.accent} color`"
                      automatic
                      :model-value="picked.accent_color ?? ''"
                      :display-type="seenType"
                      @update:model-value="
                        (accent_color) => change({ accent_color })
                      "
                    />
                  </template>
                </template>
                <v-select
                  v-if="inHtml && !pickedWidget.edge"
                  :model-value="picked.scale"
                  :items="textSizes"
                  label="Text size"
                  variant="outlined"
                  density="compact"
                  hide-details
                  class="mb-4"
                  @update:model-value="(scale: number) => change({ scale })"
                />
                <WidgetForm
                  :key="`${picked.key} ${picked.widget}`"
                  :model-value="picked.settings"
                  :settings="lookIn(pickedWidget, picked).settings"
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
              <div v-if="inHtml" class="mt-4">
                <p class="text-body-2 text-medium-emphasis mb-1">
                  Where it is, and how large, is up to the HTML.
                </p>
                <v-btn
                  variant="text"
                  size="small"
                  class="px-1"
                  prepend-icon="mdi-code-tags"
                  @click="write(picked.key - 1)"
                  >Show in the HTML</v-btn
                >
              </div>
              <div v-else class="d-flex align-center mt-4">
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
              <template v-if="inCode">
                <div class="d-flex align-center ga-2 mb-2">
                  <v-btn
                    variant="text"
                    size="small"
                    class="px-1"
                    prepend-icon="mdi-arrow-left"
                    @click="toWidgets"
                    >Widgets</v-btn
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
                      <v-list-item
                        prepend-icon="mdi-tune"
                        title="Setting"
                        subtitle="Each frame with the page chooses it, and your CSS goes by it"
                        @click="insert(SETTING_TAG)"
                      />
                      <v-divider class="my-1" />
                      <v-list-item
                        v-for="widget in widgets.filter(offered)"
                        :key="widget.id"
                        :prepend-icon="widgetIcon(widget)"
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
                <WidgetForm
                  v-if="form.length"
                  :model-value="chosenOf(form, inHtml ? {} : draft.settings)"
                  :settings="form"
                  :class="inHtml ? 'mb-1' : 'mb-5'"
                  @update:model-value="setForm"
                />
                <template v-if="inHtml">
                  <p
                    v-if="form.length"
                    class="text-body-2 text-medium-emphasis mb-5"
                  >
                    What frames start with. Each can choose its own.
                  </p>
                  <div class="text-body-2 text-medium-emphasis">
                    {{
                      placed.length
                        ? 'Widgets'
                        : 'No widgets yet. They go in the HTML.'
                    }}
                  </div>
                  <v-list density="compact" class="mb-2 py-0 bg-transparent">
                    <v-list-item
                      v-for="item in placed"
                      :key="item.key"
                      class="item px-2"
                      rounded
                      :prepend-icon="iconOf(item)"
                      append-icon="mdi-chevron-right"
                      :title="titleOf(item)"
                      :subtitle="aboutOf(item)"
                      @click="pick(item.key)"
                    />
                  </v-list>
                </template>

                <template
                  v-for="zone in inHtml ? [] : layout.zones"
                  :key="zone"
                >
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
                        :prepend-icon="widgetIcon(widgetOf(item))"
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
                <v-menu v-if="!inHtml" :max-height="460" location="top">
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
                      :prepend-icon="widgetIcon(widget)"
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
                  :title="
                    inHtml
                      ? 'To add and move widgets, and change all else'
                      : 'For a page that looks any way you like'
                  "
                  @click="inHtml ? write() : toHtml()"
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
  <HomeAssistantDialog ref="connectHome" />
</template>

<script setup lang="ts">
// A page, edited on a preview of it: a click on a widget opens its settings. One
// of HTML has the same, which changes only the tags in it, and its text.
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
import { getApiError } from '../utils/errors';
import {
  placesIn,
  settingsIn,
  tagAt,
  withDefaults,
  withPlace,
} from '../utils/markup';
import {
  CARD_SIZES,
  CONNECT_HOME,
  HTML_LAYOUT,
  SETTING_TAG,
  TEXT_SIZES,
  addable,
  cardPaint,
  chosenOf,
  defaultSettings,
  formOf,
  isFaint,
  CARD_COLORS,
  colorsFor,
  isMixed,
  isOfFrame,
  itemAbout,
  lookOf,
  missingSettings,
  moveItem,
  moveTo,
  needsHome,
  NO_CARD,
  panelFor,
  tagFor,
  widgetIcon,
  widgetsFor,
  zoneTitle,
  type Panel,
} from '../utils/pages';
import ColorPick from './ColorPick.vue';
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
const tried = ref(false);
const saving = ref(false);
const problem = ref('');
const previewProblem = ref('');
let keys = 0;
const keyed = (item: PageItem | Item): Item =>
  'key' in item
    ? item
    : { ...item, settings: item.settings ?? {}, key: ++keys };

// asText: a page of HTML starts as that, not with its widgets
const edit = (page: Edited, asText = false) => {
  writing.value = asText;
  draft.value = { ...page, items: page.items.map((item) => keyed(item)) };
  panelKey.value = panelFor(props.panels, page.devices).key;
  pickedKey.value = 0;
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

const seenType = computed(() => panel.value?.settings.display_type);
const panel = computed(
  () => props.panels.find((p) => p.key === panelKey.value) ?? props.panels[0]
);
const layout = computed(
  () =>
    props.layouts.find((l) => l.id === draft.value?.layout) ?? props.layouts[0]
);
const form = computed(() => {
  if (!draft.value) return [];
  return inHtml.value
    ? settingsIn(draft.value.html ?? '')
    : formOf(draft.value, props.layouts);
});
const setForm = (settings: Record<string, any>) => {
  const page = draft.value!;
  if (!inHtml.value) page.settings = settings;
  else page.html = withDefaults(page.html ?? '', settings);
};

const widgetOf = (item: PageItem) =>
  props.widgets.find((w) => w.id === item.widget);
const nameOf = (item: PageItem) =>
  widgetOf(item)?.name ?? (item.widget || item.label || 'the placeholder');
// A placeholder is called what the page calls it, whatever is there
const titleOf = (item: PageItem) =>
  item.open ? item.label || 'Any widget' : nameOf(item);
const iconOf = (item: PageItem) =>
  item.open ? 'mdi-plus-box-outline' : widgetIcon(widgetOf(item));
const aboutOf = (item: Item) => {
  if (item.open) return item.widget ? `Starts with ${nameOf(item)}` : undefined;
  // Two of the same are told apart by their ids
  const twins = placed.value.filter((one) => one.widget === item.widget);
  return itemAbout(item) || (twins.length > 1 ? item.id : undefined);
};
const lookIn = (widget: Widget, item: PageItem) =>
  lookOf(widget, layout.value.sizes[item.zone]);
const missingIn = (item: PageItem) => {
  const widget = widgetOf(item);
  return widget
    ? missingSettings(lookIn(widget, item), item).map((s) => s.key)
    : [];
};
// A card in HTML has none of its own
const colorOf = (item: PageItem) =>
  item.color || (inHtml.value ? '' : widgetOf(item)?.color || 'white');
const cardNote = (color: string) => {
  if (!color) return 'What is behind it on the page shows through.';
  const mixed = isMixed(color, seenType.value);
  if (colorsFor(seenType.value) !== CARD_COLORS) {
    return mixed
      ? 'This frame mixes it from dots of its own. All frames that show the page get what you choose.'
      : 'One of the clearest on this frame. All frames that show the page get what you choose.';
  }
  return mixed
    ? 'A frame mixes this color from dots of its own.'
    : 'One of the colors of most color frames, which are the clearest.';
};
const textNote = (item: PageItem) => {
  const text = item.text_color;
  if (!text) return undefined;
  const card = colorOf(item);
  if (card && isFaint(cardPaint(text), cardPaint(card))) {
    return 'Hard to read on this card.';
  }
  return isMixed(text, seenType.value)
    ? 'The frame mixes this color from dots of its own, which can make small text hard to read.'
    : undefined;
};
const inZone = (zone: string) =>
  draft.value!.items.filter((item) => item.zone === zone);

// The widgets on the page. Those in HTML are known by where they come in it.
const placed = computed<Item[]>(() =>
  inHtml.value
    ? placesIn(draft.value!.html ?? '', props.widgets).map((item, n) => ({
        ...item,
        key: n + 1,
      }))
    : (draft.value?.items ?? [])
);
// Of one on the preview, which can still be of what was there before, 0 if it is
// gone. In HTML one can be without an ID, and has the one the server gave it.
const keyOf = (item: PageItem) => {
  const { key } = item as Item;
  if (key && !inHtml.value) return key;
  const same = item.id && placed.value.find((one) => one.id === item.id);
  if (same) return same.key;
  const there = placed.value[inPage.value.findIndex((i) => i.id === item.id)];
  return inHtml.value && there && !there.id ? there.key : 0;
};
const press = (item: PageItem) =>
  inCode.value ? find(keyOf(item) - 1) : pick(keyOf(item));

const picked = computed(() =>
  placed.value.find((item) => item.key === pickedKey.value)
);
const pickedWidget = computed(() => picked.value && widgetOf(picked.value));
const ofFrame = computed(
  () => pickedWidget.value?.settings.filter(isOfFrame) ?? []
);
const pick = (key: number) => {
  if (byKey(key)) pickedKey.value = key;
};
// What a placeholder can start with
const starts = computed(() => [
  { title: 'Nothing', value: '' },
  ...widgetsFor(props.widgets, layout.value, picked.value!.zone)
    .filter((w) => offered(w) || w.id === picked.value!.widget)
    .map((w) => ({ title: w.name, value: w.id })),
]);
const textSizes = computed(() =>
  [...new Set([...TEXT_SIZES, picked.value?.scale ?? 1])]
    .sort((a, b) => a - b)
    .map((value) => ({ title: `${Math.round(value * 100)}%`, value }))
);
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
    : {
        layout: draft.value?.layout ?? '',
        items: items.value,
        settings: draft.value?.settings,
      }
);

// The page as HTML
const GUIDE =
  'https://github.com/aitjcize/esp32-photoframe-server/blob/main/skills/photoframe-pages/PAGE_HTML.md';
const inHtml = computed(() => draft.value?.layout === HTML_LAYOUT);
// Whether its text is shown, in place of its widgets
const writing = ref(false);
const inCode = computed(() => inHtml.value && writing.value);
const write = async (at = -1) => {
  pickedKey.value = 0;
  writing.value = true;
  await nextTick();
  find(at);
};
const code = ref<HTMLTextAreaElement>();
// The page before it was made HTML, until that is saved
const asLayout = ref<Draft>();
const pagesStore = usePagesStore();
const connectHome = ref<InstanceType<typeof HomeAssistantDialog>>();
const offered = (widget: Widget) =>
  pagesStore.homeAssistant || !needsHome(widget);

const turning = ref(false);
let turnedInto = ''; // Before anything was written in it
const toHtml = async () => {
  const page = draft.value!;
  turning.value = true;
  problem.value = '';
  try {
    const sent = items.value.map(({ key: _key, ...item }) => item);
    const html = await pageAsHtml({
      layout: page.layout,
      items: sent,
      settings: page.settings,
    });
    if (draft.value !== page) return;
    asLayout.value = page;
    turnedInto = html;
    draft.value = { ...page, layout: HTML_LAYOUT, html };
    writing.value = true;
  } catch (e) {
    problem.value = getApiError(e, 'Could not make HTML of the page');
  } finally {
    turning.value = false;
  }
};
// Back to the widgets: those in the HTML, or as they were if nothing was written
const toWidgets = () => {
  const page = draft.value!;
  writing.value = false;
  problem.value = '';
  if (!asLayout.value || page.html !== turnedInto) return;
  draft.value = { ...asLayout.value, name: page.name };
  asLayout.value = undefined;
  unseen.value = [];
  cramped.value = [];
};
// What the preview was last drawn of
const inPage = ref<PageItem[]>([]);
// Those of it that can't be seen, for want of a size
const unseen = ref<PageItem[]>([]);
// And those that have too little of it
const cramped = ref<PageItem[]>([]);
const find = (n: number) => {
  const html = draft.value?.html ?? '';
  const at = tagAt(html, n);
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
  problem.value = '';
};
const change = (to: Partial<Item>) => {
  const page = draft.value!;
  if (inHtml.value) {
    page.html = withPlace(
      page.html ?? '',
      pickedKey.value - 1,
      { ...picked.value!, ...to },
      props.widgets
    );
    return;
  }
  setItems(
    page.items.map((one) =>
      one.key === pickedKey.value ? { ...one, ...to } : one
    )
  );
};
const place = (zone: string) =>
  change(zone === 'cards' ? { zone } : { zone, ...NO_CARD });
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
const canArrange = computed(
  () =>
    !inHtml.value && layout.value.zones.some((zone) => inZone(zone).length > 1)
);
// The preview can still be of what was there before
const byKey = (key: number) => placed.value.find((one) => one.key === key);
const canDrop = (item: Item) => {
  const from = byKey(dragged.value);
  const to = byKey(item.key);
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
            settings: page.settings,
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
</style>
