<template>
  <div>
    <div class="d-flex align-center justify-space-between ga-2 mb-1">
      <h2 class="text-h6">Pages</h2>
      <div class="d-flex flex-wrap justify-end ga-2">
        <v-btn
          variant="text"
          prepend-icon="mdi-puzzle"
          :disabled="!store.loaded"
          @click="library!.open()"
        >
          Widgets
        </v-btn>
        <v-btn
          color="primary"
          prepend-icon="mdi-plus"
          :disabled="!store.loaded"
          @click="choosing = true"
        >
          Add page
        </v-btn>
      </div>
    </div>
    <p class="text-body-2 text-medium-emphasis mb-4">
      A page is what a frame looks like: photos and widgets, and where they go.
      All frames can use them. What is in the widgets, such as the photos and
      the calendar, is chosen on each frame under <b>Auto rotate</b>.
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
              :page="offeredOn(page)"
            />
          </span>
        </button>
        <div class="d-flex align-start pl-4 pr-2 pb-3">
          <div class="about">
            <div class="text-subtitle-1 font-weight-medium text-truncate">
              {{ page.name }}
            </div>
            <div class="text-body-2 text-medium-emphasis">
              <template v-if="page.devices?.length">
                On
                <template v-for="(d, i) in page.devices" :key="d.id"
                  ><template v-if="i">, </template
                  ><button
                    type="button"
                    class="frame"
                    :title="`What ${d.name} shows, and when`"
                    @click="emit('openFrame', d.id)"
                  >
                    {{ d.name }}
                  </button></template
                >
              </template>
              <template v-else>Not on a frame yet</template>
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
              <template v-if="notOn(page).length">
                <v-divider class="my-1" />
                <v-list-subheader>Set up on</v-list-subheader>
                <v-list-item
                  v-for="device in notOn(page)"
                  :key="device.id"
                  :title="device.name"
                  prepend-icon="mdi-calendar-clock"
                  @click="emit('openFrame', device.id)"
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
              v-for="template in templates"
              :key="template.title"
              type="button"
              class="template"
              @click="start(template)"
            >
              <span class="look small" aria-hidden="true">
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
          <p class="text-body-2 text-medium-emphasis mt-4 mb-0">
            Or tell your AI agent, such as Claude Code or Codex, what you would
            like to see.
            <a
              href="https://github.com/aitjcize/esp32-photoframe-server/blob/main/docs/AI_AGENTS.md"
              target="_blank"
              rel="noopener"
              >How to set it up</a
            >
          </p>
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
    <WidgetLibrary
      ref="library"
      :widgets="store.widgets"
      :confirm="confirm"
      @changed="store.loadWidgets"
    />
  </div>
</template>

<script setup lang="ts">
// The pages, which all frames share. The Frames tab says which shows what.
import { computed, ref, watch } from 'vue';
import { useDisplay } from 'vuetify';
import {
  deletePage,
  savePage,
  showPage,
  type Device,
  type Page,
  type PageContent,
  type PageItem,
} from '../api';
import { useSnackbar } from '../composables/useSnackbar';
import { usePagesStore } from '../stores/pages';
import { getApiError } from '../utils/errors';
import { isFrameAuthRefusal } from '../utils/frameAuth';
import { inUseMessage } from '../utils/inUse';
import {
  needsHome,
  panelFor,
  panelsOf,
  templatesWith,
  type PageTemplate,
} from '../utils/pages';
import LayoutPreview from './LayoutPreview.vue';
import PageEditor from './PageEditor.vue';
import WidgetLibrary from './WidgetLibrary.vue';

const templates = computed(() =>
  templatesWith(
    store.widgets.filter((w) => store.homeAssistant || !needsHome(w))
  )
);

const props = defineProps<{
  // Whether the tab is on screen
  active: boolean;
  devices: Device[];
  confirm: (question: string) => Promise<boolean>;
  inform: (message: string, title?: string) => Promise<void>;
  // Asks for the password a frame wants; false when it wasn't entered
  askPassword: (deviceId: number) => Promise<boolean>;
}>();
// What the frame shows is chosen in its own window
const emit = defineEmits<{ openFrame: [number] }>();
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
const notOn = ({ devices = [] }: Page) =>
  props.devices.filter((d) => !devices.some((on) => on.id === d.id));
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

const library = ref<InstanceType<typeof WidgetLibrary>>();
const choosing = ref(false);
// The page alone: with items, they would be what a frame has on it
const itself = ({ layout, items, html }: PageContent): PageContent =>
  html ? { layout, html } : { layout, items };
// As a frame could have it: without what needs a Home Assistant there isn't
const offeredOn = (page: Page): PageContent => {
  const { items, ...rest } = itself(page);
  const missing = (item: PageItem) =>
    store.widgets.some((w) => w.id === item.widget && needsHome(w));
  return store.homeAssistant || !items
    ? itself(page)
    : { ...rest, items: items.filter((item) => !missing(item)) };
};
const start = ({ layout, items = [], html }: PageTemplate) => {
  choosing.value = false;
  editor.value!.edit({ name: '', layout, items, html });
};

const duplicate = async ({ name, ...page }: Page) => {
  const { layout, items, html } = { items: undefined, ...itself(page) };
  try {
    await savePage({ name: `${name} copy`.slice(0, 60), layout, items, html });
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
  /* A button that is stretched has its content in the middle */
  align-items: start;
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
.frame {
  padding: 0;
  border: 0;
  background: none;
  color: inherit;
  text-decoration: underline;
  text-underline-offset: 3px;
  cursor: pointer;
}
.frame:hover,
.frame:focus-visible {
  color: rgb(var(--v-theme-primary));
}
.about {
  flex: 1;
  min-width: 0;
}
</style>
