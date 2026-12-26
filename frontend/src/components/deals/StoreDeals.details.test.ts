import { describe, it, expect, vi, afterEach } from 'vitest';
import { render, fireEvent, act, waitFor } from '../../tests/svelte';
import StoreDeals from './StoreDeals.svelte';
import { toast } from '../../lib/toast.svelte';
import type { OffersResponse, StoreOffer } from '../../lib/deals';
import { clearFilters, setShowOver } from '../../lib/filters.svelte';
import { watched } from '../../lib/watches.svelte';

afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals(); clearFilters(); localStorage.clear(); watched.clear(); });

const offer = (id: number, over: Partial<StoreOffer> = {}): StoreOffer => ({
  store: 'Collector Store', url: `https://x/${id}`, mtgstocksId: id, title: `Set ${id} Booster Pack`, price: 40, available: true,
  seenAt: '', setName: `Set ${id}`, productType: 'Booster Pack', releasedAt: '2000-06-05',
  marketPrice: 56, discount: 0.29, isDeal: true, ...over, delivered: over.delivered ?? over.price ?? 40,
});
const resp = (offers: StoreOffer[], over: Partial<OffersResponse> = {}): OffersResponse =>
  ({ offers, stores: ['Card Kingdom', 'CardTrader'], watched: [], dealDiscount: 0.15, ...over });
const text = (el: Element | null | undefined) => el?.textContent?.replace(/\s+/g, ' ').trim() ?? '';
const button = (c: ParentNode, label: string) =>
  Array.from(c.querySelectorAll('button')).find(b => text(b).startsWith(label)) as HTMLButtonElement;

function mount(r: OffersResponse | null, watch: (init?: RequestInit) => unknown = () => ({ ok: true, status: 204, text: async () => '' })) {
  let answer!: (v: unknown) => void;
  const pending = new Promise(res => { answer = res; });
  const fetchMock = vi.fn(async (url: string, init?: RequestInit) => {
    if (url === '/api/store-offers') {
      await pending;
      return r ? { ok: true, status: 200, json: async () => r } : { ok: false, status: 502, text: async () => 'down' };
    }
    return watch(init);
  });
  vi.stubGlobal('fetch', fetchMock);
  const m = render(StoreDeals, { props: { canEdit: true } });
  return { ...m, fetchMock, load: () => act(async () => { answer(null); await pending; await new Promise(res => setTimeout(res, 0)); }) };
}

describe('StoreDeals, details', () => {
  it('shows a spinner while loading, then says which stores are read', async () => {
    const m = mount(resp([offer(1)], { dealDiscount: 0.2 }));
    expect(m.container.querySelector('.deals__sub')).toBeNull();
    expect(text(m.container)).toContain('Loading');
    await m.load();
    expect(text(m.container.querySelector('.deals__sub'))).toContain('Single packs at Card Kingdom, CardTrader (Card Kingdom and CardTrader checked every 2 hours');
    expect(text(m.container.querySelector('.deals__sub'))).toContain('is in stock and 20%+ under market');
    const none = mount(resp([offer(1)], { stores: [] }));
    await none.load();
    expect(text(none.container.querySelector('.deals__sub'))).toContain('Single packs at online stores (');
  });

  it('says so when the listings could not load', async () => {
    const err = vi.spyOn(toast, 'error').mockImplementation(() => 0);
    const m = mount(null);
    await m.load();
    expect(err).toHaveBeenCalledWith("Couldn't load store listings: down");
    expect(m.container.querySelector('table')).toBeNull();
  });

  it('opens on deals when there is one, and marks the view pressed', async () => {
    const m = mount(resp([offer(1), offer(2, { isDeal: false, discount: 0.05 })], { watched: [2] }));
    await m.load();
    const views = () => Array.from(m.container.querySelectorAll('.seg button, .views button')).map(b => [text(b).split(' (')[0], b.getAttribute('aria-pressed')]);
    expect(views().find(v => v[1] === 'true')?.[0]).toMatch(/^Deals/);
    await act(() => fireEvent.click(button(m.container, 'In stock')));
    expect(views().filter(v => v[1] === 'true').map(v => v[0])).toEqual([expect.stringMatching(/^In stock/)]);
    await act(() => fireEvent.click(button(m.container, 'All')));
    expect(views().filter(v => v[1] === 'true').map(v => v[0])).toEqual([expect.stringMatching(/^All/)]);
    // The watched pack from the server starts ticked.
    expect((m.container.querySelectorAll('tbody .watch input')[1] as HTMLInputElement).checked).toBe(true);
  });

  it('words the empty table by view', async () => {
    const m = mount(resp([offer(1, { isDeal: true, price: 90 })]));
    await m.load();
    await act(() => fireEvent.input(document.body, {})); // no-op: keeps act happy
    const { setMaxPrice } = await import('../../lib/filters.svelte');
    await act(() => setMaxPrice(10));
    expect(text(m.container.querySelector('.note'))).toBe('No deals right now with these filters. Watch a pack to get an alert when a deal shows up.');
    await act(() => fireEvent.click(button(m.container, 'All')));
    expect(text(m.container.querySelector('.note'))).toMatch(/^Nothing matches with these filters\./);
  });

  it('fills a row: name, release year, stock, price, market and discount', async () => {
    const m = mount(resp([
      offer(1, { title: 'Magic the Gathering: Prophecy Booster · English · ships from US', setName: 'Prophecy', seenAt: new Date().toISOString(), discount: 0.29 }),
      offer(2, { available: false, isDeal: false, discount: 0, price: 56 }),
    ]));
    await m.load();
    await act(() => fireEvent.click(button(m.container, 'All')));
    const rows = Array.from(m.container.querySelectorAll('tbody > tr'));
    const cells = (tr: Element) => Array.from(tr.querySelectorAll(':scope > td')).map(text);
    expect(cells(rows[0]).slice(0, 5)).toEqual([
      "Prophecy Booster priced as MTGStocks' Prophecy Booster Pack · 2000",
      'Collector Store In stock · checked 0 min ago', '$40.00', '$56.00', '29% under',
    ]);
    expect(cells(rows[1]).slice(1, 5)).toEqual(['Collector Store Sold out', '$56.00', '$56.00', 'at market']);
    expect(text(rows[0].querySelector('.sr-only'))).toBe('Watch Prophecy Booster Pack');
  });

  it("lists a pack's other listings on demand", async () => {
    setShowOver(true); // include the listing above market
    const m = mount(resp([
      offer(1), offer(1, { store: 'CardTrader', url: 'b', price: 56, discount: 0, language: 'ja', available: false }),
      offer(1, { store: 'Card Kingdom', url: 'c', price: 60, discount: -0.071 }),
      offer(2), offer(2, { store: 'CardTrader', url: 'd', discount: 0.1 }),
    ]));
    await m.load();
    const more = m.container.querySelectorAll('.more');
    expect(Array.from(more).map(text)).toEqual(['+2 more listings', '+1 more listing']);
    expect(more[0].getAttribute('aria-expanded')).toBe('false');
    await act(() => fireEvent.click(more[0]));
    expect([text(more[0]), more[0].getAttribute('aria-expanded')]).toEqual(['Hide listings', 'true']);
    expect(Array.from(m.container.querySelectorAll('.others li')).map(text)).toEqual([
      'CardTrader Japanese $56.00 · at market · sold out', 'Card Kingdom $60.00 · 7% over',
    ]);
    await act(() => fireEvent.click(more[0]));
    expect(m.container.querySelector('.others')).toBeNull();
  });

  it('shows the first 25 packs, offering the rest only when there are more', async () => {
    const exactly = mount(resp(Array.from({ length: 25 }, (_, i) => offer(i + 1))));
    await exactly.load();
    expect(button(exactly.container, 'Show all')).toBeUndefined();
    const more = mount(resp(Array.from({ length: 26 }, (_, i) => offer(i + 1))));
    await more.load();
    expect(more.container.querySelectorAll('tbody > tr')).toHaveLength(25);
    await act(() => fireEvent.click(button(more.container, 'Show all 26')));
    expect(more.container.querySelectorAll('tbody > tr')).toHaveLength(26);
    // Changing the view goes back to the first page.
    await act(() => fireEvent.click(button(more.container, 'All')));
    expect(more.container.querySelectorAll('tbody > tr')).toHaveLength(25);
  });

  it('watches a pack, saying what will alert, and stays quiet when unwatching', async () => {
    const show = vi.spyOn(toast, 'show');
    const bodies: unknown[] = [];
    const m = mount(resp([offer(1)], { dealDiscount: 0.2 }), init => { bodies.push(JSON.parse(init!.body as string)); return { ok: true, status: 204, text: async () => '' }; });
    await m.load();
    const box = m.container.querySelector('tbody .watch input') as HTMLInputElement;
    await act(() => fireEvent.click(box));
    await waitFor(() => expect(show).toHaveBeenCalledWith("Watching Set 1 Booster Pack: you'll get an alert when a store lists it −20% or more under market", 'success'));
    await act(() => fireEvent.click(box));
    await waitFor(() => expect(bodies).toEqual([{ watch: true, priceAlert: null }, { watch: false, priceAlert: null }]));
    expect(show).toHaveBeenCalledTimes(1);
    expect(m.fetchMock.mock.calls[1][0]).toBe('/api/trends/1/watch');
  });

  it('says why watching failed', async () => {
    const err = vi.spyOn(toast, 'error').mockImplementation(() => 0);
    const m = mount(resp([offer(1)]), () => ({ ok: false, status: 500, text: async () => 'nope' }));
    await m.load();
    const box = m.container.querySelector('tbody .watch input') as HTMLInputElement;
    await act(() => fireEvent.click(box));
    await waitFor(() => expect(err).toHaveBeenCalledWith("Couldn't update the watch: nope"));
    expect(box.checked).toBe(false);
  });

  it("shows Card Kingdom delivered, with what it lists at, and says what's included", async () => {
    const ck = { 'Card Kingdom': { shippingPerOrder: 9.07, packsPerOrder: 3, taxRate: 0.075 } };
    const m = mount(resp([
      offer(2, { store: 'Card Kingdom', price: 6.49, delivered: 10.23, costsIncluded: true, marketPrice: 9.64, discount: 1 - 10.23 / 9.64, isDeal: false, contents: 6.76 }),
      // Listings come best delivered discount first, so Card Kingdom's cheaper
      // listed price ranks under CardTrader's for the same pack.
      offer(1, { store: 'CardTrader', url: 'ct', price: 7.5, discount: 1 - 7.5 / 9.64, marketPrice: 9.64 }),
      offer(1, { store: 'Card Kingdom', url: 'ck', price: 6.49, delivered: 10.23, costsIncluded: true, marketPrice: 9.64, discount: 1 - 10.23 / 9.64, isDeal: false }),
    ], { confirmed: ck }));
    await m.load();
    setShowOver(true);
    await act(() => fireEvent.click(button(m.container, 'All')));
    const row = Array.from(m.container.querySelectorAll('tbody > tr')).find(r => text(r).includes('Set 2'))!;
    const price = row.querySelectorAll(':scope > td')[2];
    expect(text(price)).toBe('$10.23 $6.49 + shipping & tax contents $6.76');
    expect(price.querySelector('.sub')?.getAttribute('title')).toBe('$9.07 shipping per 3 packs + 7.5% sales tax');
    expect(price.querySelector('.contents-note')?.className).toContain('tone--even'); // $10.23 vs $6.76 of cards: over, plain
    expect(text(m.container.querySelector('.deals__sub'))).toContain('Card Kingdom prices include shipping & tax ($9.07 shipping per 3 packs + 7.5% sales tax). Other stores show their listed price, without shipping or tax.');
    await act(() => fireEvent.click(button(m.container, '+1 more listing')));
    expect(Array.from(m.container.querySelectorAll('.others li')).map(text)).toEqual(['Card Kingdom $10.23 delivered · 6% over']);
  });

  it('says only that listed prices are without shipping when no store is confirmed', async () => {
    const m = mount(resp([offer(1, { store: 'Odd Store', price: 7, delivered: 9, costsIncluded: true })]));
    await m.load();
    setShowOver(true);
    await act(() => fireEvent.click(button(m.container, 'All')));
    expect(text(m.container.querySelector('.deals__sub'))).toMatch(/pack's market price\. Other stores show their listed price, without shipping or tax\.$/);
    const sub = m.container.querySelector('tbody > tr')!.querySelectorAll(':scope > td')[2].querySelector('.sub')!;
    expect([text(sub), sub.hasAttribute('title')]).toEqual(['$7.00 + shipping & tax', false]);
  });

  it('shows a box with its price per pack', async () => {
    const m = mount(resp([offer(3, { store: 'Card Kingdom', title: 'Set 3 Collector Booster Box', productType: 'Collector Booster Box',
      price: 300, delivered: 332.25, costsIncluded: true, packsPerBox: 12, marketPrice: 400, discount: 1 - 332.25 / 400, isDeal: true })]));
    await m.load();
    const price = m.container.querySelector('tbody > tr')!.querySelectorAll(':scope > td')[2];
    expect(Array.from(price.querySelectorAll('.sub')).map(text)).toEqual(['$27.69/pack · box of 12', '$300.00 + shipping & tax']);
    expect(text(m.container.querySelector('.deals__sub'))).toContain("and Card Kingdom's booster boxes");
  });
});
