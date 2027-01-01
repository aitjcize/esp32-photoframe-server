import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import SecurityTab from './SecurityTab.vue';
import { useAuthStore } from '../stores/auth';
import { useSnackbar } from '../composables/useSnackbar';
import {
  bodyText,
  click,
  fakeBackend,
  findButton,
  flushPromises,
  inputByLabel,
  mountWithVuetify,
  typeInto,
} from '../test/helpers';

let wrapper: ReturnType<typeof mountWithVuetify>;
let backend: ReturnType<typeof fakeBackend>;
const { snackbar } = useSnackbar();

const devices = [
  { id: 1, name: 'Kitchen' },
  { id: 2, name: 'Hall' },
] as any[];

function routes(over: Record<string, any> = {}) {
  let tokens = [
    {
      id: 5,
      name: 'Kitchen token',
      device_id: 1,
      created_at: '2026-01-01T00:00:00Z',
    },
  ];
  return {
    'GET auth/sessions': {
      data: [
        {
          id: 1,
          user_agent: 'Mozilla (iPhone)',
          ip: '10.0.0.2',
          expires_at: '2026-12-31T00:00:00Z',
        },
        {
          id: 2,
          user_agent: '',
          ip: '10.0.0.3',
          expires_at: '2026-12-31T00:00:00Z',
        },
      ],
    },
    'GET auth/tokens': () => ({ data: tokens }),
    'POST auth/tokens': (req: any) => {
      tokens = [
        ...tokens,
        {
          id: 6,
          name: req.body.name,
          device_id: req.body.device_id ?? null,
          created_at: '2026-02-01T00:00:00Z',
        },
      ];
      return { data: { token: 'the-new-token' } };
    },
    'DELETE auth/tokens/5': () => {
      tokens = tokens.filter((t) => t.id !== 5);
      return { data: {} };
    },
    ...over,
  };
}

async function mountTab(over: Record<string, any> = {}) {
  backend = fakeBackend(routes(over));
  wrapper = mountWithVuetify(SecurityTab, { props: { devices } });
  await flushPromises();
}

beforeEach(() => {
  snackbar.show = false;
  snackbar.message = '';
});
afterEach(() => {
  wrapper?.unmount();
  backend?.restore();
  vi.useRealTimers();
});

describe('SecurityTab sessions', () => {
  it('lists the sessions named by their browser', async () => {
    await mountTab();
    expect(bodyText()).toContain('iPhone');
    expect(bodyText()).toContain('Unknown device');
    expect(bodyText()).toContain('10.0.0.2');
  });

  it('revokes a session once confirmed, and not when declined', async () => {
    await mountTab({ 'DELETE auth/sessions/1': { data: {} } });
    const confirm = vi.spyOn(window, 'confirm').mockReturnValueOnce(false);
    const deleteButtons = () =>
      Array.from(document.querySelectorAll('.v-list .mdi-delete')).map(
        (i) => i.closest('button')!
      );
    await click(deleteButtons()[0]);
    expect(backend.calls('DELETE auth/sessions/1')).toHaveLength(0);
    confirm.mockReturnValueOnce(true);
    await click(deleteButtons()[0]);
    expect(backend.calls('DELETE auth/sessions/1')).toHaveLength(1);
    expect(snackbar.message).toBe('Session revoked');
  });

  it('says so when no session is listed', async () => {
    await mountTab({ 'GET auth/sessions': { data: [] } });
    expect(bodyText()).toContain('No active sessions found');
  });
});

describe('SecurityTab device tokens', () => {
  it('needs a name before generating a token', async () => {
    await mountTab();
    await click(findButton('Generate'));
    expect(snackbar).toMatchObject({
      message: 'Please enter a name for the token.',
      color: 'error',
    });
    expect(backend.calls('POST auth/tokens')).toHaveLength(0);
  });

  it('shows a generated token once and adds it to the list', async () => {
    await mountTab();
    await typeInto(
      inputByLabel('Token name (e.g. Living Room Frame)'),
      'Spare'
    );
    await click(findButton('Generate'));
    expect(backend.calls('POST auth/tokens')[0].body).toEqual({
      name: 'Spare',
    });
    const shown = Array.from(document.querySelectorAll('input')).map(
      (i) => i.value
    );
    expect(shown).toContain('the-new-token');
    expect(bodyText()).toContain('Spare');
    expect(useAuthStore().tokens).toHaveLength(2);
    // The name field is cleared for the next one.
    expect(inputByLabel('Token name (e.g. Living Room Frame)').value).toBe('');
  });

  it.each([
    ['pages', "can't delete pages", 'AI agent, for pages'],
    ['frames', 'which page a frame shows', 'AI agent, for pages and frames'],
    ['widgets', 'see them with made-up data', 'AI agent, for widgets'],
  ])('makes one for an agent, for %s', async (scope, about, title) => {
    const agent = { id: 9, name: 'Agent', device_id: null, scope };
    await mountTab({
      'GET auth/tokens': { data: [agent] },
      'POST auth/tokens': { data: { token: 'for-pages' } },
    });
    await typeInto(inputByLabel('Token name (e.g. Living Room Frame)'), 'A');
    expect(bodyText()).not.toContain(about);
    const user = wrapper
      .findAllComponents({ name: 'VSelect' })
      .find((s) => s.props('label') === 'Used by')!;
    user.vm.$emit('update:modelValue', scope);
    await flushPromises();
    expect(bodyText()).toContain(about);
    expect(
      document.querySelector('a[href$="/docs/AI_AGENTS.md"]')
    ).toBeTruthy();
    await click(findButton('Generate'));
    expect(backend.calls('POST auth/tokens')[0].body).toEqual({
      name: 'A',
      scope,
    });
    // It can't be given to a frame
    expect(document.querySelector('tbody .v-select')).toBeNull();
    expect(
      document.querySelector('tbody td:nth-child(2)')!.textContent!.trim()
    ).toBe(title);
    await click(findButton('Revoke'));
    expect(bodyText()).toContain('The agent will lose access.');
  });

  it('reports a failed generation', async () => {
    await mountTab({
      'POST auth/tokens': { status: 500, data: { error: 'db locked' } },
    });
    await typeInto(inputByLabel('Token name (e.g. Living Room Frame)'), 'X');
    await click(findButton('Generate'));
    expect(snackbar.message).toBe('Failed to generate token: db locked');
  });

  it('revokes a token only after confirmation', async () => {
    await mountTab();
    expect(bodyText()).toContain('Kitchen token');
    await click(findButton('Revoke'));
    await click(findButton('Cancel'));
    expect(backend.calls('DELETE auth/tokens/5')).toHaveLength(0);
    await click(findButton('Revoke'));
    expect(bodyText()).toContain(
      'Revoke this token? The frame will lose access.'
    );
    await click(findButton('Confirm'));
    expect(backend.calls('DELETE auth/tokens/5')).toHaveLength(1);
    expect(snackbar.message).toBe('Token revoked.');
    expect(bodyText()).toContain('No active tokens found');
  });

  it('copies the generated token to the clipboard', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, 'clipboard', {
      value: { writeText },
      configurable: true,
    });
    await mountTab();
    await typeInto(inputByLabel('Token name (e.g. Living Room Frame)'), 'C');
    await click(findButton('Generate'));
    const copy = document.querySelector('.mdi-content-copy') as HTMLElement;
    await click(copy);
    expect(writeText).toHaveBeenCalledWith('the-new-token');
    expect(snackbar.message).toBe('Token copied to clipboard!');
    writeText.mockRejectedValueOnce(new Error('denied'));
    await click(copy);
    expect(snackbar.message).toMatch(/Failed to copy token automatically/);
  });
});

describe('SecurityTab account', () => {
  async function openForm() {
    await mountTab({ 'POST auth/account': { data: {} } });
    await click(findButton('Edit account'));
  }
  const fill = async (fields: Record<string, string>) => {
    for (const [label, value] of Object.entries(fields)) {
      await typeInto(inputByLabel(label), value);
    }
  };

  it.each([
    [{}, 'Current password is required.'],
    [
      { 'Current password (required)': 'old' },
      'Please provide a new username or password.',
    ],
    [
      {
        'Current password (required)': 'old',
        'New password': 'abcdef',
        'Confirm new password': 'abcdeg',
      },
      'New passwords do not match.',
    ],
    [
      {
        'Current password (required)': 'old',
        'New password': 'abc',
        'Confirm new password': 'abc',
      },
      'New password must be at least 6 characters.',
    ],
  ])('refuses %j: %s', async (fields, message) => {
    await openForm();
    await fill(fields);
    await click(findButton('Update account'));
    expect(snackbar).toMatchObject({ message, color: 'error' });
    expect(backend.calls('POST auth/account')).toHaveLength(0);
  });

  it('changes the username and password and clears the form', async () => {
    await openForm();
    await fill({
      'New username (optional)': 'boss',
      'New password': 'longenough',
      'Confirm new password': 'longenough',
      'Current password (required)': 'old',
    });
    await click(findButton('Update account'));
    expect(backend.calls('POST auth/account')[0].body).toEqual({
      old_password: 'old',
      new_username: 'boss',
      new_password: 'longenough',
    });
    expect(snackbar.message).toBe('Account updated successfully!');
    expect(inputByLabel('Current password (required)').value).toBe('');
  });

  it('shows why the server refused the change', async () => {
    await mountTab({
      'POST auth/account': { status: 401, data: { error: 'wrong password' } },
    });
    await click(findButton('Edit account'));
    await fill({
      'New username (optional)': 'boss',
      'Current password (required)': 'bad',
    });
    await click(findButton('Update account'));
    expect(snackbar.message).toBe('Failed: wrong password');
  });
});

describe('SecurityTab JWT secret', () => {
  it('rotates the secret after confirmation and then signs out', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout'] });
    await mountTab({ 'POST auth/rotate-secret': { data: {} } });
    const auth = useAuthStore();
    auth.setToken('session');
    await click(findButton('Regenerate'));
    await click(findButton('Confirm'));
    expect(backend.calls('POST auth/rotate-secret')).toHaveLength(1);
    expect(snackbar.message).toBe('JWT secret regenerated. Signing out…');
    expect(auth.isLoggedIn).toBe(true);
    vi.advanceTimersByTime(800);
    expect(auth.isLoggedIn).toBe(false);
  });

  it('keeps the session when the rotation is declined or fails', async () => {
    await mountTab({
      'POST auth/rotate-secret': { status: 500, data: { error: 'nope' } },
    });
    const auth = useAuthStore();
    auth.setToken('session');
    await click(findButton('Regenerate'));
    await click(findButton('Cancel'));
    expect(backend.calls('POST auth/rotate-secret')).toHaveLength(0);
    await click(findButton('Regenerate'));
    await click(findButton('Confirm'));
    expect(snackbar.message).toBe('Failed to regenerate secret: nope');
    expect(auth.isLoggedIn).toBe(true);
  });
});
