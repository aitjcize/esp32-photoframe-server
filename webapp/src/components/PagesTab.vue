<template>
  <div>
    <p class="text-body-2 text-medium-emphasis mt-2 mb-4">
      A page is what the frame shows: a photo with widgets on it, or only
      widgets. Each schedule can have a page of its own.
    </p>
    <v-progress-linear v-if="loading" indeterminate color="primary" />
    <v-alert
      v-else-if="failed"
      type="error"
      variant="tonal"
      density="compact"
      class="mb-3"
    >
      <div class="d-flex flex-wrap align-center ga-2">
        <span>Couldn't load the pages of this frame.</span>
        <v-btn size="small" variant="tonal" @click="load">Try again</v-btn>
      </div>
    </v-alert>
    <template v-else>
      <v-select
        :model-value="modelValue ?? 0"
        :items="choices"
        label="Page of this frame"
        :hint="
          unsaved
            ? 'Press Save below to have the frame show it'
            : 'For all schedules without a page of their own'
        "
        persistent-hint
        variant="outlined"
        density="compact"
        class="mb-4"
        @update:model-value="
          (id: number) => emit('update:modelValue', id || null)
        "
      />
      <v-card variant="outlined" class="mb-4">
        <v-list class="py-0">
          <v-list-item
            class="py-3"
            :title="STANDARD_PAGE"
            subtitle="Its overlay and layout are set in Picture style under Auto rotate"
          >
            <template #append>
              <v-btn
                size="small"
                variant="text"
                color="primary"
                title="Start a page of your own from it"
                @click="customize"
                >Customize</v-btn
              >
            </template>
          </v-list-item>
          <template v-for="page in pages" :key="page.id">
            <v-divider />
            <v-list-item
              class="page-row py-3"
              :title="page.name"
              :subtitle="summary(page)"
            >
              <template #append>
                <v-btn
                  v-if="!pageHasPhoto(page)"
                  size="small"
                  variant="text"
                  color="primary"
                  :icon="xs ? 'mdi-cast' : undefined"
                  :text="xs ? undefined : 'Show on frame'"
                  :title="`Show ${page.name} on the frame`"
                  :loading="showing === page.id"
                  :disabled="!!showing"
                  @click="show(page)"
                />
                <v-btn
                  icon="mdi-pencil"
                  size="small"
                  variant="text"
                  :title="`Edit ${page.name}`"
                  @click="edit(page)"
                />
                <v-menu v-if="others.length">
                  <template #activator="{ props: menu }">
                    <v-btn
                      v-bind="menu"
                      icon="mdi-content-copy"
                      size="small"
                      variant="text"
                      :title="`Copy ${page.name} to another frame`"
                    />
                  </template>
                  <v-list>
                    <v-list-subheader>Copy to</v-list-subheader>
                    <v-list-item
                      v-for="frame in others"
                      :key="frame.id"
                      :title="frame.name"
                      @click="copy(page, frame)"
                    />
                  </v-list>
                </v-menu>
                <v-btn
                  icon="mdi-delete"
                  size="small"
                  variant="text"
                  :title="`Delete ${page.name}`"
                  @click="remove(page)"
                />
              </template>
            </v-list-item>
          </template>
        </v-list>
      </v-card>
      <v-btn
        variant="outlined"
        size="small"
        prepend-icon="mdi-plus"
        @click="edit(newPage())"
        >Add page</v-btn
      >
    </template>
    <PageEditor
      ref="editor"
      :device="device"
      :settings="settings"
      :widgets="widgets"
      :layouts="layouts"
      @saved="saved"
    />
  </div>
</template>

<script setup lang="ts">
// The pages of a frame. They are saved as they are edited; which one the
// frame shows is saved with its other settings.
import { computed, ref, watch } from 'vue';
import { useDisplay } from 'vuetify';
import {
  deletePage,
  getWidgets,
  savePage,
  showPage,
  type Device,
  type FramePage,
  type LayoutSettings,
  type PageItem,
  type PageLayout,
  type Widget,
} from '../api';
import { useSnackbar } from '../composables/useSnackbar';
import { getApiError } from '../utils/errors';
import { isFrameAuthRefusal } from '../utils/frameAuth';
import {
  STANDARD_PAGE,
  pageHasPhoto,
  pageLayoutsFor,
  standardAsPage,
} from '../utils/pages';
import PageEditor from './PageEditor.vue';

const props = defineProps<{
  // The page of the frame, null for the standard one
  modelValue?: number | null;
  // null when they could not be loaded
  pages: FramePage[] | null;
  device: Partial<Device>;
  settings: LayoutSettings;
  frames: Device[];
  confirm: (question: string) => Promise<boolean>;
  // Asks for the password the frame wants; false when it wasn't entered
  askPassword: () => Promise<boolean>;
}>();
const emit = defineEmits<{
  'update:modelValue': [number | null];
  'update:pages': [FramePage[]];
  deleted: [number];
  reload: [];
}>();
const { showMessage } = useSnackbar();
const { xs } = useDisplay();

const editor = ref<InstanceType<typeof PageEditor>>();
const widgets = ref<Widget[]>([]);
const layouts = ref<PageLayout[]>([]);
const loading = ref(true);
const noWidgets = ref(false);
const failed = computed(() => noWidgets.value || !props.pages);

const loadWidgets = async () => {
  loading.value = true;
  try {
    ({ widgets: widgets.value, layouts: layouts.value } = await getWidgets());
    noWidgets.value = false;
  } catch {
    noWidgets.value = true;
  } finally {
    loading.value = false;
  }
};
const load = () => {
  emit('reload');
  return loadWidgets();
};
watch(() => props.device.id, loadWidgets, { immediate: true });

const choices = computed(() => [
  { title: STANDARD_PAGE, value: 0 },
  ...(props.pages ?? []).map((p) => ({ title: p.name, value: p.id })),
]);
const others = computed(() =>
  props.frames.filter((f) => f.id !== props.device.id)
);
const summary = (page: FramePage) => {
  const names = page.items.map(
    (item) => widgets.value.find((w) => w.id === item.widget)?.name
  );
  const layout = pageLayoutsFor('', page.layout).find(
    (l) => l.value === page.layout
  );
  return `${layout?.title}: ${[...new Set(names)].filter(Boolean).join(', ') || 'no widgets yet'}`;
};

const newPage = () => {
  const items: PageItem[] = [
    { zone: 'start', widget: 'core/date', settings: {} },
  ];
  const { weather_lat: lat, weather_lon: lon } = props.device;
  if (lat && lon) {
    const settings = { place: { lat, lon } };
    items.push({ zone: 'end', widget: 'core/weather', settings });
  }
  return { name: '', layout: 'dashboard', items };
};

// The page that comes of it takes the place of the standard one
let customizing = false;
const unsaved = ref(false);
const customize = () => {
  editor.value!.edit(standardAsPage(props.device));
  customizing = !props.modelValue;
};
const edit = (page: Parameters<InstanceType<typeof PageEditor>['edit']>[0]) => {
  customizing = false;
  editor.value!.edit(page);
};

const saved = (page: FramePage) => {
  const pages = [...(props.pages ?? [])];
  const at = pages.findIndex((p) => p.id === page.id);
  if (at < 0) pages.push(page);
  else pages[at] = page;
  emit('update:pages', pages);
  if (!customizing) return;
  emit('update:modelValue', page.id);
  unsaved.value = true;
};

const remove = async (page: FramePage) => {
  const what = `Delete the page “${page.name}”? Schedules with it show the frame's page instead.`;
  if (!(await props.confirm(what))) return;
  const { id } = props.device;
  try {
    await deletePage(id!, page.id);
    if (id !== props.device.id) return;
    emit(
      'update:pages',
      (props.pages ?? []).filter((p) => p.id !== page.id)
    );
    emit('deleted', page.id);
  } catch (e) {
    showMessage(getApiError(e, 'Could not delete the page'), true);
  }
};

const copy = async ({ name, layout, items }: FramePage, frame: Device) => {
  try {
    await savePage(frame.id, { name, layout, items });
    showMessage(`Copied to ${frame.name}.`);
  } catch (e) {
    showMessage(getApiError(e, 'Could not copy the page'), true);
  }
};

const showing = ref(0);
const show = async (page: FramePage) => {
  showing.value = page.id;
  try {
    await showPage(props.device.id!, page.id);
    showMessage('The frame shows the page.');
  } catch (e) {
    if (isFrameAuthRefusal(e) && (await props.askPassword())) {
      return await show(page);
    }
    showMessage(getApiError(e, 'Could not show the page'), true);
  } finally {
    showing.value = 0;
  }
};
</script>

<style scoped>
/* What is on a page can take two lines on a phone */
:deep(.v-list-item-subtitle) {
  -webkit-line-clamp: 2;
}
</style>
