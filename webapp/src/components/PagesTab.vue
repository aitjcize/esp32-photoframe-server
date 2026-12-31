<template>
  <div>
    <div class="d-flex align-center justify-space-between ga-2 mb-1">
      <h2 class="text-h6">Pages</h2>
      <v-btn
        color="primary"
        prepend-icon="mdi-plus"
        :disabled="!store.loaded"
        @click="choosing = true"
      >
        Add page
      </v-btn>
    </div>
    <p class="text-body-2 text-medium-emphasis mb-4">
      A page is what a frame looks like: photos and widgets, and where they go.
      Choose one as the source of a frame under <b>Auto rotate</b>. Each frame
      has its own photos, calendar and so on there.
    </p>

    <v-alert v-if="store.failed" type="error" variant="tonal" class="mb-4">
      Couldn't load the pages.
      <template #append>
        <v-btn size="small" variant="text" @click="store.fetch"
          >Try again</v-btn
        >
      </template>
    </v-alert>
    <div
      v-if="!store.loaded && !store.failed"
      class="d-flex justify-center pa-10"
    >
      <v-progress-circular indeterminate color="primary"></v-progress-circular>
    </div>
    <div v-else-if="store.pages.length" class="pages">
      <v-card
        v-for="page in store.pages"
        :key="page.id"
        class="page-tile"
        variant="flat"
        border
      >
        <button
          type="button"
          class="open"
          :aria-label="`Edit ${page.name}`"
          @click="edit(page)"
        >
          <span class="look">
            <LayoutPreview
              :settings="panelFor(panels, page.devices).settings"
              :page="page"
            />
          </span>
        </button>
        <div class="d-flex align-start pl-4 pr-2 pb-3">
          <div class="about">
            <div class="text-subtitle-1 font-weight-medium text-truncate">
              {{ page.name }}
            </div>
            <div class="text-body-2 text-medium-emphasis">
              {{ shownOn(page) }}
            </div>
            <div v-if="unfinishedOn(page)" class="text-body-2 text-error">
              Not all set up on {{ unfinishedOn(page) }}
            </div>
          </div>
          <v-progress-circular
            v-if="showing === page.id"
            indeterminate
            size="20"
            width="2"
            class="ma-2"
          />
          <v-menu v-else>
            <template #activator="{ props: menu }">
              <v-btn
                v-bind="menu"
                icon="mdi-dots-vertical"
                variant="text"
                size="small"
                :aria-label="`More for ${page.name}`"
              />
            </template>
            <v-list density="compact">
              <v-list-item
                title="Edit"
                prepend-icon="mdi-pencil"
                @click="edit(page)"
              />
              <v-list-item
                title="Duplicate"
                prepend-icon="mdi-content-copy"
                @click="duplicate(page)"
              />
              <v-list-item
                title="Delete"
                prepend-icon="mdi-delete"
                base-color="error"
                @click="remove(page)"
              />
              <template v-if="setUpOn(page).length">
                <v-divider class="my-1" />
                <v-list-subheader>Show now on</v-list-subheader>
                <v-list-item
                  v-for="device in setUpOn(page)"
                  :key="device.id"
                  :title="device.name"
                  prepend-icon="mdi-image-frame"
                  :disabled="!!showing"
                  @click="show(page, device)"
                />
              </template>
            </v-list>
          </v-menu>
        </div>
      </v-card>
    </div>
    <div v-else-if="store.loaded" class="text-center py-10">
      <v-icon
        icon="mdi-view-dashboard"
        size="64"
        color="grey-lighten-1"
        class="mb-4"
      ></v-icon>
      <h3 class="text-h6 mb-2">No pages yet</h3>
      <p class="text-body-2 text-medium-emphasis">
        Make one with the date, the weather, your calendar, what Home Assistant
        knows, and photos.
      </p>
    </div>

    <!-- What to start from, as it would look -->
    <v-dialog
      v-model="choosing"
      max-width="860"
      scrollable
      :fullscreen="smAndDown"
    >
      <v-card class="new-page">
        <v-card-title>Start from</v-card-title>
        <v-card-text>
          <div class="templates">
            <button
              v-for="template in PAGE_TEMPLATES"
              :key="template.title"
              type="button"
              class="template"
              @click="start(template)"
            >
              <span class="look small">
                <LayoutPreview
                  :settings="panels[0].settings"
                  :page="template"
                />
              </span>
              <span class="d-block text-body-1 font-weight-medium">{{
                template.title
              }}</span>
              <span class="d-block text-body-2 text-medium-emphasis">{{
                template.about
              }}</span>
            </button>
          </div>
        </v-card-text>
        <v-card-actions>
          <v-spacer />
          <v-btn variant="text" @click="choosing = false">Cancel</v-btn>
        </v-card-actions>
      </v-card>
    </v-dialog>

    <PageEditor
      ref="editor"
      :widgets="store.widgets"
      :layouts="store.layouts"
      :panels="panels"
      @saved="store.fetch"
    />
  </div>
</template>

<script setup lang="ts">
// The pages, which all frames share. The Frames tab says which shows what.
import { computed, ref, watch } from 'vue';
import { useDisplay } from 'vuetify';
import { deletePage, savePage, showPage, type Device, type Page } from '../api';
import { useSnackbar } from '../composables/useSnackbar';
import { usePagesStore } from '../stores/pages';
import { getApiError } from '../utils/errors';
import { isFrameAuthRefusal } from '../utils/frameAuth';
import { inUseMessage } from '../utils/inUse';
import {
  PAGE_TEMPLATES,
  panelFor,
  panelsOf,
  type PageTemplate,
} from '../utils/pages';
import LayoutPreview from './LayoutPreview.vue';
import PageEditor from './PageEditor.vue';

const props = defineProps<{
  // Whether the tab is on screen
  active: boolean;
  devices: Device[];
  confirm: (question: string) => Promise<boolean>;
  inform: (message: string, title?: string) => Promise<void>;
  // Asks for the password a frame wants; false when it wasn't entered
  askPassword: (deviceId: number) => Promise<boolean>;
}>();
const store = usePagesStore();
const { showMessage } = useSnackbar();
const { smAndDown } = useDisplay();

// Again each time: which frames show a page is changed on another tab
watch(
  () => props.active,
  (active) => {
    if (active) void store.fetch();
  },
  { immediate: true }
);

const panels = computed(() => panelsOf(props.devices));
const shownOn = ({ devices = [] }: Page) =>
  devices.length
    ? `On ${devices.map((d) => d.name).join(', ')}`
    : 'Not on a frame yet';

const unfinishedOn = ({ devices = [] }: Page) =>
  devices
    .filter((d) => d.unfinished)
    .map((d) => d.name)
    .join(', ');
// Frames that have something for it, now or from before
const setUpOn = (page: Page) =>
  props.devices.filter((d) =>
    d.page_setups?.some((setup) => setup.page_id === page.id)
  );

const editor = ref<InstanceType<typeof PageEditor>>();
const edit = (page: Page) => editor.value!.edit(page);

const choosing = ref(false);
const start = ({ layout, items }: PageTemplate) => {
  choosing.value = false;
  editor.value!.edit({ name: '', layout, items });
};

const duplicate = async ({ name, layout, items }: Page) => {
  try {
    await savePage({ name: `${name} copy`.slice(0, 60), layout, items });
    await store.fetch();
  } catch (e) {
    showMessage(getApiError(e, 'Could not duplicate the page'), true);
  }
};

const remove = async (page: Page) => {
  if (!(await props.confirm(`Delete the page “${page.name}”?`))) return;
  try {
    await deletePage(page.id);
    await store.fetch();
  } catch (e) {
    const inUse = inUseMessage(e, `The page “${page.name}”`);
    if (inUse) await props.inform(inUse, 'The page is in use');
    else showMessage(getApiError(e, 'Could not delete the page'), true);
  }
};

const showing = ref(0);
const show = async (page: Page, device: Device): Promise<void> => {
  showing.value = page.id;
  try {
    await showPage(device.id, page.id);
    showMessage(`${device.name} shows the page.`);
  } catch (e) {
    if (isFrameAuthRefusal(e) && (await props.askPassword(device.id))) {
      return await show(page, device);
    }
    showMessage(getApiError(e, 'Could not show the page'), true);
  } finally {
    showing.value = 0;
  }
};
</script>

<style scoped>
.pages {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(min(100%, 300px), 1fr));
  gap: 16px;
}
.templates {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(min(100%, 220px), 1fr));
  gap: 24px 16px;
}
.open,
.template {
  display: block;
  width: 100%;
  text-align: start;
  cursor: pointer;
  background: none;
  border: 0;
  color: inherit;
}
.open:focus-visible,
.template:focus-visible {
  outline: 2px solid rgb(var(--v-theme-primary));
  outline-offset: 2px;
}
.look {
  --tall: 188px;
  display: flex;
  align-items: center;
  height: 220px;
  padding: 0 16px;
}
.look.small {
  --tall: 132px;
  height: 160px;
  margin-bottom: 8px;
  border-radius: 8px;
  background: #eceeec;
}
.template:hover .look {
  background: #dfe3df;
}
.about {
  flex: 1;
  min-width: 0;
}
</style>
