import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  bodyText,
  click,
  findButton,
  flushPromises,
  inputByLabel,
  mountWithVuetify,
} from '../test/helpers';
import { VAutocomplete } from 'vuetify/components';
import WeatherPlace from './WeatherPlace.vue';

const { findPlaces } = vi.hoisted(() => ({ findPlaces: vi.fn() }));
vi.mock('../api', () => ({ findPlaces }));

const taipei = {
  name: 'Taipei',
  region: 'Taipei City',
  country: 'Taiwan',
  lat: 25.05,
  lon: 121.53,
};

let wrapper: ReturnType<typeof mountWithVuetify>;
const at = () => {
  const { latitude, longitude } = wrapper.props() as any;
  return [latitude, longitude];
};
function mountPlace(
  latitude: number | null,
  longitude: number | null,
  name?: string
) {
  wrapper = mountWithVuetify(WeatherPlace, {
    props: {
      latitude,
      longitude,
      name,
      'onUpdate:name': (v: any) => wrapper.setProps({ name: v }),
      'onUpdate:latitude': (v: any) => wrapper.setProps({ latitude: v }),
      'onUpdate:longitude': (v: any) => wrapper.setProps({ longitude: v }),
    },
  });
}
// The menu itself opens in e2e/devices.spec.ts
const field = () => wrapper.findComponent(VAutocomplete);
async function type(text: string) {
  field().vm.$emit('update:search', text);
  await flushPromises();
}
async function choose(index: number) {
  const item = field().props('items')![index];
  field().vm.$emit('update:search', item.title);
  field().vm.$emit('update:modelValue', item);
  await flushPromises();
}
const wait = async () => {
  await vi.advanceTimersByTimeAsync(500);
  await flushPromises();
};
const offered = () =>
  (field().props('items') ?? []).map((item: any) => item.title);

beforeEach(() => {
  vi.useFakeTimers();
  findPlaces.mockReset().mockResolvedValue([taipei]);
});
afterEach(() => {
  wrapper?.unmount();
  vi.useRealTimers();
});

describe('WeatherPlace', () => {
  it('finds a town by name and takes where it is', async () => {
    mountPlace(null, null);
    await type('Tai');
    await type('Taip');
    await wait();
    expect(findPlaces.mock.calls).toEqual([['Taip']]);
    expect(offered()).toEqual(['Taipei, Taipei City, Taiwan']);
    await choose(0);
    await wait();
    expect(at()).toEqual([25.05, 121.53]);
    expect((wrapper.props() as any).name).toBe('Taipei');
    expect(field().props('modelValue').title).toBe(
      'Taipei, Taipei City, Taiwan'
    );
    expect(findPlaces).toHaveBeenCalledTimes(1);
  });

  it('no longer names a town once its coordinates were typed', async () => {
    mountPlace(null, null);
    await type('Taip');
    await wait();
    await choose(0);
    await wrapper.setProps({ name: '' });
    expect(field().props('modelValue').title).toBe('25.05, 121.53');
  });

  it('keeps a town on the equator from being none', async () => {
    findPlaces.mockResolvedValue([{ ...taipei, lat: 0 }]);
    mountPlace(null, null);
    await type('Quito');
    await wait();
    await choose(0);
    expect(at()).toEqual([0.0001, 121.53]);
  });

  it('shows where the saved place is, without looking for it', async () => {
    mountPlace(25.0478, 121.5319);
    await wait();
    expect(field().props('modelValue').title).toBe('25.05, 121.53');
    await wrapper.setProps({ name: 'Taipei' });
    expect(field().props('modelValue').title).toBe('Taipei');
    expect(findPlaces).not.toHaveBeenCalled();
  });

  it('says when there is none, or why it could not look', async () => {
    findPlaces.mockResolvedValue([]);
    mountPlace(null, null);
    await type('Xyzzy');
    await wait();
    expect(offered()).toEqual([]);
    expect(field().props('hideNoData')).toBe(false);
    findPlaces.mockRejectedValue({
      response: { data: { error: 'could not search for places: offline' } },
    });
    await type('Xyzz');
    await wait();
    expect(bodyText()).toContain('could not search for places: offline');
    await type('');
    await wait();
    expect(bodyText()).not.toContain('offline');
    expect(field().props('hideNoData')).toBe(true);
  });

  it('takes coordinates too', async () => {
    mountPlace(25.05, 121.53, 'Taipei');
    await click(findButton('Enter coordinates instead')!);
    const latitude = inputByLabel('Latitude') as HTMLInputElement;
    expect(latitude.value).toBe('25.05');
    latitude.value = '35.7';
    latitude.dispatchEvent(new Event('input'));
    await flushPromises();
    expect(at()).toEqual([35.7, 121.53]);
    expect((wrapper.props() as any).name).toBe('');
  });
});
