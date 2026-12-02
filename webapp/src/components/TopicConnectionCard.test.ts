import { describe, it, expect, afterEach, vi } from 'vitest';
import TopicConnectionCard from './TopicConnectionCard.vue';
import TopicManager from './TopicManager.vue';
import { useConnectionsStore, type Connection } from '../stores/connections';
import {
  bodyText,
  click,
  fakeBackend,
  findButton,
  flushPromises,
  freshPinia,
  inputByLabel,
  mountWithVuetify,
  typeInto,
} from '../test/helpers';

let wrapper: ReturnType<typeof mountWithVuetify>;
let backend: ReturnType<typeof fakeBackend>;
afterEach(() => {
  wrapper?.unmount();
  backend?.restore();
});

const unsplash = (over: Partial<Connection> = {}): Connection => ({
  id: 8,
  source: 'unsplash',
  name: 'Unsplash',
  enabled: true,
  connected: false,
  config: {},
  created_at: '',
  ...over,
});

function mountCard(connection: Connection, routes: Record<string, any> = {}) {
  backend = fakeBackend(routes);
  const pinia = freshPinia();
  const store = useConnectionsStore();
  store.connections = [connection];
  const props = {
    confirm: vi.fn(async () => true),
    showMessage: vi.fn(),
    inform: vi.fn(async () => {}),
  };
  wrapper = mountWithVuetify(TopicConnectionCard, {
    pinia,
    props: { connection, ...props },
  });
  store.$subscribe(() => {
    const c = store.byId(connection.id);
    if (c) wrapper.setProps({ connection: c });
  });
  return { store, ...props };
}

const addTopic = async (t: string) => {
  const input = document.querySelector(
    'input[placeholder="Add a topic (e.g. mountains)"]'
  ) as HTMLInputElement;
  await typeInto(input, t);
  await click(findButton('Add'));
};

describe('TopicConnectionCard', () => {
  it('stores the key and verifies it, then shows the topics', async () => {
    const { showMessage } = mountCard(unsplash(), {
      'PUT connections/8': {
        data: unsplash({ config: { has_api_key: true } }),
      },
      'POST connections/8/test': {
        data: unsplash({ connected: true, config: { has_api_key: true } }),
      },
      'GET connections/8/count': { data: { count: 12 } },
      'GET connections/8/topics': { data: { topics: ['mountains'] } },
    });
    await flushPromises();
    expect(findButton('Connect').disabled).toBe(true);
    await typeInto(inputByLabel('Unsplash Access Key'), 'access');
    await click(findButton('Connect'));
    expect(backend.calls('PUT connections/8')[0].body).toEqual({
      config: { api_key: 'access' },
      enabled: true,
    });
    expect(showMessage).toHaveBeenCalledWith('Connection Successful!');
    await flushPromises();
    expect(bodyText()).toContain('Connected to Unsplash');
    expect(bodyText()).toContain('12 photos synced');
    expect(bodyText()).toContain('mountains');
  });

  it('reconnects with the stored key without sending one', async () => {
    mountCard(unsplash({ config: { has_api_key: true } }), {
      'POST connections/8/test': {
        status: 400,
        data: { error: 'invalid key' },
      },
    });
    await flushPromises();
    expect(inputByLabel('Unsplash Access Key').placeholder).toBe('(unchanged)');
    await click(findButton('Connect'));
    expect(backend.calls('PUT connections/8')).toHaveLength(0);
    expect(backend.calls('POST connections/8/test')).toHaveLength(1);
  });

  it('labels a Pexels key as such', async () => {
    mountCard(unsplash({ source: 'pexels', name: 'Pexels' }));
    await flushPromises();
    expect(inputByLabel('Pexels API Key')).toBeTruthy();
  });

  it('saves added topics once, case-insensitively, and offers to sync', async () => {
    let topics = ['mountains'];
    const { confirm } = mountCard(unsplash({ connected: true }), {
      'GET connections/8/count': { data: { count: 0 } },
      'GET connections/8/topics': () => ({ data: { topics } }),
      'POST connections/8/topics': (req: any) => {
        topics = req.body.topics;
        return { data: { topics } };
      },
      'POST connections/8/sync': { data: {} },
    });
    await flushPromises();
    await addTopic('Ocean ');
    await addTopic('MOUNTAINS');
    await addTopic('   ');
    expect(
      backend.calls('POST connections/8/topics').map((r) => r.body.topics)
    ).toEqual([
      ['mountains', 'Ocean'],
      ['mountains', 'Ocean'],
    ]);
    await (wrapper.vm as any).promptIfDirty();
    expect(confirm).toHaveBeenCalledWith(
      'You changed the topics of Unsplash. Sync now to import photos for them?'
    );
    expect(backend.calls('POST connections/8/sync')).toHaveLength(1);
  });

  it('puts back a removed topic a frame still uses', async () => {
    const { inform } = mountCard(unsplash({ connected: true }), {
      'GET connections/8/count': { data: { count: 0 } },
      'GET connections/8/topics': { data: { topics: ['sea', 'sky'] } },
      'POST connections/8/topics': {
        status: 409,
        data: { code: 'in_use', devices: [{ id: 2, name: 'Den' }] },
      },
    });
    await flushPromises();
    const close = document.querySelector('.v-chip__close') as HTMLElement;
    await click(close);
    expect(inform).toHaveBeenCalledWith(
      expect.stringContaining('A topic you removed is used by the frame Den.'),
      'Topic in use'
    );
    expect(bodyText()).toContain('sea');
    expect(bodyText()).toContain('sky');
  });

  it('keeps the topics syncing when clearing photos, and saves options', async () => {
    const { showMessage, store } = mountCard(
      unsplash({ connected: true, config: { randomize_results: false } }),
      {
        'GET connections/8/count': { data: { count: 5 } },
        'GET connections/8/topics': { data: { topics: [] } },
        'POST connections/8/clear': { data: {} },
        'PUT connections/8': { data: unsplash({ connected: true }) },
      }
    );
    await flushPromises();
    expect(bodyText()).toContain('No topics yet.');
    await click(findButton('Clear All Photos'));
    expect(backend.calls('POST connections/8/clear')).toHaveLength(1);
    expect(store.counts[8]).toBe(0);
    expect(showMessage).toHaveBeenCalledWith('All photos deleted.');
    expect(wrapper.emitted('synced')).toEqual([['unsplash']]);
    await click(inputByLabel('Randomize results'));
    expect(backend.calls('PUT connections/8')[0].body).toEqual({
      config: {
        randomize_results: true,
        auto_sync_enabled: false,
        auto_sync_interval_minutes: 60,
      },
    });
  });

  it('deletes the connection, or says which frames use it', async () => {
    const { inform } = mountCard(unsplash(), {
      'DELETE connections/8': {
        status: 409,
        data: {
          code: 'in_use',
          devices: [
            { id: 1, name: 'A' },
            { id: 2, name: 'B' },
          ],
        },
      },
    });
    await flushPromises();
    const del = document.querySelector(
      'button[title="Delete this connection and its photos"]'
    )!;
    await click(del);
    expect(inform).toHaveBeenCalledWith(
      expect.stringContaining('is used by 2 frames: A, B.'),
      'Connection in use'
    );
    backend.routes['DELETE connections/8'] = { data: {} };
    await click(del);
    expect(wrapper.emitted('deleted')).toEqual([[8]]);
  });
});

describe('TopicManager', () => {
  it('follows the stored topics and emits the option changes', async () => {
    wrapper = mountWithVuetify(TopicManager, {
      props: {
        title: 'Search topics',
        topics: ['a'],
        count: 3,
        loading: false,
        randomizeResults: false,
        autoSyncEnabled: true,
        autoSyncInterval: 60,
        autoSyncOptions: [{ title: 'Every 1 hour', value: 60 }],
      },
    });
    expect(bodyText()).toContain('3 photos');
    await wrapper.setProps({ topics: ['b', 'c'] });
    const chips = Array.from(document.querySelectorAll('.v-chip')).map((c) =>
      (c.textContent || '').trim()
    );
    expect(chips).toEqual(['b', 'c']);
    await click(inputByLabel('Auto Sync Topics'));
    await click(findButton('Sync Now'));
    expect(wrapper.emitted('update:autoSyncEnabled')).toEqual([[false]]);
    expect(wrapper.emitted('sync')).toHaveLength(1);
  });
});
