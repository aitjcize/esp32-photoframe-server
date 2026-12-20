<script setup lang="ts">
// The builder for one schedule's times, which it edits in place.
import {
  cardFromCron,
  compileCard,
  describeCard,
  isValidCron,
  rawRules,
  DAY_LABELS,
  type ScheduleCard,
} from '../utils/cron';

const props = withDefaults(
  defineProps<{
    card: ScheduleCard;
    // False for pre-cron firmware: a single every-day interval only.
    supportsCron?: boolean;
  }>(),
  { supportsCron: true }
);

const dayChips = [1, 2, 3, 4, 5, 6, 0].map((v) => ({
  value: v,
  label: DAY_LABELS[v],
}));

const daysOptions = [
  { value: 'everyday', title: 'Every day' },
  { value: 'weekdays', title: 'Weekdays' },
  { value: 'weekends', title: 'Weekends' },
  { value: 'custom', title: 'Custom' },
];

const hourItems = Array.from({ length: 24 }, (_, h) => ({
  value: h,
  title: `${String(h).padStart(2, '0')}:00`,
}));

// The device can't express an hour window that wraps past midnight, so "To"
// never offers hours before "From" (use two schedules for overnight windows).
function toHourItems(card: ScheduleCard) {
  return hourItems.filter((h) => h.value >= card.fromHour);
}
function setFromHour(card: ScheduleCard, v: number) {
  card.fromHour = v;
  if (card.toHour < v) card.toHour = v;
}

function everyItems(unit: string, current?: number) {
  const base = unit === 'hours' ? [1, 2, 3, 4, 6, 8, 12] : [5, 10, 15, 20, 30];
  // A device-derived interval may not be one of the presets; keep it selectable.
  const vals =
    current != null && !base.includes(current)
      ? [...base, current].sort((a, b) => a - b)
      : base;
  return vals.map((v) => ({ value: v, title: `${v}` }));
}

function daysModel(card: ScheduleCard): string {
  return Array.isArray(card.days) ? 'custom' : card.days;
}
function setDaysMode(card: ScheduleCard, mode: string) {
  if (mode === 'custom') {
    card.days = Array.isArray(card.days) ? card.days : [1, 2, 3, 4, 5];
  } else {
    card.days = mode as ScheduleCard['days'];
  }
}
function toggleDay(card: ScheduleCard, value: number) {
  if (!Array.isArray(card.days)) card.days = [];
  const i = card.days.indexOf(value);
  if (i >= 0) {
    // Keep at least one day selected — an empty selection compiles to "every
    // day", the opposite of what deselecting everything suggests.
    if (card.days.length > 1) card.days.splice(i, 1);
  } else {
    card.days.push(value);
  }
}

function addTime(card: ScheduleCard) {
  card.times = [...card.times, '12:00'].sort();
}
function removeTime(card: ScheduleCard, idx: number) {
  card.times.splice(idx, 1);
  if (card.times.length === 0) card.times.push('12:00');
}

// Advanced keeps every rule of the schedule in one field, a rule per line.
function toggleAdvanced() {
  const card = props.card;
  if (card.raw === null) {
    card.raw = compileCard(card).join('\n') || '0 */12 *';
  } else {
    // Back to the builder when the expression maps onto it; otherwise (or
    // with several rules) it stays raw.
    const rules = rawRules(card.raw);
    if (rules.length === 1) Object.assign(card, cardFromCron(rules[0]));
  }
}
function rawValid(card: ScheduleCard): boolean {
  return card.raw === null || rawRules(card.raw).every(isValidCron);
}
</script>

<template>
  <div>
    <template v-if="card.raw !== null">
      <v-textarea
        v-model="card.raw"
        label="Cron expressions"
        rows="1"
        auto-grow
        variant="outlined"
        density="compact"
        hint="minute hour day-of-week, one per line"
        persistent-hint
        :error="!rawValid(card)"
        :error-messages="rawValid(card) ? [] : ['Invalid cron expression']"
      />
    </template>

    <template v-else>
      <template v-if="supportsCron">
        <v-btn-toggle
          :model-value="daysModel(card)"
          color="primary"
          density="compact"
          variant="outlined"
          divided
          class="mb-3 me-4 wrap-toggle"
          @update:model-value="(v: string) => v && setDaysMode(card, v)"
        >
          <v-btn
            v-for="o in daysOptions"
            :key="o.value"
            :value="o.value"
            size="small"
          >
            {{ o.title }}
          </v-btn>
        </v-btn-toggle>

        <div v-if="Array.isArray(card.days)" class="mb-3">
          <v-chip
            v-for="d in dayChips"
            :key="d.value"
            :color="card.days.includes(d.value) ? 'primary' : undefined"
            :variant="card.days.includes(d.value) ? 'flat' : 'outlined'"
            size="small"
            class="mr-1 mb-1"
            @click="toggleDay(card, d.value)"
          >
            {{ d.label }}
          </v-chip>
        </div>

        <v-btn-toggle
          v-model="card.mode"
          color="primary"
          density="compact"
          variant="outlined"
          divided
          mandatory
          class="mb-3 wrap-toggle"
        >
          <v-btn value="interval" size="small">Throughout the day</v-btn>
          <v-btn value="times" size="small">At specific times</v-btn>
        </v-btn-toggle>

        <v-row v-if="card.mode === 'interval'" dense align="center">
          <v-col cols="6" sm="2">
            <v-select
              v-model="card.every"
              :items="everyItems(card.unit, card.every)"
              label="Every"
              variant="outlined"
              density="compact"
              hide-details
            />
          </v-col>
          <v-col cols="6" sm="3">
            <v-select
              v-model="card.unit"
              :items="[
                { value: 'minutes', title: 'minutes' },
                { value: 'hours', title: 'hours' },
              ]"
              label="Unit"
              variant="outlined"
              density="compact"
              hide-details
            />
          </v-col>
          <v-col cols="6" sm="3">
            <v-select
              :model-value="card.fromHour"
              :items="hourItems"
              label="From"
              variant="outlined"
              density="compact"
              hide-details
              @update:model-value="(v: number) => setFromHour(card, v)"
            />
          </v-col>
          <v-col cols="6" sm="3">
            <v-select
              v-model="card.toHour"
              :items="toHourItems(card)"
              label="To"
              variant="outlined"
              density="compact"
              hide-details
            />
          </v-col>
        </v-row>

        <div v-else>
          <div class="d-flex flex-wrap align-center ga-2">
            <v-text-field
              v-for="(_t, ti) in card.times"
              :key="ti"
              v-model="card.times[ti]"
              type="time"
              variant="outlined"
              density="compact"
              hide-details
              style="max-width: 130px"
              append-inner-icon="mdi-close"
              @click:append-inner="removeTime(card, ti)"
            />
            <v-btn
              variant="text"
              size="small"
              prepend-icon="mdi-plus"
              @click="addTime(card)"
            >
              Add time
            </v-btn>
          </div>
        </div>
      </template>

      <!-- Pre-cron firmware: interval only, no window/days/times -->
      <template v-else>
        <v-row dense align="center">
          <v-col cols="6" sm="3">
            <v-select
              v-model="card.every"
              :items="everyItems(card.unit, card.every)"
              label="Every"
              variant="outlined"
              density="compact"
              hide-details
            />
          </v-col>
          <v-col cols="6" sm="3">
            <v-select
              v-model="card.unit"
              :items="[
                { value: 'minutes', title: 'minutes' },
                { value: 'hours', title: 'hours' },
              ]"
              label="Unit"
              variant="outlined"
              density="compact"
              hide-details
            />
          </v-col>
        </v-row>
      </template>
    </template>

    <div class="text-caption text-medium-emphasis mt-3">
      {{ describeCard(card) }}
    </div>

    <v-btn
      v-if="supportsCron"
      variant="text"
      size="x-small"
      class="mt-1 px-0"
      @click="toggleAdvanced"
    >
      {{ card.raw !== null ? 'Use builder' : 'Advanced (cron)' }}
    </v-btn>
  </div>
</template>

<style scoped>
/* Button groups wrap onto more rows on a narrow screen, each row full height */
.wrap-toggle {
  flex-wrap: wrap;
  height: auto !important;
}
.wrap-toggle :deep(.v-btn) {
  height: 36px !important;
}
</style>
