<template>
  <div v-if="status?.channel" class="mt-5">
    <v-select
      label="Release channel"
      :items="channels"
      :model-value="status.channel"
      :disabled="
        busy ||
        !status.device_id ||
        !!status.pending ||
        status.state === 'changed' ||
        status.state === 'auth'
      "
      :loading="busy"
      density="compact"
      variant="outlined"
      persistent-hint
      hint="Changes apply immediately or queue until the frame connects. Dev builds may be unstable. To return from a Dev build to Stable, use Check and Install in the frame’s web interface."
      @update:model-value="select"
    />
    <div v-if="!status.device_id" class="text-caption mt-1">
      Reopen these settings while the frame is awake to verify its identity
      before switching channels.
    </div>
    <div v-else-if="status.state === 'offline'" class="text-caption mt-1">
      Frame unreachable. Showing its last reported channel.
    </div>
    <div v-if="status.pending" class="text-body-2 mt-2">
      Queued channel: {{ title(status.pending) }}. The server will retry when
      the frame requests an image.
      <div>
        <v-btn
          size="small"
          variant="text"
          color="primary"
          :disabled="busy || status.state === 'auth'"
          @click="select(status.pending)"
          >Retry now</v-btn
        >
        <v-btn
          size="small"
          variant="text"
          :disabled="busy"
          @click="send('DELETE', status.pending)"
          >Cancel change</v-btn
        >
      </div>
    </div>
  </div>
  <div v-else-if="!error" class="text-body-2 text-medium-emphasis">
    {{ status ? noChannel[status.state] : 'Reading the release channel…' }}
  </div>
  <div v-if="error" role="alert" class="text-body-2 text-error mt-2">
    {{ error }}
  </div>
</template>

<script setup lang="ts">
import { ref, onMounted } from 'vue';
import { api } from '../api';

type Channel = 'stable' | 'dev';
interface Status {
  host: string;
  device_id: string;
  channel: Channel | '';
  pending: Channel | '';
  state: string;
}

const props = defineProps<{ deviceId: number; host: string }>();
const channels = [
  { title: 'Stable', value: 'stable' },
  { title: 'Dev', value: 'dev' },
];
const title = (channel: Channel) =>
  channels.find((c) => c.value === channel)?.title;
const status = ref<Status>();
const error = ref('');
const busy = ref(false);
// Why there is no channel to show
const noChannel: Record<string, string> = {
  unsupported: "This frame's firmware has no release channels.",
  offline: 'Frame unreachable. Reopen these settings while it is awake.',
};
const messages: Record<string, string> = {
  auth: 'Check the stored frame password before changing channels.',
  busy: 'The frame is checking or installing an update.',
  changed:
    'A different frame answered. Check the saved host and reconnect the original frame.',
  unverified:
    'Reopen these settings while the original frame is awake to verify its identity.',
  error: 'The frame refused the channel request.',
};

// Mounted separately for each saved device and host. The device dialog's
// Save button must never send a channel with ordinary config.
async function send(method: 'GET' | 'PUT' | 'DELETE', channel?: Channel) {
  if (busy.value) return;
  busy.value = true;
  error.value = '';
  try {
    const { data } = await api.request<Status>({
      url: `/devices/${props.deviceId}/ota/channel`,
      method,
      ...(method === 'GET'
        ? { params: { host: props.host } }
        : {
            data: {
              host: props.host,
              device_id: status.value?.device_id,
              channel,
            },
          }),
    });
    status.value = data;
    error.value = messages[data.state] || '';
    if (method === 'PUT' && data.state === 'unsupported')
      error.value = 'This firmware no longer supports release channels.';
  } catch {
    error.value =
      'Could not confirm the release channel. Reopen the device to check its status.';
  } finally {
    busy.value = false;
  }
}

function select(channel: Channel) {
  void send('PUT', channel);
}

onMounted(() => send('GET'));
</script>
