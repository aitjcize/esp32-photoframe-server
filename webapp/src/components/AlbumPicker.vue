<template>
  <div
    v-if="chips && albums.length"
    class="chips mb-3"
    role="group"
    aria-label="Albums"
  >
    <v-chip
      v-if="allLabel"
      v-bind="chipOf(!anyListedSelected)"
      @click="selectAll(true)"
    >
      All photos
    </v-chip>
    <v-chip
      v-for="album in filtered"
      :key="album.id"
      v-bind="chipOf(modelValue.includes(valueOf(album)))"
      @click="toggle(album, !modelValue.includes(valueOf(album)))"
    >
      {{ album[labelField] }}
    </v-chip>
  </div>
  <v-text-field
    v-if="!chips"
    v-model="search"
    placeholder="Search albums…"
    prepend-inner-icon="mdi-magnify"
    variant="outlined"
    density="compact"
    hide-details
    clearable
    class="mb-2"
  ></v-text-field>

  <v-card v-if="!chips" variant="outlined" class="mb-3 album-list-card">
    <v-list
      density="compact"
      class="py-0 overflow-y-auto"
      :style="{ maxHeight: maxHeight + 'px' }"
    >
      <slot name="prepend"></slot>
      <v-divider v-if="hasPrepend && albums.length"></v-divider>
      <!-- Explicit "All": checked while none of the listed albums is picked;
           picking one turns it off, ticking it again clears the selection.
           Only the listed albums count: the model may also hold selections
           for albums this picker does not show (another connection's,
           remembered for when the frame switches back), and those stay. -->
      <template v-if="allLabel">
        <v-list-item>
          <v-checkbox
            :model-value="!anyListedSelected"
            :label="allLabel"
            :disabled="disabled"
            color="primary"
            density="compact"
            hide-details
            @update:model-value="selectAll($event)"
          ></v-checkbox>
        </v-list-item>
        <v-divider v-if="albums.length"></v-divider>
      </template>
      <v-list-item v-for="album in filtered" :key="album.id">
        <div class="d-flex align-center ga-2">
          <v-checkbox
            :model-value="modelValue.includes(valueOf(album))"
            :label="album[labelField]"
            :disabled="disabled"
            color="primary"
            density="compact"
            hide-details
            @update:model-value="toggle(album, $event)"
          ></v-checkbox>
          <v-chip
            v-if="badgeField && album[badgeField]"
            size="x-small"
            variant="tonal"
            color="primary"
            >{{ badgeText }}</v-chip
          >
        </div>
      </v-list-item>
      <v-list-item v-if="!albums.length" class="text-caption text-grey">
        {{ emptyText }}
      </v-list-item>
    </v-list>
  </v-card>
</template>

<script setup lang="ts">
import { computed, ref, useSlots } from 'vue';
import { matchesAlbum, sortCheckedFirst } from '../utils/albums';

const props = withDefaults(
  defineProps<{
    albums: any[];
    // Source albums use string ids (Immich UUID / Synology String(id)); per-device
    // pickers use numeric album ids — so accept both.
    modelValue: (string | number)[];
    labelField: string;
    // Synology source albums key on a numeric id; selections are stored as
    // strings, so stringify the value to match.
    stringify?: boolean;
    disabled?: boolean;
    emptyText?: string;
    maxHeight?: number;
    // Optional flag field on an album; when truthy the row gets a badgeText
    // chip. Used to mark Synology albums shared with (not owned by) the
    // account, which can otherwise be indistinguishable by name.
    badgeField?: string;
    badgeText?: string;
    // Label for a pinned "All" row meaning "no restriction" (an empty
    // selection). Omit it for pickers where an empty selection means none.
    allLabel?: string;
    // In a row, for few of them next to their photos
    chips?: boolean;
  }>(),
  {
    stringify: false,
    disabled: false,
    emptyText: 'No albums found.',
    maxHeight: 320,
    badgeField: '',
    badgeText: '',
    allLabel: '',
    chips: false,
  }
);
const emit = defineEmits<{ 'update:modelValue': [(string | number)[]] }>();

const slots = useSlots();
const hasPrepend = computed(() => !!slots.prepend);

const chipOf = (on: boolean) => ({
  color: on ? 'primary' : undefined,
  variant: on ? ('flat' as const) : ('outlined' as const),
  prependIcon: on ? 'mdi-check' : undefined,
  role: 'button',
  'aria-pressed': on,
  disabled: props.disabled,
});

const search = ref('');
const valueOf = (a: any) => (props.stringify ? String(a.id) : a.id);

const filtered = computed(() =>
  (props.albums || [])
    .filter((a: any) => matchesAlbum(a[props.labelField], search.value))
    .sort(
      sortCheckedFirst(props.labelField, (a: any) =>
        props.modelValue.includes(valueOf(a))
      )
    )
);

// Values of the albums this picker lists; the model may carry others.
const listedValues = computed(
  () => new Set((props.albums || []).map((a: any) => valueOf(a)))
);
const anyListedSelected = computed(() =>
  props.modelValue.some((v) => listedValues.value.has(v))
);

// "All" cannot be unticked directly: pick an album to narrow the selection.
// Ticking it drops the listed albums from the selection and nothing else.
function selectAll(checked: boolean | null) {
  if (!checked) return;
  emit(
    'update:modelValue',
    props.modelValue.filter((v) => !listedValues.value.has(v))
  );
}

function toggle(album: any, checked: boolean | null) {
  const v = valueOf(album);
  const next = props.modelValue.filter((x) => x !== v);
  if (checked) next.push(v);
  emit('update:modelValue', next);
}
</script>

<style scoped>
.chips {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  max-height: 128px;
  overflow-y: auto;
}
/* Vuetify's .v-card--variant-outlined sets `border: thin solid` with no color,
   so the border falls back to currentColor (near-black) here. Match the
   outlined search field's border instead: the field draws currentColor at
   --v-field-border-opacity (0.38), so use the theme border color at 0.38
   (dark-mode aware via --v-border-color) rather than the card's lighter 0.12
   divider opacity. */
.album-list-card {
  border-color: rgba(var(--v-border-color), 0.38) !important;
}
</style>
