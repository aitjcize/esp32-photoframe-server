import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { beforeEach, expect, it, vi } from 'vitest';
import { usePagesStore } from '../stores/pages';
import AddWidgets from './AddWidgets.vue';

const page = {
  id: 4,
  name: 'Photo with info overlay',
  layout: 'photo_overlay',
  items: [{ id: 'd', zone: 'start', widget: 'core/date', settings: {} }],
};
let arrive: (p: typeof page) => void;
const open = () => {
  const store = usePagesStore();
  const ask = vi
    .spyOn(store, 'onPhoto')
    .mockImplementation(() => new Promise((done) => (arrive = done)) as any);
  const wrapper = mount(AddWidgets, {
    props: { setups: {}, data: {}, of: { id: 'first' } },
    global: { stubs: { VBtn: { template: '<button><slot /></button>' } } },
  });
  return { wrapper, ask };
};
beforeEach(() => setActivePinia(createPinia()));

it('asks for the page once, however often it is pressed', async () => {
  const { wrapper, ask } = open();
  await wrapper.find('button').trigger('click');
  await wrapper.find('button').trigger('click');
  expect(ask).toHaveBeenCalledTimes(1);
  arrive(page);
  await flushPromises();
  expect(wrapper.emitted('use')).toEqual([[4, {}]]);
});

it('leaves alone what is shown by the time the page is there', async () => {
  const { wrapper } = open();
  await wrapper.find('button').trigger('click');
  wrapper.unmount();
  arrive(page);
  await flushPromises();
  expect(wrapper.emitted('use')).toBeUndefined();
});

it('leaves alone another schedule opened in the same dialog', async () => {
  const { wrapper } = open();
  await wrapper.find('button').trigger('click');
  await wrapper.setProps({ of: { id: 'second' } });
  arrive(page);
  await flushPromises();
  expect(wrapper.emitted('use')).toBeUndefined();
});
