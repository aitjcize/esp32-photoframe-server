import { describe, it, expect, afterEach, vi } from 'vitest';
import GoogleConnectionCard from './GoogleConnectionCard.vue';
import CalendarConnectionCard from './CalendarConnectionCard.vue';
import { useConnectionsStore, type Connection } from '../stores/connections';
import { useGalleryStore } from '../stores/gallery';
import {
  bodyText,
  click,
  fakeBackend,
  findButton,
  flushPromises,
  freshPinia,
  mountWithVuetify,
} from '../test/helpers';

let wrapper: ReturnType<typeof mountWithVuetify>;
let backend: ReturnType<typeof fakeBackend>;
afterEach(() => {
  wrapper?.unmount();
  backend?.restore();
});

const google = (
  source: string,
  over: Partial<Connection> = {}
): Connection => ({
  id: 4,
  source,
  name: 'Family Google',
  enabled: true,
  connected: true,
  config: { email: 'fam@example.com' },
  created_at: '',
  ...over,
});

function mountCard(
  component: any,
  connection: Connection,
  routes: Record<string, any>,
  extra: Record<string, any> = {}
) {
  backend = fakeBackend(routes);
  const pinia = freshPinia();
  const store = useConnectionsStore();
  store.connections = [connection];
  const props = {
    confirm: vi.fn(async () => true),
    showMessage: vi.fn(),
    inform: vi.fn(async () => {}),
    beforeConnect: vi.fn(async () => {}),
    ...extra,
  };
  wrapper = mountWithVuetify(component, {
    pinia,
    props: { connection, ...props },
  });
  store.$subscribe(() => {
    const c = store.byId(connection.id);
    if (c) wrapper.setProps({ connection: c });
  });
  return { store, ...props };
}

describe('GoogleConnectionCard', () => {
  it('shows the account and its imported photo count', async () => {
    mountCard(GoogleConnectionCard, google('google_photos'), {
      'GET connections/4/count': { data: { count: 17 } },
    });
    await flushPromises();
    expect(bodyText()).toContain(
      'Connected to Google Photos as fam@example.com'
    );
    expect(bodyText()).toContain('17 photos imported');
  });

  it('opens the picker for this account', async () => {
    mountCard(GoogleConnectionCard, google('google_photos'), {
      'GET connections/4/count': { data: { count: 0 } },
    });
    await flushPromises();
    const gallery = useGalleryStore();
    const start = vi.spyOn(gallery, 'startPicker').mockResolvedValue();
    await click(findButton('Add Photos via Google'));
    expect(start).toHaveBeenCalledWith(4);
    expect(wrapper.emitted('synced')).toEqual([['google_photos']]);
  });

  it('saves pending settings, then leaves for Google consent', async () => {
    const { beforeConnect } = mountCard(
      GoogleConnectionCard,
      google('google_photos', { connected: false }),
      {
        'GET connections/4/count': { data: { count: 3 } },
        'GET connections/4/google/login': { data: { url: 'https://consent' } },
      }
    );
    await flushPromises();
    expect(bodyText()).toContain(
      '3 photos imported earlier are still available'
    );
    await click(findButton('Connect Google account'));
    expect(beforeConnect).toHaveBeenCalled();
    expect(backend.calls('GET connections/4/google/login')).toHaveLength(1);
  });

  it('reports a failed sign-in start', async () => {
    const { showMessage } = mountCard(
      GoogleConnectionCard,
      google('google_photos', { connected: false }),
      {
        'GET connections/4/count': { data: { count: 0 } },
        'GET connections/4/google/login': {
          status: 400,
          data: { error: 'no client id' },
        },
      }
    );
    await flushPromises();
    await click(findButton('Connect Google account'));
    expect(showMessage).toHaveBeenCalledWith(
      'Failed to connect: no client id',
      true
    );
  });

  it('clears the imports, disconnects and deletes', async () => {
    const { showMessage, store } = mountCard(
      GoogleConnectionCard,
      google('google_photos'),
      {
        'GET connections/4/count': { data: { count: 5 } },
        'DELETE gallery/photos': { data: {} },
        'POST connections/4/logout': { data: {} },
        'GET connections/4': {
          data: google('google_photos', { connected: false }),
        },
        'DELETE connections/4': { data: {} },
      }
    );
    await flushPromises();
    await click(findButton('Clear All Photos'));
    expect(store.counts[4]).toBe(0);
    await click(findButton('Disconnect'));
    expect(showMessage).toHaveBeenCalledWith('Disconnected.');
    await flushPromises();
    expect(bodyText()).toContain('Connect Google account');
    await click(
      document.querySelector(
        'button[title="Delete this connection and its photos"]'
      )!
    );
    expect(wrapper.emitted('deleted')).toEqual([[4]]);
  });
});

describe('CalendarConnectionCard', () => {
  it('lists the calendars of a signed-in account', async () => {
    mountCard(CalendarConnectionCard, google('google_calendar'), {
      'GET connections/4/calendars': {
        data: [
          { id: 'a', summary: 'Family' },
          { id: 'b', summary: 'Work' },
        ],
      },
    });
    await flushPromises();
    expect(bodyText()).toContain('Signed in as fam@example.com');
    expect(bodyText()).toContain('2 calendars');
    expect(bodyText()).toContain('Family');
    expect(bodyText()).toContain('Work');
  });

  it('asks to sign in again when calendar access was not granted', async () => {
    mountCard(CalendarConnectionCard, google('google_calendar'), {
      'GET connections/4/calendars': { status: 403, data: { error: 'scope' } },
      'GET connections/4/google/login': { data: { url: 'https://consent' } },
    });
    await flushPromises();
    expect(bodyText()).toContain('signed in without calendar access');
    await click(findButton('Sign in again'));
    expect(backend.calls('GET connections/4/google/login')).toHaveLength(1);
  });

  it('does not load calendars for a signed-out account', async () => {
    mountCard(
      CalendarConnectionCard,
      google('google_calendar', { connected: false }),
      {}
    );
    await flushPromises();
    expect(backend.seen).toHaveLength(0);
    expect(findButton('Sign in with Google')).toBeTruthy();
  });

  it('names the frames that still show the account it would remove', async () => {
    const { inform } = mountCard(
      CalendarConnectionCard,
      google('google_calendar'),
      {
        'GET connections/4/calendars': { data: [] },
        'DELETE connections/4': {
          status: 409,
          data: { code: 'in_use', devices: [{ id: 1, name: 'Hall' }] },
        },
      }
    );
    await flushPromises();
    await click(document.querySelector('button[title="Remove this account"]')!);
    expect(inform).toHaveBeenCalledWith(
      `The account "Family Google" is used by the frame Hall. Pick another account for their calendar in the frame's settings first, then try again.`,
      'Account in use'
    );
  });

  it('disconnects and forgets the calendars', async () => {
    mountCard(CalendarConnectionCard, google('google_calendar'), {
      'GET connections/4/calendars': { data: [{ id: 'a', summary: 'Family' }] },
      'POST connections/4/logout': { data: {} },
      'GET connections/4': {
        data: google('google_calendar', { connected: false }),
      },
    });
    await flushPromises();
    const calendarChips = () =>
      Array.from(document.querySelectorAll('.v-chip')).filter(
        (c) => (c.textContent || '').trim() === 'Family'
      );
    expect(calendarChips()).toHaveLength(1);
    await click(findButton('Disconnect'));
    await flushPromises();
    expect(calendarChips()).toHaveLength(0);
    expect(findButton('Sign in with Google')).toBeTruthy();
  });
});
