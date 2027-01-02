import { mount } from '@vue/test-utils';
import { expect, it } from 'vitest';
import HtmlField from './HtmlField.vue';

const html = '<p>\n<widget type="core/date"></widget>\n\n</p>';
const field = (problem = '', modelValue = html) =>
  mount(HtmlField, { props: { modelValue, problem }, attachTo: document.body });
const numbers = (w: ReturnType<typeof field>) =>
  w.find('pre').text().split(/\s+/);

it('numbers the lines', async () => {
  const w = field();
  expect(numbers(w)).toEqual(['1', '2', '3', '4']);
  expect(w.find('.band').exists()).toBe(false);
  await w.setProps({ modelValue: `${html}\n` });
  expect(numbers(w)).toEqual(['1', '2', '3', '4', '5']);
});

it('marks the line that is wrong, and leads there', async () => {
  const w = field('Line 2: there is no widget core/date');
  expect(numbers(w)).toEqual(['1', '2', '3', '4']);
  expect(w.find('pre b').text()).toBe('2');
  expect(w.find<HTMLElement>('.band').element.style.top).toBe('32px');
  const area = w.find('textarea');
  expect(area.attributes('aria-invalid')).toBe('true');

  area.element.scrollTop = 15;
  await area.trigger('scroll');
  expect(w.find<HTMLElement>('.band').element.style.top).toBe('17px');
  expect(w.find('pre').attributes('style')).toContain('translateY(-15px)');

  await w.find('.problem').trigger('click');
  const { selectionStart, selectionEnd } = area.element;
  expect(html.slice(selectionStart, selectionEnd)).toBe(html.split('\n')[1]);
});

it('marks none for what is wrong elsewhere, or in a line that is gone', () => {
  for (const problem of ['the HTML is larger than 64 KB', 'Line 5: no']) {
    const w = field(problem);
    expect(w.find('.band').exists(), problem).toBe(false);
    expect(w.find('.problem').exists(), problem).toBe(false);
  }
});
