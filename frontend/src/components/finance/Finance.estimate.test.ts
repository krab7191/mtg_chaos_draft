import { describe, it, expect } from 'vitest';
import { render } from '../../tests/svelte';
import Finance from './Finance.svelte';
import { ESTIMATE_NOTE } from '../../lib/deals';
import type { Purchase } from '../../lib/purchases';

// Two French Ixalan packs bought for $9.63; no French product on MTGStocks, so
// the market price ($8.09) is estimated from the English pack's.
const packs = [
  { id: 1, setName: 'Ixalan', productType: 'Booster Pack', quantity: 2, marketPrice: 8.09, priceEstimated: true, language: 'fr' },
  { id: 2, setName: 'Bloomburrow', productType: 'Play Booster', quantity: 1, marketPrice: 5 },
];
const french: Purchase = {
  id: 10, packId: 1, setName: 'Ixalan', productType: 'Booster Pack', language: 'fr', quantity: 2,
  totalPrice: 9.63, fees: 0, unitPrice: 4.815, currentPrice: 8.09, currentEstimated: true, purchasedOn: '2023-03-15',
};
const english: Purchase = {
  id: 11, packId: 2, setName: 'Bloomburrow', productType: 'Play Booster', quantity: 1,
  totalPrice: 4, fees: 0, unitPrice: 4, currentPrice: 5, purchasedOn: '2026-10-01',
};

const text = (el: Element | null | undefined) => el?.textContent?.replace(/\s+/g, ' ').trim() ?? '';
const holding = (c: HTMLElement, name: string) =>
  Array.from(c.querySelectorAll('.holdings tbody tr')).find(tr => text(tr.querySelector('.holdings__name')).startsWith(name))!;
const buyRow = (c: HTMLElement, name: string) =>
  Array.from(c.querySelectorAll('.log__item')).find(li => text(li.querySelector('.log__name')).startsWith(name))!;

describe('Finance with estimated prices', () => {
  it('marks estimated market prices and values with an asterisk', () => {
    const { container } = render(Finance, { props: { purchases: [french, english], disposals: [], packs } });
    const fr = holding(container, 'Ixalan');
    expect(text(fr.querySelector('[data-label="Market"]'))).toBe('$8.09*');
    expect(text(fr.querySelector('[data-label="Value"]'))).toBe('$16.18*');
    expect(fr.querySelector('.est')?.getAttribute('title')).toBe(ESTIMATE_NOTE);
    const en = holding(container, 'Bloomburrow');
    expect(text(en.querySelector('[data-label="Market"]'))).toBe('$5.00');
    expect(en.querySelector('.est')).toBeNull();
  });

  it('gives no under-market verdict against an estimate', () => {
    const { container } = render(Finance, { props: { purchases: [french, english], disposals: [], packs } });
    const fr = buyRow(container, 'Ixalan');
    expect(text(fr.querySelector('.log__nums span:last-child'))).toBe('market $8.09*');
    expect(fr.querySelector('.log__nums span:last-child')?.getAttribute('title')).toBe(ESTIMATE_NOTE);
    const en = buyRow(container, 'Bloomburrow');
    expect(text(en.querySelector('.log__nums span:last-child'))).toMatch(/^market \$5\.00 \S+/);
  });

  it('uses the purchase flag once the pack has left stock', () => {
    const gone = packs.map(p => (p.id === 1 ? { ...p, quantity: 0, marketPrice: null, priceEstimated: false } : p));
    const { container } = render(Finance, { props: { purchases: [french], disposals: [], packs: gone } });
    expect(text(holding(container, 'Ixalan').querySelector('[data-label="Market"]'))).toBe('$8.09*');
  });
});
