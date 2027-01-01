<template>
  <v-dialog
    v-model="shown"
    max-width="760"
    scrollable
    :persistent="busy"
    :fullscreen="smAndDown"
  >
    <v-card class="widget-library">
      <v-card-title>Widgets</v-card-title>
      <v-card-text>
        <p class="text-body-2 text-medium-emphasis mb-4">
          Besides those that come with the server, pages can show widgets other
          people share, and your own. Such a widget gets only what is listed
          with it, and can't reach the internet. Your AI agent can make one for
          you:
          <a
            href="https://github.com/aitjcize/esp32-photoframe-server/blob/main/docs/AI_AGENTS.md"
            target="_blank"
            rel="noopener"
            >how to set it up</a
          >.
        </p>

        <v-form class="d-flex align-start ga-2" @submit.prevent="lookAtAddress">
          <v-text-field
            v-model="address"
            label="Address of a widget on GitHub"
            placeholder="https://github.com/…"
            variant="outlined"
            density="compact"
            hide-details
            :disabled="busy"
          />
          <v-btn
            type="submit"
            color="primary"
            height="40"
            :disabled="!address.trim() || busy"
            >Look</v-btn
          >
        </v-form>
        <div class="d-flex flex-wrap ga-2 mt-2">
          <v-btn
            variant="text"
            prepend-icon="mdi-folder-zip"
            :disabled="busy"
            @click="picker!.click()"
            >Choose a zip</v-btn
          >
          <v-btn
            variant="text"
            prepend-icon="mdi-content-copy"
            :disabled="busy"
            @click="startCopy()"
            >Copy a widget to change it</v-btn
          >
          <input
            ref="picker"
            type="file"
            accept=".zip,application/zip"
            hidden
            aria-label="Zip with a widget"
            @change="lookAtFile"
          />
        </div>
        <v-progress-linear v-if="busy" indeterminate class="mt-2" />
        <v-alert
          v-if="problem"
          type="error"
          variant="tonal"
          density="compact"
          class="problem mt-3"
          >{{ problem }}</v-alert
        >

        <!-- One that isn't installed yet -->
        <v-card v-if="seen" variant="flat" border class="looked mt-4">
          <v-card-text>
            <div class="text-subtitle-1 font-weight-medium">
              {{ seen.widget.name }} {{ seen.widget.version }}
            </div>
            <div class="text-body-2 text-medium-emphasis">
              {{ seen.widget.id }} ({{ originOf(seen.origin) }})
            </div>
            <p v-if="seen.widget.description" class="text-body-2 mt-2 mb-0">
              {{ seen.widget.description }}
            </p>
            <a
              v-if="sourceLink(seen.origin)"
              :href="sourceLink(seen.origin)"
              target="_blank"
              rel="noopener"
              class="text-body-2"
              >See its code</a
            >
            <div class="text-body-2 font-weight-medium mt-3">
              {{
                seen.reads.length
                  ? 'It gets to see'
                  : 'It gets to see nothing of yours'
              }}
            </div>
            <ul class="text-body-2 ml-5">
              <li v-for="what in seen.reads" :key="what">
                {{ what }}
                <b v-if="added.includes(what)">(new in this version)</b>
              </li>
            </ul>
            <WidgetPictures
              v-if="seen.pictures"
              :name="seen.widget.name"
              :pictures="seen.pictures"
              class="mt-3"
            />
          </v-card-text>
          <v-card-actions class="flex-wrap">
            <v-btn
              v-if="!seen.pictures"
              variant="text"
              :disabled="busy"
              @click="drawSeen"
              >Show what it looks like</v-btn
            >
            <v-spacer />
            <v-btn variant="text" :disabled="busy" @click="seen = undefined"
              >Cancel</v-btn
            >
            <v-btn
              color="primary"
              variant="flat"
              :disabled="busy"
              @click="install"
              >{{
                seen.installed
                  ? `Replace version ${seen.installed.version}`
                  : seen.broken
                    ? 'Replace the broken one'
                    : 'Install'
              }}</v-btn
            >
          </v-card-actions>
        </v-card>

        <v-card v-if="copying" variant="flat" border class="copying mt-4">
          <v-card-text>
            <v-select
              v-model="copying.id"
              :items="widgets.filter(canCopy)"
              item-title="name"
              item-value="id"
              label="Widget to copy"
              variant="outlined"
              density="compact"
              class="mb-4"
              hide-details
            />
            <v-text-field
              v-model="copying.name"
              label="Name of the copy"
              variant="outlined"
              density="compact"
              :hint="
                idFrom(copying.name)
                  ? `It will be local/${idFrom(copying.name)}`
                  : 'With letters or digits'
              "
              persistent-hint
            />
            <p class="text-body-2 text-medium-emphasis mt-3 mb-0">
              Download the copy, change its files and choose the zip here again.
            </p>
          </v-card-text>
          <v-card-actions>
            <v-spacer />
            <v-btn variant="text" :disabled="busy" @click="copying = undefined"
              >Cancel</v-btn
            >
            <v-btn
              color="primary"
              variant="flat"
              :disabled="busy || !copying.id || !idFrom(copying.name)"
              @click="copy"
              >Make a copy</v-btn
            >
          </v-card-actions>
        </v-card>

        <v-list v-if="installed.length || broken.length" class="mt-4">
          <v-list-subheader>On this server</v-list-subheader>
          <v-list-item
            v-for="widget in installed"
            :key="widget.id"
            :prepend-icon="widgetIcon(widget)"
            class="added"
          >
            <v-list-item-title>
              {{ widget.name }} {{ widget.version }}
            </v-list-item-title>
            <div class="text-body-2 text-medium-emphasis">
              {{ widget.id }} ({{ originOf(widget.origin) }})
            </div>
            <div class="text-body-2 text-medium-emphasis">
              {{
                widget.pages.length
                  ? `On ${widget.pages.join(', ')}`
                  : 'Not on a page yet'
              }}
            </div>
            <WidgetPictures
              v-if="pictures[widget.id]"
              :name="widget.name"
              :pictures="pictures[widget.id]!"
              class="my-2"
            />
            <template #append>
              <v-menu>
                <template #activator="{ props: menu }">
                  <v-btn
                    v-bind="menu"
                    icon="mdi-dots-vertical"
                    variant="text"
                    size="small"
                    :disabled="busy"
                    :aria-label="`More for ${widget.name}`"
                  />
                </template>
                <v-list density="compact">
                  <v-list-item
                    title="Show what it looks like"
                    prepend-icon="mdi-image"
                    @click="draw(widget)"
                  />
                  <v-list-item
                    v-if="widget.origin.from === 'github'"
                    title="Look for an update"
                    prepend-icon="mdi-update"
                    @click="lookForUpdate(widget)"
                  />
                  <v-list-item
                    title="Copy to change it"
                    prepend-icon="mdi-content-copy"
                    @click="startCopy(widget)"
                  />
                  <v-list-item
                    title="Download as a zip"
                    prepend-icon="mdi-download"
                    @click="download(widget)"
                  />
                  <v-list-item
                    title="Remove"
                    prepend-icon="mdi-delete"
                    base-color="error"
                    @click="remove(widget)"
                  />
                </v-list>
              </v-menu>
            </template>
          </v-list-item>
          <v-list-item
            v-for="one in broken"
            :key="one.id"
            :title="one.id"
            prepend-icon="mdi-alert"
          >
            <div class="text-body-2 text-error problem">{{ one.error }}</div>
            <template #append>
              <v-btn
                icon="mdi-delete"
                variant="text"
                size="small"
                :disabled="busy"
                :aria-label="`Remove ${one.id}`"
                @click="remove({ id: one.id, name: one.id })"
              />
            </template>
          </v-list-item>
        </v-list>
      </v-card-text>
      <v-card-actions>
        <v-spacer />
        <v-btn variant="text" :disabled="busy" @click="shown = false"
          >Close</v-btn
        >
      </v-card-actions>
    </v-card>
  </v-dialog>
</template>

<script setup lang="ts">
// The widgets people add to the server: look at one, install it, keep it up to
// date, copy it, take it away.
import { computed, ref } from 'vue';
import { useDisplay } from 'vuetify';
import {
  copyWidget,
  getAddedWidgets,
  getWidgetPictures,
  getWidgetUpdate,
  getWidgetZip,
  installWidget,
  lookAtWidget,
  removeWidget,
  type AddedWidget,
  type LookedAtWidget,
  type Widget,
  type WidgetFrom,
  type WidgetPicture,
} from '../api';
import { useSnackbar } from '../composables/useSnackbar';
import { getApiError } from '../utils/errors';
import { widgetIcon } from '../utils/pages';
import {
  addressOf,
  canCopy,
  idFrom,
  newlyRead,
  originOf,
  sourceLink,
} from '../utils/widgets';
import WidgetPictures from './WidgetPictures.vue';

const props = defineProps<{
  // All that pages can have
  widgets: Widget[];
  confirm: (question: string) => Promise<boolean>;
}>();
const emit = defineEmits<{ changed: [] }>();
const { showMessage } = useSnackbar();
const { smAndDown } = useDisplay();

const shown = ref(false);
const installed = ref<AddedWidget[]>([]);
const broken = ref<{ id: string; error: string }[]>([]);
const pictures = ref<Record<string, WidgetPicture[]>>({});
const address = ref('');
const picker = ref<HTMLInputElement>();
const busy = ref(false);
const problem = ref('');
// What was looked at, and where it is
const seen = ref<LookedAtWidget>();
let from: WidgetFrom | undefined;
const copying = ref<{ id: string; name: string }>();
const added = computed(() =>
  seen.value?.installed
    ? newlyRead(seen.value.reads, seen.value.installed.reads)
    : []
);

// One thing at a time; what goes wrong is told where it was asked for
const during = async (what: () => Promise<void>) => {
  if (busy.value) return;
  busy.value = true;
  problem.value = '';
  try {
    await what();
  } catch (e) {
    problem.value = getApiError(e);
  } finally {
    busy.value = false;
  }
};

const load = async () => {
  const list = await getAddedWidgets();
  installed.value = list.widgets;
  broken.value = list.broken;
};
const changed = async (message: string) => {
  showMessage(message);
  emit('changed');
  await load();
};

const look = (at: WidgetFrom) =>
  during(async () => {
    seen.value = copying.value = undefined;
    const found = await lookAtWidget(at);
    // On GitHub, what gets installed is what is shown here
    from =
      'file' in at ? at : { url: at.url, commit: found.origin.commit ?? '' };
    seen.value = found;
  });
const lookAtAddress = () => look({ url: address.value.trim() });
const lookAtFile = (event: Event) => {
  const input = event.target as HTMLInputElement;
  const file = input.files?.[0];
  input.value = ''; // For the same one again, once it was changed
  if (file) void look({ file });
};
const drawSeen = () =>
  during(async () => {
    seen.value = await lookAtWidget(from!, true);
  });
const install = () =>
  during(async () => {
    const one = await installWidget(
      from!,
      !!(seen.value!.installed || seen.value!.broken)
    );
    seen.value = undefined;
    address.value = '';
    delete pictures.value[one.id];
    await changed(`${one.name} ${one.version} is installed.`);
  });

const draw = ({ id }: AddedWidget) =>
  during(async () => {
    pictures.value[id] = await getWidgetPictures(id);
  });
const lookForUpdate = async ({ id, name, origin }: AddedWidget) => {
  let newer: string | undefined;
  await during(async () => {
    const latest = await getWidgetUpdate(id);
    if (latest.newer) newer = latest.commit;
    else showMessage(`${name} is up to date.`);
  });
  if (newer) await look({ url: addressOf(origin), commit: newer });
};
const startCopy = (widget?: AddedWidget) => {
  seen.value = undefined;
  problem.value = '';
  copying.value = {
    id: widget?.id ?? '',
    name: widget ? `My ${widget.name}` : '',
  };
};
const copy = () =>
  during(async () => {
    const { id, name } = copying.value!;
    const one = await copyWidget(id, idFrom(name), name.trim());
    copying.value = undefined;
    await changed(`${one.name} is there. Download it to change it.`);
  });
const download = ({ id }: AddedWidget) =>
  during(async () => {
    const url = URL.createObjectURL(await getWidgetZip(id));
    const link = document.createElement('a');
    link.href = url;
    link.download = `${id.split('/')[1]}.zip`;
    link.click();
    setTimeout(() => URL.revokeObjectURL(url), 10_000);
  });
const remove = async ({ id, name }: { id: string; name: string }) => {
  if (!(await props.confirm(`Remove the widget “${name}” from the server?`)))
    return;
  await during(async () => {
    await removeWidget(id);
    delete pictures.value[id];
    await changed(`${name} is removed.`);
  });
};

defineExpose({
  open: () => {
    shown.value = true;
    seen.value = copying.value = undefined;
    pictures.value = {};
    // The server looks at its folder again: pages may have others now
    void during(async () => {
      await load();
      emit('changed');
    });
  },
});
</script>

<style scoped>
.added {
  align-items: start;
}
/* Mistakes in a widget come one on each line */
.problem {
  white-space: pre-line;
}
</style>
