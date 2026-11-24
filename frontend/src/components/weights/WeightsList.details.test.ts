import { describe, it, expect, vi, afterEach } from 'vitest';
import { render, fireEvent, act, waitFor } from '../../tests/svelte';
import WeightsList from './WeightsList.svelte';
import { toast } from '../../lib/toast.svelte';

afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals(); vi.useRealTimers(); });

const packs = [
  { id: 1, setName: 'Alpha', productType: 'Draft Booster', marketPrice: 10, quantity: 2, cardsPerPack: 15 },
  { id: 2, setName: 'Beta', productType: 'Set Booster', marketPrice: 5, quantity: 3, cardsPerPack: 15 },
  { id: 3, setName: 'Alpha', productType: 'Collector Booster', marketPrice: 20, quantity: 2, cardsPerPack: 15 },
];
const none = { priceFloor: 0, priceCap: 0, quantityCap: 0, packWeights: {} as Record<string, number> };
const text = (el: Element | null | undefined) => el?.textContent?.replace(/\s+/g, ' ').trim() ?? '';

function mount(settings = none, fetchImpl: (url: string, init?: RequestInit) => unknown = () => ({ ok: true, status: 204, text: async () => '' })) {
  const fetchMock = vi.fn(async (url: string, init?: RequestInit) => fetchImpl(url, init));
  vi.stubGlobal('fetch', fetchMock);
  const r = render(WeightsList, { props: { packs, settings } });
  const c = r.container;
  return {
    ...r, fetchMock,
    floor: c.querySelector('#price-floor') as HTMLInputElement,
    cap: c.querySelector('#price-cap') as HTMLInputElement,
    qty: c.querySelector('#qty-cap') as HTMLInputElement,
    save: c.querySelector('.btn-save') as HTMLButtonElement,
    sorts: () => Array.from(c.querySelectorAll('.sort-btn')).map(text),
    types: () => Array.from(c.querySelectorAll('.pack-row__type')).map(text),
    odds: () => Array.from(c.querySelectorAll('.odds__label')).map(text),
    sets: () => Array.from(c.querySelectorAll('.set-group__name')).map(text),
  };
}
const sortBtn = (c: HTMLElement, label: string) => Array.from(c.querySelectorAll('.sort-btn')).find(b => text(b).startsWith(label))!;

describe('WeightsList, details', () => {
  it('starts from the saved limits, leaving unset ones empty', () => {
    const m = mount({ priceFloor: 3, priceCap: 20, quantityCap: 5, packWeights: {} });
    expect([m.floor.value, m.cap.value, m.qty.value]).toEqual(['3', '20', '5']);
    const unset = mount({ priceFloor: -1, priceCap: 0, quantityCap: -2, packWeights: {} });
    expect([unset.floor.value, unset.cap.value, unset.qty.value]).toEqual(['', '', '']);
  });

  it('groups packs by set, A–Z then Z–A, and sorts by price and odds both ways', async () => {
    const m = mount();
    expect(m.sorts()).toEqual(['Set ↑', 'Price', 'Odds']);
    expect(m.sets()).toEqual(['Alpha', 'Beta']);
    expect(m.types()).toEqual(['Draft Booster', 'Collector Booster', 'Set Booster']);
    await act(() => fireEvent.click(sortBtn(m.container, 'Set')));
    expect([m.sorts()[0], m.sets()]).toEqual(['Set ↓', ['Beta', 'Alpha']]);
    await act(() => fireEvent.click(sortBtn(m.container, 'Price')));
    expect([m.sorts(), m.types()]).toEqual([['Set', 'Price ↓', 'Odds'], ['Collector Booster', 'Draft Booster', 'Set Booster']]);
    await act(() => fireEvent.click(sortBtn(m.container, 'Price')));
    expect([m.sorts()[1], m.types()]).toEqual(['Price ↑', ['Set Booster', 'Draft Booster', 'Collector Booster']]);
    // Odds: Beta 3/$5 = 0.6, Alpha draft 2/$10 = 0.2, collector 2/$20 = 0.1 (of 0.9).
    await act(() => fireEvent.click(sortBtn(m.container, 'Odds')));
    expect([m.sorts()[2], m.types(), m.odds()]).toEqual(['Odds ↓', ['Set Booster', 'Draft Booster', 'Collector Booster'], ['66.7%', '22.2%', '11.1%']]);
    await act(() => fireEvent.click(sortBtn(m.container, 'Set')));
    expect(m.sorts()[0]).toBe('Set ↑');
  });

  it('treats typed limits as positive numbers and whole packs, recomputing the odds', async () => {
    const m = mount();
    await act(() => fireEvent.input(m.cap, { target: { value: '5' } })); // all $5 now: by quantity
    await act(() => fireEvent.click(sortBtn(m.container, 'Odds')));
    expect(m.odds()).toEqual(['42.9%', '28.6%', '28.6%']);
    await act(() => fireEvent.input(m.qty, { target: { value: '2.7' } })); // 2 packs at most
    expect(m.odds()).toEqual(['33.3%', '33.3%', '33.3%']);
    await act(() => fireEvent.input(m.floor, { target: { value: '-4' } })); // ignored: no floor
    expect(m.odds()).toEqual(['33.3%', '33.3%', '33.3%']);
    await act(() => fireEvent.input(m.floor, { target: { value: '6' } })); // everything now $6 ($5 cap): no change
    expect(m.odds()).toEqual(['33.3%', '33.3%', '33.3%']);
  });

  it('saves the limits and every boost, saying so', async () => {
    const show = vi.spyOn(toast, 'show');
    let answer!: (v: unknown) => void;
    const m = mount(none, () => new Promise(r => { answer = r; }));
    await act(() => fireEvent.input(m.floor, { target: { value: '4' } }));
    await act(() => fireEvent.click(m.save));
    expect(m.save.disabled).toBe(true);
    const [url, init] = m.fetchMock.mock.calls[0];
    expect([url, init?.method, JSON.parse(init?.body as string)]).toEqual([
      '/api/settings', 'PUT', { priceFloor: 4, priceCap: 0, quantityCap: 0, packWeights: { 1: 0, 2: 0, 3: 0 } },
    ]);
    await act(() => answer({ ok: true, status: 204, text: async () => '' }));
    await waitFor(() => expect(m.save.disabled).toBe(false));
    expect(show).toHaveBeenCalledWith('Settings saved', 'success');
  });

  it('does not claim a failed save worked', async () => {
    const show = vi.spyOn(toast, 'show');
    vi.spyOn(toast, 'error').mockImplementation(() => 0);
    const m = mount(none, () => ({ ok: false, status: 500, text: async () => 'nope' }));
    await act(() => fireEvent.click(m.save));
    await waitFor(() => expect(m.save.disabled).toBe(false));
    expect(show).not.toHaveBeenCalled();
  });

  it('saves a boost at once, quietly, and keeps the odds order still while adjusting', async () => {
    vi.useFakeTimers();
    const show = vi.spyOn(toast, 'show');
    const m = mount();
    await act(() => fireEvent.click(sortBtn(m.container, 'Odds')));
    expect(m.types()).toEqual(['Set Booster', 'Draft Booster', 'Collector Booster']);
    const plus = () => m.container.querySelectorAll('.weight-btn')[5] as HTMLButtonElement; // collector's +
    for (let i = 0; i < 30; i++) await act(() => fireEvent.click(plus())); // +3.0: 0.4 of 1.2
    expect(m.types()).toEqual(['Set Booster', 'Draft Booster', 'Collector Booster']); // frozen
    const last = m.fetchMock.mock.calls.at(-1)!;
    expect(JSON.parse(last[1]?.body as string).packWeights).toEqual({ 1: 0, 2: 0, 3: 3 });
    expect(show).not.toHaveBeenCalled();
    await act(() => vi.advanceTimersByTime(500));
    expect(m.types()).toEqual(['Set Booster', 'Collector Booster', 'Draft Booster']);
  });

  it('only freezes the order when sorting by odds', async () => {
    const m = mount();
    await act(() => fireEvent.click(sortBtn(m.container, 'Price')));
    await act(() => fireEvent.click(m.container.querySelectorAll('.weight-btn')[1] as HTMLButtonElement));
    expect(m.types()).toEqual(['Collector Booster', 'Draft Booster', 'Set Booster']);
  });
});
