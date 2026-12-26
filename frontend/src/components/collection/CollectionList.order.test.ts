import { describe, it, expect, vi, afterEach } from 'vitest';
import { render, fireEvent } from '../../tests/svelte';
import CollectionList from './CollectionList.svelte';

// Four Strixhaven rows: tapping "−" until a row hits 0 must not move it (empty
// packs sort last in their set), or the next tap lands on another pack.
const packs = [
  { id: 1, setName: 'Secrets of Strixhaven', productType: 'Collector Booster', marketPrice: 30, quantity: 1, cardsPerPack: 15 },
  { id: 2, setName: 'Secrets of Strixhaven', productType: 'Play Booster', marketPrice: 5, quantity: 6, cardsPerPack: 14 },
  { id: 3, setName: 'Secrets of Strixhaven', productType: 'Set Booster', marketPrice: 6, quantity: 3, cardsPerPack: 12 },
];
const types = (c: HTMLElement) => Array.from(c.querySelectorAll('.pack-row__type')).map(e => e.textContent?.trim().split(/\s+/)[0]);
const qtys = (c: HTMLElement) => Array.from(c.querySelectorAll('.qty__val')).map(e => Number(e.textContent?.trim()));
const minus = (c: HTMLElement, row: number) => fireEvent.click(c.querySelectorAll('.qty__btn--dec')[row]);

afterEach(() => vi.unstubAllGlobals());

describe('CollectionList keeps its order while tapping', () => {
  it('a row that hits 0 stays put, so the next tap hits the same row', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response('{}', { status: 200 })));
    const { container } = render(CollectionList, { props: { packs: packs.map(p => ({ ...p })) } });
    const before = types(container);
    await minus(container, 0); // Collector Booster: 1 → 0
    await minus(container, 0); // tapped again: still the Collector Booster, stays at 0
    expect(types(container)).toEqual(before);
    expect(qtys(container)).toEqual([0, 6, 3]);
  });

  it('the Qty sort stays put too, and re-sorts on a sort click', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response('{}', { status: 200 })));
    const { container } = render(CollectionList, { props: { packs: packs.map(p => ({ ...p })) } });
    const sortBy = (label: string) => fireEvent.click(Array.from(container.querySelectorAll('button')).find(b => b.textContent?.includes(label))!);
    await sortBy('Qty');
    const sorted = types(container);
    for (let i = 0; i < 4; i++) await minus(container, sorted.indexOf('Play'));
    expect(types(container)).toEqual(sorted); // Play went 6 → 2 without moving
    await sortBy('Qty');
    await sortBy('Qty');
    expect(types(container)).not.toEqual(sorted);
  });
});
