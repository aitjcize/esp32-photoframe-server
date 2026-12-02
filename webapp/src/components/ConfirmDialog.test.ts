import { describe, it, expect, afterEach } from 'vitest';
import ConfirmDialog from './ConfirmDialog.vue';
import {
  bodyText,
  click,
  findButton,
  flushPromises,
  mountWithVuetify,
} from '../test/helpers';

let wrapper: ReturnType<typeof mountWithVuetify>;
afterEach(() => wrapper?.unmount());

describe('ConfirmDialog', () => {
  it('open resolves true on Confirm and shows the message and title', async () => {
    wrapper = mountWithVuetify(ConfirmDialog);
    const answer = (wrapper.vm as any).open('Delete it?', 'Really');
    await flushPromises();
    expect(bodyText()).toContain('Delete it?');
    expect(bodyText()).toContain('Really');
    await click(findButton('Confirm'));
    await expect(answer).resolves.toBe(true);
  });

  it('open resolves false on Cancel', async () => {
    wrapper = mountWithVuetify(ConfirmDialog);
    const answer = (wrapper.vm as any).open('Delete it?');
    await flushPromises();
    expect(bodyText()).toContain('Confirm Action');
    await click(findButton('Cancel'));
    await expect(answer).resolves.toBe(false);
  });

  it('inform offers only OK and resolves once acknowledged', async () => {
    wrapper = mountWithVuetify(ConfirmDialog);
    let done = false;
    const notice = (wrapper.vm as any)
      .inform('It is in use.')
      .then(() => (done = true));
    await flushPromises();
    expect(bodyText()).toContain('Notice');
    expect(() => findButton('Cancel')).toThrow();
    expect(done).toBe(false);
    await click(findButton('OK'));
    await notice;
    expect(done).toBe(true);
  });
});
