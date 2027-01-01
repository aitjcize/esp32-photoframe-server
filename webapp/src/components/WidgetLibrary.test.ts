import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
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
import WidgetLibrary from './WidgetLibrary.vue';

const clock = {
  id: 'ann/clock',
  name: 'Clock',
  description: 'The time',
  version: '1.0.0',
  sizes: ['card'],
  settings: [],
};
const origin = { from: 'github', repo: 'Ann/clock', commit: 'aaa' };
const added = {
  ...clock,
  origin,
  reads: ['The weather at a place you pick'],
  pages: ['Morning'],
};

let backend: ReturnType<typeof fakeBackend>;
let wrapper: ReturnType<typeof mountWithVuetify>;
const confirm = vi.fn(async () => true);

const open = async (widgets: object[] = [], broken: object[] = []) => {
  backend.routes['GET widgets/installed'] = { data: { widgets, broken } };
  wrapper = mountWithVuetify(WidgetLibrary, {
    props: {
      widgets: [
        { ...clock, id: 'core/photo', name: 'Photo' },
        { ...clock, id: 'core/date', name: 'Date' },
      ],
      confirm,
    },
  } as any);
  (wrapper.vm as any).open();
  await flushPromises();
};
const menu = async (title: string) => {
  await click(
    document.querySelector<HTMLElement>('[aria-label="More for Clock"]')!
  );
  await flushPromises();
  const item = Array.from(
    document.querySelectorAll<HTMLElement>('.v-menu .v-list-item')
  ).find((i) => i.textContent?.trim() === title)!;
  await click(item);
  await flushPromises();
};

beforeEach(() => {
  backend = fakeBackend({
    'POST widgets/look': {
      data: {
        widget: { ...clock, version: '1.1.0' },
        reads: ['A to-do list in Home Assistant that you pick'],
        origin: { ...origin, commit: 'bbb' },
      },
    },
    'POST widgets/install': { data: { ...added, version: '1.1.0' } },
  });
});
afterEach(() => {
  wrapper?.unmount();
  backend.restore();
  confirm.mockClear();
});

describe('WidgetLibrary', () => {
  it('shows a widget on GitHub before installing that very one', async () => {
    await open();
    await typeInto(
      inputByLabel('Address of a widget on GitHub'),
      ' https://github.com/Ann/clock '
    );
    await click(findButton('Look'));
    await flushPromises();
    expect(backend.calls('POST widgets/look')[0]!.body).toEqual({
      url: 'https://github.com/Ann/clock',
      draw: false,
    });
    expect(bodyText()).toContain('ann/clock (From GitHub, not reviewed)');
    expect(bodyText()).toContain('A to-do list in Home Assistant');
    expect(backend.calls('POST widgets/install')).toHaveLength(0);

    await click(findButton('Install'));
    await flushPromises();
    expect(backend.calls('POST widgets/install')[0]!.body).toEqual({
      url: 'https://github.com/Ann/clock',
      commit: 'bbb',
      replace: false,
    });
    // Once on opening
    expect(wrapper.emitted('changed')).toHaveLength(2);
    expect(document.querySelector('.looked')).toBeNull();
  });

  it('says what an update gets to see besides', async () => {
    await open([added]);
    expect(bodyText()).toContain('On Morning');
    backend.routes['GET widgets/ann/clock/update'] = {
      data: { commit: 'bbb', newer: true },
    };
    backend.routes['POST widgets/look'] = {
      data: {
        widget: { ...clock, version: '1.1.0' },
        reads: [...added.reads, 'The events of a calendar you pick'],
        origin: { ...origin, commit: 'bbb' },
        installed: added,
      },
    };
    await menu('Look for an update');
    expect(backend.calls('POST widgets/look')[0]!.body.commit).toBe('bbb');
    const looked = document.querySelector('.looked')!;
    expect(
      Array.from(looked.querySelectorAll('li')).map((li) =>
        li.textContent!.includes('new in this version')
      )
    ).toEqual([false, true]);
    await click(findButton('Replace version 1.0.0'));
    await flushPromises();
    expect(backend.calls('POST widgets/install')[0]!.body.replace).toBe(true);
  });

  it('leaves one that is up to date', async () => {
    await open([added]);
    backend.routes['GET widgets/ann/clock/update'] = {
      data: { commit: 'aaa', newer: false },
    };
    await menu('Look for an update');
    expect(backend.calls('POST widgets/look')).toHaveLength(0);
  });

  it('takes a zip, and tells each mistake in it', async () => {
    await open();
    backend.routes['POST widgets/look'] = {
      status: 400,
      data: { error: 'widget.yaml: no name\nsample.json: missing' },
    };
    const input = document.querySelector<HTMLInputElement>('input[type=file]')!;
    const file = new File(['x'], 'clock.zip');
    Object.defineProperty(input, 'files', { value: [file] });
    input.dispatchEvent(new Event('change'));
    await flushPromises();
    const sent: FormData = backend.calls('POST widgets/look')[0]!.body;
    expect((sent.get('file') as File).name).toBe('clock.zip');
    expect(document.querySelector('.problem')!.textContent).toBe(
      'widget.yaml: no name\nsample.json: missing'
    );
    expect(document.querySelector('.looked')).toBeNull();
  });

  it('offers to replace one that is broken', async () => {
    await open([], [{ id: 'ann/clock', error: 'sample.json: missing' }]);
    expect(wrapper.emitted('changed')).toHaveLength(1);
    backend.routes['POST widgets/look'] = {
      data: { widget: clock, reads: [], origin, broken: true },
    };
    backend.routes['POST widgets/install'] = { data: added };
    await typeInto(
      inputByLabel('Address of a widget on GitHub'),
      'github.com/Ann/clock'
    );
    await click(findButton('Look'));
    await flushPromises();
    await click(findButton('Replace the broken one'));
    await flushPromises();
    const sent = backend.calls('POST widgets/install')[0]!.body;
    expect(
      sent instanceof FormData ? sent.get('replace') : sent.replace
    ).toBeTruthy();
  });

  it('copies a widget under a name of its own', async () => {
    await open([added]);
    backend.routes['POST widgets/ann/clock/copy'] = {
      data: { ...added, id: 'local/my-clock' },
    };
    await menu('Copy to change it');
    expect(inputByLabel('Name of the copy').value).toBe('My Clock');
    await click(findButton('Make a copy'));
    await flushPromises();
    expect(backend.calls('POST widgets/ann/clock/copy')[0]!.body).toEqual({
      id: 'my-clock',
      name: 'My Clock',
    });
  });

  it('asks before it removes one, and says why it stays', async () => {
    await open([added], [{ id: 'local/bad', error: 'sample.json: missing' }]);
    expect(bodyText()).toContain('sample.json: missing');
    backend.routes['DELETE widgets/ann/clock'] = {
      status: 409,
      data: { error: 'It is on Morning. Take it off there first' },
    };
    confirm.mockResolvedValueOnce(false);
    await menu('Remove');
    expect(backend.calls('DELETE widgets/ann/clock')).toHaveLength(0);
    await menu('Remove');
    expect(document.querySelector('.problem')!.textContent).toContain(
      'Take it off there first'
    );
  });
});
