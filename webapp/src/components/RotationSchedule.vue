<script setup lang="ts">
// The frame's rotation schedules as a list; each is edited in a dialog with
// its times, where its pictures come from and, from this server, its own
// photo source.
import { ref, computed, provide, watch } from 'vue';
import { useDisplay } from 'vuetify';
import ScheduleCardEditor from './ScheduleCardEditor.vue';
import { usePagesStore } from '../stores/pages';
import { PREVIEW_SIDE } from '../utils/previewSide';
import {
  compileCard,
  cronToInterval,
  describeCard,
  isValidCron,
  newCard,
  type ScheduleCard,
  type QuietHours,
} from '../utils/cron';
import {
  MAX_SCHEDULE_RULES,
  cardFromSchedule,
  copyBinding,
  fetchesFromServer,
  serverOf,
  shareManageConfig,
  isServerImageUrl,
  newSchedule,
  nextScheduleRuns,
  rotationSourceItems,
  scheduleConflict,
  type RotationSource,
  type ScheduleBindingDraft,
  type ScheduleItem,
  type ScheduleSettings,
} from '../utils/schedules';

const props = withDefaults(
  defineProps<{
    modelValue: ScheduleItem[];
    sleep?: QuietHours | null;
    disabled?: boolean;
    // False for pre-cron firmware, which only understands a single every-day
    // interval. Switches this editor to a simplified interval-only form.
    supportsCron?: boolean;
    // The frame takes rotate_schedules: the source settings per schedule
    supportsSources?: boolean;
    // The image URL this server gives frames ('' for none)
    serverImageUrl?: string;
    // The configured device-facing base URL of this server ('' for none)
    serverBaseUrl?: string;
    // URLs the server knows fetch from it (they send the frame's token)
    serverUrls?: string[];
    // Names a schedule's own photo source for the list
    bindingLabel?: (b: ScheduleBindingDraft) => string;
    // Whether a schedule's own photo source is set up far enough to use
    bindingReady?: (b: ScheduleBindingDraft) => boolean;
  }>(),
  {
    sleep: null,
    disabled: false,
    supportsCron: true,
    supportsSources: false,
    serverImageUrl: '',
    serverBaseUrl: '',
    serverUrls: () => [],
    bindingLabel: () => '',
    bindingReady: () => true,
  }
);
const emit = defineEmits<{ 'update:modelValue': [ScheduleItem[]] }>();

// A single every-day interval card derived from a number of seconds.
function intervalCard(seconds: number): ScheduleCard {
  const c = newCard();
  c.mode = 'interval';
  c.days = 'everyday';
  c.fromHour = 0;
  c.toHour = 23;
  if (seconds >= 3600 && seconds % 3600 === 0) {
    c.unit = 'hours';
    c.every = seconds / 3600;
  } else {
    c.unit = 'minutes';
    c.every = seconds < 60 ? 1 : Math.floor(seconds / 60);
  }
  return c;
}

function cardOf(item: ScheduleItem): ScheduleCard {
  // Pre-cron firmware: an interval, so the user can't build a schedule the
  // device can't run.
  if (!props.supportsCron) {
    return intervalCard(cronToInterval(item.cron) ?? 3600);
  }
  return cardFromSchedule(item.cron);
}

const items = computed(() => props.modelValue || []);
const totalRules = computed(() =>
  items.value.reduce((n, s) => n + s.cron.length, 0)
);
const overBudget = computed(() => totalRules.value > MAX_SCHEDULE_RULES);

const orderItems = [
  { value: 'random', title: 'Random' },
  { value: 'sequential', title: 'In order' },
];

const isServerUrl = (url: string) =>
  isServerImageUrl(url, props.serverBaseUrl, window.location.hostname) ||
  props.serverUrls.includes(url.trim());
const fromServer = (s: Pick<ScheduleItem, 'source' | 'url'>) =>
  props.supportsSources && fetchesFromServer(s, isServerUrl);

// What a schedule shows, short: for the list, the chips and the overlap note.
function sourceLabel(s: ScheduleItem): string {
  if (fromServer(s)) {
    return (s.binding.key && props.bindingLabel(s.binding)) || 'This server';
  }
  if (s.source === 'url') {
    try {
      return `URL: ${new URL(s.url.trim()).host}`;
    } catch {
      return 'URL';
    }
  }
  return 'Storage';
}
function summary(s: ScheduleItem): string {
  const when = describeCard(cardOf(s));
  return props.supportsSources ? `${when} · ${sourceLabel(s)}` : when;
}

const mixed = computed(
  () => props.supportsSources && new Set(items.value.map(sourceLabel)).size > 1
);

const upcoming = computed(() => {
  const sleep = props.sleep?.enabled
    ? { enabled: true, start: props.sleep.start, end: props.sleep.end }
    : null;
  return nextScheduleRuns(items.value, new Date(), 4, sleep).map((r) => {
    const when = r.at.toLocaleString([], {
      weekday: 'short',
      hour: '2-digit',
      minute: '2-digit',
    });
    return mixed.value
      ? `${when} · ${sourceLabel(items.value[r.index])}`
      : when;
  });
});

const conflict = computed(() => {
  if (!mixed.value) return null;
  const c = scheduleConflict(
    items.value.map((s) => ({ cron: s.cron, label: sourceLabel(s) }))
  );
  if (!c) return null;
  const at = c.at.toLocaleString([], {
    weekday: 'short',
    hour: '2-digit',
    minute: '2-digit',
  });
  return (
    `Schedules ${c.first + 1} and ${c.second + 1} both rotate at ${at} ` +
    `with different sources; Schedule ${c.first + 1} wins.`
  );
});

// The schedule being edited: a copy, applied with Done.
type Draft = ScheduleSettings & {
  id: string;
  card: ScheduleCard;
  binding: ScheduleBindingDraft;
  raw: Record<string, any>;
};
const dialog = ref(false);
const editIndex = ref(-1);
const draft = ref<Draft | null>(null);

function openEditor(index: number) {
  // A new schedule starts with the settings of the one before it
  const base =
    index >= 0
      ? items.value[index]
      : newSchedule(
          props.supportsSources && props.supportsCron,
          props.supportsSources
            ? items.value[items.value.length - 1]
            : undefined
        );
  editIndex.value = index;
  const { cron: _cron, ...rest } = base;
  draft.value = {
    ...rest,
    card: cardOf(base),
    binding: copyBinding(base.binding),
  };
  dialog.value = true;
}

const draftRules = computed(() =>
  draft.value ? compileCard(draft.value.card) : []
);
const draftRulesValid = computed(() => draftRules.value.every(isValidCron));
// The rules every schedule would use with this one saved
const draftTotal = computed(
  () =>
    totalRules.value -
    (editIndex.value >= 0 ? items.value[editIndex.value].cron.length : 0) +
    draftRules.value.length
);
const draftFromServer = computed(
  () => !!draft.value && fromServer(draft.value)
);
// A page has its picture beside everything else, where it stays in view
const { mdAndUp } = useDisplay();
const pages = usePagesStore();
const twoColumns = computed(
  () =>
    mdAndUp.value &&
    draftFromServer.value &&
    draft.value!.binding.key === 'page' &&
    !!pages.byId(draft.value!.binding.page_id)
);
const side = ref<HTMLElement | null>(null);
provide(PREVIEW_SIDE, side);
const draftBindingReady = computed(
  () => !draftFromServer.value || props.bindingReady(draft.value!.binding)
);
const draftUrlValid = computed(
  () =>
    !draft.value ||
    draft.value.source !== 'url' ||
    /^https?:\/\/\S+$/.test(draft.value.url.trim())
);

const sourceItems = computed(() =>
  rotationSourceItems(!!props.serverImageUrl || draftFromServer.value)
);

// The URL and token the schedule has of its own, and those of this server.
// Neither token goes to the other's URL, nor does this server's management.
type Endpoint = { url: string; token: string };
let own: Endpoint = { url: '', token: '' };
let ours: Endpoint = { url: '', token: '' };
let switching = false;

// To the frame this server is a URL too: one managed by it
const draftSource = computed<RotationSource>({
  get: () =>
    draftFromServer.value ? 'server' : (draft.value?.source ?? 'storage'),
  set(source) {
    const d = draft.value;
    if (!d || source === draftSource.value) return;
    switching = true;
    const had = { url: d.url, token: d.access_token };
    // On storage it may still have the one it fetched from here at
    const hadOurs = isServerUrl(d.url);
    if (hadOurs) ours = had;
    else own = had;
    const next =
      source !== 'server'
        ? own
        : ours.url
          ? ours
          : { url: props.serverImageUrl, token: '' };
    d.source = source === 'storage' ? 'storage' : 'url';
    d.url = next.url;
    d.access_token = next.token;
    if (source === 'server') d.manage_config = true;
    else if (hadOurs) d.manage_config = false;
    switching = false;
  },
});

// The same for a URL typed over the other's
watch(
  [draft, draftFromServer],
  ([d, server], [before, wasServer]) => {
    if (!d || switching) return;
    if (d !== before) {
      own = { url: '', token: '' };
      ours = { url: '', token: '' };
    } else if (server && !wasServer) {
      own = { url: '', token: d.access_token };
      const url = d.url.trim();
      d.access_token =
        items.value.find((s) => s.url.trim() === url && fromServer(s))
          ?.access_token ?? '';
    } else if (!server && wasServer) {
      d.access_token = own.token;
      d.manage_config = false;
    }
  },
  { flush: 'sync' }
);

// Other schedules on the draft's server share its manage switch, which stays
// on while any of them fetches from this server
const draftServerOthers = computed(() => {
  const server = draft.value && serverOf(draft.value.url);
  return server
    ? items.value.filter(
        (s, i) => i !== editIndex.value && serverOf(s.url) === server
      )
    : [];
});
const draftManageForced = computed(
  () => draftFromServer.value || draftServerOthers.value.some(fromServer)
);

function saveDraft() {
  const d = draft.value;
  if (
    !d ||
    !draftRulesValid.value ||
    !draftUrlValid.value ||
    !draftBindingReady.value ||
    draftTotal.value > MAX_SCHEDULE_RULES
  ) {
    return;
  }
  const { card: _card, ...rest } = d;
  const item: ScheduleItem = {
    ...rest,
    url: d.url.trim(),
    // The server needs it to keep sending the frame's settings
    manage_config: draftManageForced.value || d.manage_config,
    cron: draftRules.value,
  };
  const next = [...items.value];
  if (editIndex.value >= 0) next[editIndex.value] = item;
  else next.push(item);
  emit('update:modelValue', shareManageConfig(next, item));
  dialog.value = false;
}

function removeSchedule(index: number) {
  emit(
    'update:modelValue',
    items.value.filter((_, i) => i !== index)
  );
}
</script>

<template>
  <div>
    <v-alert
      v-if="!supportsCron"
      type="info"
      variant="tonal"
      density="compact"
      class="mb-4"
    >
      This frame's firmware only supports a simple repeating interval. Update
      the firmware for day-of-week and specific-time schedules.
    </v-alert>

    <v-card variant="outlined" :disabled="disabled" class="mb-4">
      <v-list class="py-0">
        <template v-for="(s, idx) in items" :key="s.id || idx">
          <v-divider v-if="idx > 0" />
          <v-list-item class="schedule-row py-3">
            <v-list-item-title class="text-body-1">
              Schedule {{ idx + 1 }}
            </v-list-item-title>
            <v-list-item-subtitle class="schedule-summary text-body-2 mt-1">
              {{ summary(s) }}
            </v-list-item-subtitle>
            <template #append>
              <v-btn
                icon="mdi-pencil"
                variant="text"
                size="small"
                :title="`Edit schedule ${idx + 1}`"
                @click="openEditor(idx)"
              />
              <v-btn
                v-if="items.length > 1"
                icon="mdi-delete"
                variant="text"
                size="small"
                :title="`Delete schedule ${idx + 1}`"
                @click="removeSchedule(idx)"
              />
            </template>
          </v-list-item>
        </template>
      </v-list>
    </v-card>

    <v-btn
      v-if="supportsCron"
      variant="outlined"
      size="small"
      prepend-icon="mdi-plus"
      :disabled="disabled || totalRules >= MAX_SCHEDULE_RULES"
      @click="openEditor(-1)"
    >
      Add schedule
    </v-btn>

    <v-alert
      v-if="supportsCron && overBudget"
      type="warning"
      variant="tonal"
      density="compact"
      class="mt-3"
    >
      This uses {{ totalRules }} rules, but the frame supports at most 7. Remove
      a schedule or simplify the specific times.
    </v-alert>

    <v-alert
      v-if="conflict"
      type="info"
      variant="tonal"
      density="compact"
      class="mt-3"
    >
      {{ conflict }}
    </v-alert>

    <div class="mt-6">
      <div class="text-body-2 text-medium-emphasis mb-2">
        Upcoming rotations
      </div>
      <template v-if="upcoming.length">
        <v-chip
          v-for="(r, i) in upcoming"
          :key="i"
          class="mr-2 mb-2 upcoming-chip"
          variant="tonal"
        >
          {{ r }}
        </v-chip>
        <div class="text-caption text-disabled mt-1">
          Times shown in this browser's time zone; the frame follows the Time
          zone on its General tab.
        </div>
      </template>
      <div v-else class="text-caption text-disabled">
        No upcoming rotations for this schedule.
      </div>
    </div>

    <v-dialog
      v-model="dialog"
      :max-width="twoColumns ? 1120 : 640"
      scrollable
      :fullscreen="$vuetify.display.xs"
    >
      <v-card v-if="draft" class="schedule-dialog">
        <v-card-title>
          {{ editIndex >= 0 ? `Schedule ${editIndex + 1}` : 'New schedule' }}
        </v-card-title>
        <v-card-text :class="{ two: twoColumns }">
          <div>
            <ScheduleCardEditor
              :card="draft.card"
              :supports-cron="supportsCron"
            />

            <template v-if="supportsSources">
              <v-divider class="my-4" />
              <div class="where">
                <v-select
                  v-model="draftSource"
                  :items="sourceItems"
                  item-title="title"
                  item-value="value"
                  label="Source"
                  variant="outlined"
                  density="compact"
                  hide-details
                />
                <slot
                  v-if="draftFromServer"
                  name="binding"
                  :binding="draft.binding"
                  :schedule-id="draft.id"
                />
              </div>
              <v-select
                v-if="draft.source === 'storage'"
                v-model="draft.order"
                :items="orderItems"
                item-title="title"
                item-value="value"
                label="Order"
                variant="outlined"
                density="compact"
                hide-details
                class="mb-3"
              />
              <template v-if="draft.source === 'url'">
                <v-text-field
                  v-if="!draftFromServer"
                  v-model="draft.url"
                  label="Image URL"
                  variant="outlined"
                  density="compact"
                  placeholder="https://example.com/image"
                  :error-messages="
                    draftUrlValid ? [] : ['An http:// or https:// URL']
                  "
                  :hide-details="draftUrlValid"
                  class="mb-3"
                />
                <template v-if="!draftFromServer">
                  <v-text-field
                    v-model="draft.access_token"
                    label="Access token"
                    variant="outlined"
                    density="compact"
                    hint="Sent as Authorization: Bearer to this URL only"
                    persistent-hint
                    autocomplete="off"
                    class="mb-3"
                  />
                  <v-row dense>
                    <v-col cols="12" sm="6">
                      <v-text-field
                        v-model="draft.http_header_key"
                        label="Custom header name"
                        variant="outlined"
                        density="compact"
                        hide-details
                        autocomplete="off"
                      />
                    </v-col>
                    <v-col cols="12" sm="6">
                      <v-text-field
                        v-model="draft.http_header_value"
                        label="Custom header value"
                        variant="outlined"
                        density="compact"
                        hide-details
                        autocomplete="off"
                      />
                    </v-col>
                  </v-row>
                </template>
                <v-checkbox
                  v-model="draft.save_downloaded_images"
                  label="Save downloaded images to Downloads album"
                  color="primary"
                  density="compact"
                  hide-details
                />
                <v-checkbox
                  :model-value="draftManageForced || draft.manage_config"
                  :disabled="draftManageForced"
                  label="Let this server manage the frame's settings"
                  color="primary"
                  density="compact"
                  :hint="
                    (draftManageForced
                      ? 'Needed for this server to send the frame its settings'
                      : 'Its responses may change this frame\'s settings, as the PhotoFrame server does. Only for a server you trust.') +
                    (draftServerOthers.length
                      ? '. Applies to every schedule using this server.'
                      : '')
                  "
                  persistent-hint
                  @update:model-value="
                    (v: boolean | null) => (draft!.manage_config = !!v)
                  "
                />
              </template>
            </template>

            <v-alert
              v-if="draftTotal > MAX_SCHEDULE_RULES"
              type="warning"
              variant="tonal"
              density="compact"
              class="mt-3"
            >
              The schedules would use {{ draftTotal }} rules, but the frame
              supports at most 7.
            </v-alert>
          </div>
          <div v-if="twoColumns" class="side">
            <div ref="side" class="stays"></div>
          </div>
        </v-card-text>
        <v-card-actions>
          <v-spacer />
          <v-btn variant="text" @click="dialog = false">Cancel</v-btn>
          <v-btn
            color="primary"
            variant="flat"
            :disabled="
              !draftRulesValid ||
              !draftUrlValid ||
              !draftBindingReady ||
              draftTotal > MAX_SCHEDULE_RULES
            "
            @click="saveDraft"
          >
            Done
          </v-btn>
        </v-card-actions>
      </v-card>
    </v-dialog>
  </div>
</template>

<style scoped>
.where {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 12px;
  margin-bottom: 12px;
}
@media (min-width: 600px) {
  .where:has(> :nth-child(2)) {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
.two {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
  padding: 0 !important;
}
.two > :first-child {
  padding: 8px 24px 16px 16px;
}
.side {
  padding: 24px;
  background: #e6e9e6;
}
.stays {
  position: sticky;
  top: 24px;
}
.stays :deep(.look) {
  --tall: min(620px, 94vh - 220px);
}
/* A long upcoming-rotation label wraps instead of being cut off */
.upcoming-chip {
  height: auto !important;
  min-height: 32px;
  white-space: normal;
}
.schedule-summary {
  white-space: normal;
  -webkit-line-clamp: unset;
}
</style>
