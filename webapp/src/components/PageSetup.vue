<template>
  <div class="page-setup">
    <div
      v-if="chips && store.pages.length"
      class="d-flex flex-wrap ga-2"
      role="group"
      aria-label="Page"
    >
      <v-chip
        v-for="one in store.pages"
        :key="one.id"
        :color="one.id === page?.id ? 'primary' : undefined"
        :variant="one.id === page?.id ? 'flat' : 'outlined'"
        role="button"
        :aria-pressed="one.id === page?.id"
        @click="one.id !== page?.id && choose(one.id)"
      >
        {{ one.name }}
      </v-chip>
    </div>
    <v-select
      v-else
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
                :aria-label="`Set up ${titleOf(item)}`"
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
        <WidgetForm
          v-if="form.length"
          :model-value="pageSettings(page, spots, store.layouts)"
          :settings="form"
          class="mb-4"
          @update:model-value="
            (settings) =>
              change(
                page!.id,
                withPageSettings(page!, spots, store.layouts, settings)
              )
          "
        />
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
          v-for="{ item, now, as, about, todo, opens } in list"
          :key="item.id"
          :ref="(row) => (rows[item.id ?? ''] = row as HTMLElement | null)"
          class="widget"
          :class="{ off: !now && !item.open }"
        >
          <div class="row">
            <button
              type="button"
              class="name"
              :disabled="!opens && !!now"
              :aria-expanded="opens ? item.id === pickedId : undefined"
              :aria-label="opens ? undefined : `Show ${nameOf(as.widget)}`"
              @click="press(item, !!now || !!item.open)"
            >
              <v-icon
                :icon="
                  now?.widget || !item.open
                    ? widgetIcon(widgetOf(as.widget))
                    : 'mdi-plus-box-outline'
                "
                size="20"
              />
              <span class="texts">
                <span class="text-body-1">{{ titleOf(as) }}</span>
                <span
                  v-if="todo || about"
                  class="about text-body-2"
                  :class="todo ? 'text-error' : 'text-medium-emphasis'"
                  >{{ todo || about }}</span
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
              v-if="item.zone !== 'photo' && !item.open"
              :model-value="!!now"
              :aria-label="`${nameOf(as.widget)} on this frame`"
              color="primary"
              density="compact"
              hide-details
              class="flex-grow-0"
              @update:model-value="(on) => turn(item, !!on)"
            />
          </div>
          <v-select
            v-if="item.open && item.id === pickedId"
            :model-value="now?.widget || NO_WIDGET"
            :items="[
              { id: NO_WIDGET, name: 'Nothing' },
              ...choicesAt(item).filter(
                (w) => offered(w) || w.id === now?.widget
              ),
              ...(choicesAt(item).every(offered)
                ? []
                : [{ id: CONNECT, name: CONNECT_HOME.title }]),
            ]"
            item-title="name"
            item-value="id"
            :item-props="rowOf"
            label="Show"
            variant="outlined"
            density="compact"
            hide-details
            class="settings"
            @update:model-value="(widget) => fill(item, widget)"
          />
          <WidgetForm
            v-if="item.id === pickedId && settingsOf(now).length"
            :key="now!.widget"
            :model-value="now!.settings"
            :settings="settingsOf(now)"
            :missing="missingIn(now!)"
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
    <HomeAssistantDialog ref="connectHome" />
  </div>
</template>

<script setup lang="ts">
// The page a frame or a schedule shows, and what it has on it.
import { computed, inject, nextTick, ref, watch } from 'vue';
import type { LayoutSettings, PageItem, Spots, Widget } from '../api';
import { useSnackbar } from '../composables/useSnackbar';
import { usePagesStore } from '../stores/pages';
import {
  NO_WIDGET,
  choicesFor,
  dataOn,
  firstSpots,
  onPage,
  onSpot,
  pageSettings,
  settingsFor,
  spotWith,
  stillThere,
  unfinishedOn,
  withPageSettings,
  type FrameData,
} from '../utils/pageSetup';
import {
  CONNECT_HOME,
  formOf,
  itemAbout,
  missingSettings,
  needsHome,
  sized,
  widgetIcon,
} from '../utils/pages';
import { PREVIEW_SIDE } from '../utils/previewSide';
import HomeAssistantDialog from './HomeAssistantDialog.vue';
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
  // The pages in a row rather than in a menu
  chips?: boolean;
}>();
const emit = defineEmits<{
  'update:pageId': [number];
  'update:setups': [Record<number, Spots>];
}>();
const store = usePagesStore();
const { showMessage } = useSnackbar();
const side = inject(PREVIEW_SIDE, ref(null));
const editor = ref<InstanceType<typeof PageEditor>>();

// Among the widgets, for the keyboard to get there
const CONNECT = '+home';
const rowOf = (one: { id: string; name: string }) => ({
  title: one.name,
  ...(one.id === CONNECT && {
    subtitle: CONNECT_HOME.about,
    prependIcon: 'mdi-home-assistant',
  }),
});
const connectHome = ref<InstanceType<typeof HomeAssistantDialog>>();
const offered = (widget: Widget) => store.homeAssistant || !needsHome(widget);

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
// Of the pages looked at before this one
const had = ref<FrameData>({});
// What a widget that is new to the frame starts with: what it shows already
const known = computed<FrameData>(() => ({
  ...props.data,
  ...had.value,
  ...dataOn(shown.value.items, store.widgets),
}));
const choose = (id: number) => {
  pickedId.value = '';
  problem.value = '';
  // What the schedule showed without a page goes first
  const { photos } = props.data;
  had.value = { ...known.value, ...(photos && { photos }) };
  const chosen = store.byId(id);
  if (chosen && !props.setups[id]) {
    change(
      id,
      firstSpots(chosen, store.widgets, had.value, store.homeAssistant)
    );
  }
  emit('update:pageId', id);
};

const form = computed(() =>
  page.value ? formOf(page.value, store.layouts) : []
);
const choicesAt = (item: PageItem) =>
  choicesFor(
    page.value!,
    item,
    shown.value.items,
    store.widgets,
    store.layouts
  );
const widgetOf = (id: string) => store.widgets.find((w) => w.id === id);
const sizeOf = (item: PageItem) =>
  store.layouts.find((l) => l.id === page.value?.layout)?.sizes[item.zone] ??
  '';
const settingsOf = (item?: PageItem) => {
  const widget = item && widgetOf(item.widget);
  return widget ? sized(widget, sizeOf(item)).settings : [];
};
const nameOf = (id: string) => widgetOf(id)?.name ?? id;
// A placeholder is called what the page calls it, whatever is there
const titleOf = (item: PageItem) =>
  item.open ? item.label || 'Any widget' : nameOf(item.widget);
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
  html: page.value?.html,
  settings: page.value && pageSettings(page.value, spots.value, store.layouts),
  items: page.value
    ? onPage(page.value, spots.value, store.widgets, store.layouts).filter(
        (item) => widgetOf(item.widget) || (item.open && !item.widget)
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
  (page.value?.items ?? []).flatMap((item) => {
    const now = asSetUp(item);
    const own = widgetOf(item.widget);
    // Off, and of a Home Assistant there isn't
    if (!now && !item.open && own && !offered(own)) return [];
    const missing = now ? missingIn(now) : [];
    const first = widgetOf(now?.widget ?? '')?.settings.find((s) =>
      missing.includes(s.key)
    );
    const about = now && aboutOf(now);
    const there = now?.widget ? nameOf(now.widget) : 'Nothing yet';
    return {
      item,
      now,
      as: now ?? item,
      about: !item.open
        ? about
        : !now
          ? 'Nothing'
          : [there, about].filter(Boolean).join(': '),
      opens: !!item.open || (!!now && !!settingsOf(now).length),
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
  const start = widget ? settingsFor(widget, known.value) : {};
  const spot =
    wasOn.value[id] ??
    spotWith(item, item.widget, { ...start, ...item.settings });
  put(item, spot);
  const now = { ...item, settings: { ...item.settings, ...spot.settings } };
  // It can't be shown before that is chosen
  if (missingIn(now).length) pickedId.value = id;
};
// Puts a widget in a placeholder, as the page has it if that is its own
const fill = (item: PageItem, id: string) => {
  if (id === CONNECT) return connectHome.value!.open();
  const widget = widgetOf(id);
  if (!widget) return put(item, item.widget ? { widget: NO_WIDGET } : {});
  const own = id === item.widget ? item.settings : {};
  put(
    item,
    spotWith(item, id, { ...settingsFor(widget, known.value), ...own })
  );
};
// A row opens its settings, after turning on what is off
const press = (item: PageItem, on: boolean) => {
  if (!on) turn(item, true);
  if (on && pickedId.value === item.id) pickedId.value = '';
  else void nextTick(() => pick(item.id));
};
const reload = async () => {
  const was = page.value;
  await store.fetch();
  if (store.failed) showMessage('Could not load the page again', true);
  if (!was || page.value?.id !== was.id) return;
  const items = page.value.items;
  const kept = stillThere(spots.value, was.items, items);
  if (Object.keys(kept).length < Object.keys(spots.value).length) {
    change(was.id, kept);
  }
  wasOn.value = stillThere(wasOn.value, was.items, items);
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
