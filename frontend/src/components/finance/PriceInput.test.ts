import { describe, it, expect } from 'vitest';
import { render, fireEvent, act } from '../../tests/svelte';
import PriceInput from './PriceInput.svelte';

const button = (c: HTMLElement, text: string) => Array.from(c.querySelectorAll('button')).find(b => b.textContent === text)!;
const state = (c: HTMLElement) => {
  const input = c.querySelector('input')!;
  return {
    total: button(c, 'Total').getAttribute('aria-pressed'),
    each: button(c, 'Each').getAttribute('aria-pressed'),
    placeholder: input.placeholder,
    label: input.getAttribute('aria-label'),
    other: c.querySelector('.price__other')?.textContent,
  };
};

describe('PriceInput', () => {
  it('starts as a total labelled "Paid", and says what that is per pack', () => {
    const { container } = render(PriceInput, { props: { value: 132.18, quantity: 30 } });
    expect(container.querySelector('.price__label')?.textContent).toBe('Paid');
    expect(state(container)).toEqual({ total: 'true', each: 'false', placeholder: '$ total', label: 'Paid, total', other: '= $4.41 each' });
  });

  it('switches to a per-pack price and back, under its own label', async () => {
    const { container } = render(PriceInput, { props: { value: 4.5, quantity: 2, label: 'Sold for' } });
    await act(() => fireEvent.click(button(container, 'Each')));
    expect(state(container)).toEqual({ total: 'false', each: 'true', placeholder: '$ per pack', label: 'Sold for, per pack', other: '= $9.00 total' });
    await act(() => fireEvent.click(button(container, 'Total')));
    expect(state(container)).toMatchObject({ total: 'true', each: 'false', placeholder: '$ total', label: 'Sold for, total' });
  });

  it('shows a one-pack per-pack price as its total, and nothing without a price or packs', () => {
    expect(state(render(PriceInput, { props: { value: 5, mode: 'each', quantity: 1 } }).container).other).toBe('= $5.00 total');
    expect(state(render(PriceInput, { props: { value: 5, mode: 'total', quantity: 1 } }).container).other).toBe('');
    expect(state(render(PriceInput, { props: { value: 5, mode: 'each', quantity: 0 } }).container).other).toBe('');
    expect(state(render(PriceInput, { props: { value: null, mode: 'each', quantity: 3 } }).container).other).toBe('');
  });
});
