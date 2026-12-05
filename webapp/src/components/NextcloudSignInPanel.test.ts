import { describe, it, expect, afterEach } from 'vitest';
import NextcloudSignInPanel from './NextcloudSignInPanel.vue';
import { flushPromises, mountWithVuetify } from '../test/helpers';

let wrapper: ReturnType<typeof mountWithVuetify>;
afterEach(() => wrapper?.unmount());

const mountPanel = (loginUrl: string, serverUrl?: string) =>
  (wrapper = mountWithVuetify(NextcloudSignInPanel, {
    props: { loginUrl, serverUrl },
  }));

describe('NextcloudSignInPanel', () => {
  it('links to the sign-in page', async () => {
    mountPanel(
      'https://cloud.example/login/v2/flow/x',
      'https://cloud.example'
    );
    await flushPromises();
    expect(wrapper.find('a').attributes('href')).toBe(
      'https://cloud.example/login/v2/flow/x'
    );
    expect(wrapper.text()).not.toContain('not the server you entered');
  });

  it('warns when the sign-in page is on another host', async () => {
    mountPanel('https://evil.example/login', 'https://Cloud.example/nextcloud');
    await flushPromises();
    expect(wrapper.text()).toContain('evil.example');
    expect(wrapper.text()).toContain('not the server you entered');
  });

  it('does not warn without a comparable server URL', async () => {
    mountPanel('https://cloud.example/login', 'cloud.example');
    await flushPromises();
    expect(wrapper.text()).not.toContain('not the server you entered');
  });
});
