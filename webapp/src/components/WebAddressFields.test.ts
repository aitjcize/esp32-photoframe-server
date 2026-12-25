import { mount } from '@vue/test-utils';
import { describe, expect, it } from 'vitest';
import { createVuetify } from 'vuetify';
import WebAddressFields from './WebAddressFields.vue';

const textFor = (modelValue: string) =>
  mount(WebAddressFields, {
    props: { modelValue },
    global: { plugins: [createVuetify()] },
  }).text();

describe('WebAddressFields', () => {
  it('says how to fill it in while it is empty', () => {
    for (const text of ['', ' \n', 'https://a/1.jpg']) {
      expect(textFor(text)).toContain('One on each line');
      expect(textFor(text)).not.toContain('Enter the address');
    }
  });

  it('says what is wrong with what was entered', () => {
    expect(textFor('a/1.jpg')).toContain('Each line must be');
  });
});
