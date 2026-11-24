import { describe, it, expect, vi } from 'vitest';
import { render } from '../../tests/svelte';
import PackRow from './PackRow.svelte';

const pack = { id: 1, productType: 'Draft Booster', marketPrice: 5.00, quantity: 3, cardsPerPack: 15 };

describe('PackRow', () => {
  it('renders productType', () => {
    const { container } = render(PackRow, {
      props: { pack, odds: 25.5, multiplier: 1.0, onMultChange: vi.fn() },
    });
    expect(container.querySelector('.pack-row__type')?.textContent).toBe('Draft Booster');
  });

  it('shows odds percentage', () => {
    const { container } = render(PackRow, {
      props: { pack, odds: 25.5, multiplier: 1.0, onMultChange: vi.fn() },
    });
    expect(container.querySelector('.odds__label')?.textContent).toBe('25.5%');
  });

  it('shows +1.0 for positive multiplier', () => {
    const { container } = render(PackRow, {
      props: { pack, odds: 25.5, multiplier: 1.0, onMultChange: vi.fn() },
    });
    expect(container.querySelector('.weight-val')?.textContent).toBe('+1.0');
  });

  it('shows -0.5 for negative multiplier', () => {
    const { container } = render(PackRow, {
      props: { pack, odds: 25.5, multiplier: -0.5, onMultChange: vi.fn() },
    });
    expect(container.querySelector('.weight-val')?.textContent).toBe('-0.5');
  });

  it('shows quantity', () => {
    const { container } = render(PackRow, {
      props: { pack, odds: 25.5, multiplier: 0, onMultChange: vi.fn() },
    });
    expect(container.querySelector('.pack-row__qty')?.textContent).toBe('3 slots');
  });

  it('shows effective slots with * for non-standard cardsPerPack', () => {
    const nonStandard = { ...pack, quantity: 7, cardsPerPack: 5 };
    const { container } = render(PackRow, {
      props: { pack: nonStandard, odds: 25.5, multiplier: 0, onMultChange: vi.fn() },
    });
    expect(container.querySelector('.pack-row__qty')?.textContent).toBe('2* slots');
  });
});

describe('PackRow, details', () => {
  const row = (over: Record<string, unknown> = {}, props: Record<string, unknown> = {}) =>
    render(PackRow, { props: { pack: { ...pack, ...over }, odds: 12.345, multiplier: 0, onMultChange: vi.fn(), ...props } });

  it('shows no boost as 0.0, unsigned', () => {
    const v = row().container.querySelector('.weight-val')!;
    expect([v.textContent?.trim(), v.classList.contains('pos'), v.classList.contains('neg')]).toEqual(['0.0', false, false]);
  });

  it('marks 8-card packs as small, not 9-card ones', () => {
    const eight = row({ cardsPerPack: 8, quantity: 5 }).container.querySelector('.pack-row__qty')!;
    expect([eight.textContent, eight.getAttribute('title')]).toEqual(['2* slots', '8 cards/pack, 2x per slot']);
    const nine = row({ cardsPerPack: 9, quantity: 5 }).container.querySelector('.pack-row__qty')!;
    expect([nine.textContent, nine.getAttribute('title')]).toEqual(['5 slots', null]);
  });

  it('shows the price or a dash, and the odds bar to a tenth', () => {
    const { container } = row();
    expect(container.querySelector('.pack-row__price')?.textContent?.trim()).toBe('$5.00');
    expect((container.querySelector('.odds__fill') as HTMLElement).style.width).toBe('12.3%');
    expect(row({ marketPrice: null }).container.querySelector('.pack-row__price')?.textContent?.trim()).toBe('—');
  });

  it('steps the boost down and up by 0.1, without float noise', async () => {
    const { fireEvent } = await import('../../tests/svelte');
    const onMultChange = vi.fn();
    const { container } = row({}, { multiplier: 0.3, onMultChange });
    const [minus, plus] = container.querySelectorAll('.weight-btn');
    await fireEvent.click(minus);
    await fireEvent.click(plus);
    expect(onMultChange.mock.calls).toEqual([['1', 0.2], ['1', 0.4]]);
  });
});
