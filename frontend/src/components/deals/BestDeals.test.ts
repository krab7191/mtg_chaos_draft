import { describe, it, expect, vi, afterEach } from 'vitest';
import { render, fireEvent, act, waitFor } from '../../tests/svelte';
import BestDeals from './BestDeals.svelte';
import type { BestDealsResponse, Candidate } from '../../lib/bestdeals';
import { clearFilters, setLanguage, setMaxPrice, ALL_LANGUAGES } from '../../lib/filters.svelte';

afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals(); clearFilters(); localStorage.clear(); });

const cand = (id: number, over: Partial<Candidate> = {}): Candidate => ({
  mtgstocksId: id, setName: `Set ${id}`, productType: 'Booster Pack', releasedAt: '2007-01-01', store: 'Card Kingdom',
  url: `https://ck/${id}`, title: 't', language: 'en', price: 10, market: 13 - id / 10, contents: 12, signal: 'stable', expected: 0, expectedFrom: '', ...over,
});

/** Every live-store listing still there, unchanged. */
const echo = (r: BestDealsResponse) => r.candidates.filter(c => c.store === 'CardTrader' || c.store === 'Card Kingdom')
  .map(c => ({ mtgstocksId: c.mtgstocksId, store: c.store, url: c.url, title: c.title, language: c.language, price: c.price }));

/** live: the stores' current listings (default: unchanged; null = unreachable). */
function mount(resp: BestDealsResponse | null, live?: unknown[] | null) {
  if (live === undefined) live = resp ? echo(resp) : [];
  const fetchMock = vi.fn(async (url: string): Promise<unknown> => {
    if (url.startsWith('/api/best-deals/live')) {
      return live ? { ok: true, status: 200, json: async (): Promise<unknown> => ({ offers: live }) } : { ok: false, status: 502 };
    }
    return resp
      ? { ok: true, status: 200, json: async (): Promise<unknown> => resp }
      : { ok: false, status: 502, text: async (): Promise<string> => 'down' };
  });
  vi.stubGlobal('fetch', fetchMock);
  return { ...render(BestDeals, {}), fetchMock };
}

// Set 1's French CardTrader listing, still there when checked live.
const stillThere = undefined; // every listing unchanged (the default)

const names = (c: HTMLElement) => Array.from(c.querySelectorAll('.pick__name')).map(h => h.textContent?.replace(/\s+/g, ' ').trim());

describe('BestDeals', () => {
  const resp: BestDealsResponse = {
    candidates: [cand(1, { language: 'fr', store: 'CardTrader' }), cand(2), cand(3), cand(4), cand(5)],
    shipping: { 'Card Kingdom': 7, CardTrader: 5, TCGplayer: 4 }, asOf: '2026-11-19',
  };

  it('shows the top 3 with their reasons, and runners-up', async () => {
    // Live check: Set 1's French CardTrader listing is still there at the same price.
    const { container, fetchMock } = mount(resp);
    await waitFor(() => expect(container.textContent).toContain('prices checked live'));
    expect(fetchMock).toHaveBeenCalledWith('/api/best-deals/live?ids=1,2,3,4,5');
    expect(names(container)).toEqual(['Set 1 Booster Pack French', 'Set 2 Booster Pack', 'Set 3 Booster Pack']);
    expect(container.querySelector('.pick__why')?.textContent).toContain("under TCGplayer's market price");
    expect(container.querySelector('.pick__buy a')?.getAttribute('href')).toBe('https://ck/1');
    expect(container.querySelector('.runners')?.textContent).toContain('Set 4');
  });

  it('says when store prices are too old to show, instead of just no deals', async () => {
    const ago = (h: number) => new Date(Date.now() - h * 3_600_000).toISOString();
    const none = { ...resp, candidates: [cand(1, { store: 'TCGplayer', price: 13, market: 13 })] };
    const { container } = mount({ ...none, readAt: { 'Card Kingdom': ago(96), CardTrader: ago(72) } });
    await waitFor(() => expect(container.querySelector('.stale-stores')?.textContent).toBe(
      "No deals to show: store prices are out of date. Card Kingdom's prices were last read 4 days ago; CardTrader's prices were last read 3 days ago. " +
      'Listings over 2 days old are left out; deals come back once the server can reach the stores again.'));
    // Read recently: there really are no deals.
    const fresh = mount({ ...none, readAt: { 'Card Kingdom': ago(47) } });
    await waitFor(() => expect(fresh.container.textContent).toContain('Nothing is listed under'));
    expect(fresh.container.querySelector('.stale-stores')).toBeNull();
    // One store out of date: the other's deals show, with a note.
    const one = mount({ ...resp, readAt: { 'Card Kingdom': ago(1), CardTrader: ago(96) } });
    await waitFor(() => expect(names(one.container)).toHaveLength(3));
    expect(one.container.querySelector('.stale-stores')?.textContent).toBe("CardTrader's prices were last read 4 days ago, so those listings are left out.");
  });

  it('follows the shared filters: no French means the next pack moves up, live', async () => {
    const { container } = mount(resp);
    await waitFor(() => expect(names(container)).toHaveLength(3));
    for (const l of ALL_LANGUAGES) if (l !== 'en') setLanguage(l, false);
    await waitFor(() => expect(names(container)).toEqual(['Set 2 Booster Pack', 'Set 3 Booster Pack', 'Set 4 Booster Pack']));
    setMaxPrice(5); // nothing that cheap
    await waitFor(() => expect(names(container)).toEqual([]));
  });

  it('shipping settings change the delivered price and are remembered', async () => {
    const { container, unmount } = mount(resp, stillThere);
    await waitFor(() => expect(names(container)).toHaveLength(3));
    expect(container.querySelector('.pick__buy')?.textContent?.replace(/\s+/g, ' ').trim()).toBe('$11.67 at CardTrader ($10.00 + about $1.67 shipping)'); // $10 + $5 / 3
    const inputs = container.querySelectorAll('.ship input');
    await act(() => fireEvent.change(inputs[1], { target: { value: '0' } })); // CardTrader
    await act(() => fireEvent.change(inputs[3], { target: { value: '1' } })); // packs per order
    expect(container.querySelector('.pick__buy')?.textContent?.replace(/\s+/g, ' ').trim()).toBe('$10.00 at CardTrader'); // no shipping: no note
    unmount();
    // Remembered: 1 pack an order puts Card Kingdom's $7 on each pack ($17, over market): only CardTrader is left.
    const again = mount(resp, stillThere);
    await waitFor(() => expect(names(again.container)).toEqual(['Set 1 Booster Pack French']));
    expect((again.container.querySelectorAll('.ship input')[3] as HTMLInputElement).value).toBe('1');
    await act(() => fireEvent.change(again.container.querySelectorAll('.ship input')[0], { target: { value: 'x' } }));
    await act(() => fireEvent.change(again.container.querySelectorAll('.ship input')[3], { target: { value: '0' } }));
    expect((again.container.querySelectorAll('.ship input')[3] as HTMLInputElement).value).toBe('1');
  });

  it('says so when there is nothing to rank or the API is down', async () => {
    const empty = mount({ ...resp, candidates: [] });
    await waitFor(() => expect(empty.container.textContent).toContain("Nothing is listed under TCGplayer's market price right now"));
    empty.unmount();
    const down = mount(null);
    await waitFor(() => expect(down.container.textContent).toContain("aren't available right now"));
  });

  it('copes with blocked browser storage', async () => {
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => { throw new Error('blocked'); });
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new Error('blocked'); });
    const { container } = mount(resp);
    await waitFor(() => expect(names(container)).toHaveLength(3));
  });
});

describe('BestDeals live check', () => {
  const resp: BestDealsResponse = {
    candidates: [cand(1, { store: 'CardTrader', price: 5 }), cand(2), cand(3), cand(4)],
    shipping: { 'Card Kingdom': 0, CardTrader: 0, TCGplayer: 0 }, asOf: '2026-11-19',
  };

  it('re-ranks with live CardTrader prices: a sold-out cheap listing drops out', async () => {
    const { container } = mount(resp, echo(resp).filter(o => o.mtgstocksId !== 1)); // Set 1's cheap CardTrader listing is gone
    await waitFor(() => expect(container.textContent).toContain('prices checked live'));
    expect(names(container)).toEqual(['Set 2 Booster Pack', 'Set 3 Booster Pack', 'Set 4 Booster Pack']);
  });

  it('checks again when a filter brings unchecked CardTrader packs into the top 10', async () => {
    const mixed: BestDealsResponse = {
      // 10 foreign CardTrader packs on top, then English ones further down.
      candidates: [
        ...Array.from({ length: 10 }, (_, i) => cand(i + 1, { store: 'CardTrader', language: 'ja', market: 50 - i })),
        cand(11, { store: 'CardTrader', market: 20 }), cand(12, { market: 19 }), cand(13, { market: 18 }),
      ],
      shipping: { 'Card Kingdom': 0, CardTrader: 0, TCGplayer: 0 }, asOf: '2026-11-19',
    };
    const liveAll = mixed.candidates.filter(c => c.store === 'CardTrader')
      .map(c => ({ mtgstocksId: c.mtgstocksId, store: 'CardTrader', url: c.url, title: 't', language: c.language, price: c.price }));
    const { container, fetchMock } = mount(mixed, liveAll);
    await waitFor(() => expect(fetchMock).toHaveBeenCalledWith('/api/best-deals/live?ids=1,2,3,4,5,6,7,8,9,10'));
    await waitFor(() => expect(container.textContent).toContain('prices checked live'));
    for (const l of ALL_LANGUAGES) if (l !== 'en') setLanguage(l, false);
    await waitFor(() => expect(fetchMock).toHaveBeenCalledWith('/api/best-deals/live?ids=11,12,13'));
    await waitFor(() => expect(names(container)).toEqual(['Set 11 Booster Pack', 'Set 12 Booster Pack', 'Set 13 Booster Pack']));
  });

  it("says so when CardTrader can't be reached, and keeps the last read", async () => {
    const { container } = mount(resp, null);
    await waitFor(() => expect(container.textContent).toContain("Couldn't reach the stores just now"));
    expect(names(container)[0]).toBe('Set 1 Booster Pack');
  });
});

describe('BestDeals keeps prices fresh', () => {
  const resp: BestDealsResponse = {
    candidates: [cand(1, { store: 'CardTrader' }), cand(2), cand(3)],
    shipping: { 'Card Kingdom': 0, CardTrader: 0, TCGplayer: 0 }, asOf: '2026-11-19',
  };
  afterEach(() => vi.useRealTimers());

  it('retries 2 minutes after a failed check, and re-checks prices once 10 minutes old', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    let fail = true;
    const fetchMock = vi.fn(async (url: string): Promise<unknown> => {
      if (url.startsWith('/api/best-deals/live')) {
        return fail ? { ok: false, status: 502 } : { ok: true, status: 200, json: async (): Promise<unknown> => ({ offers: echo(resp) }) };
      }
      return { ok: true, status: 200, json: async (): Promise<unknown> => resp };
    });
    vi.stubGlobal('fetch', fetchMock);
    const { container } = render(BestDeals, {});
    const liveCalls = () => fetchMock.mock.calls.filter(c => String(c[0]).startsWith('/api/best-deals/live')).length;
    await waitFor(() => expect(container.textContent).toContain("Couldn't reach the stores just now"));
    expect(liveCalls()).toBe(1);
    fail = false;
    await act(async () => { await vi.advanceTimersByTimeAsync(2 * 60_000 + 1000); });
    await waitFor(() => expect(container.textContent).toContain('prices checked live'));
    expect(liveCalls()).toBe(2);
    await act(async () => { await vi.advanceTimersByTimeAsync(10 * 60_000 + 1000); });
    await waitFor(() => expect(liveCalls()).toBe(3));
  });
});

describe('BestDeals, details', () => {
  const resp: BestDealsResponse = {
    candidates: [cand(1), cand(2), cand(3), cand(4, { language: 'ja' }), cand(5)],
    shipping: { 'Card Kingdom': 7, CardTrader: 5, TCGplayer: 4 }, asOf: '2026-11-19',
  };
  const text = (el: Element | null | undefined) => el?.textContent?.replace(/\s+/g, ' ').trim() ?? '';

  it('says it is loading, then checking live, then numbers the picks', async () => {
    let answer!: (v: unknown) => void;
    const fetchMock = vi.fn(async (url: string): Promise<unknown> => (url.startsWith('/api/best-deals/live')
      ? new Promise(r => { answer = r; })
      : { ok: true, status: 200, json: async (): Promise<unknown> => resp }));
    vi.stubGlobal('fetch', fetchMock);
    const { container } = render(BestDeals, {});
    expect(text(container)).toContain('Loading the best deals…');
    await waitFor(() => expect(text(container)).toContain('Checking store prices live…'));
    expect(container.querySelector('.picks')?.classList.contains('stale')).toBe(true);
    await act(() => answer({ ok: true, status: 200, json: async () => ({ offers: echo(resp) }) }));
    await waitFor(() => expect(container.querySelector('.picks')?.classList.contains('stale')).toBe(false));
    expect(Array.from(container.querySelectorAll('.pick__rank')).map(text)).toEqual(['1', '2', '3']);
    expect(text(container.querySelector('.pick__buy'))).toBe('$12.33 at Card Kingdom ($10.00 + about $2.33 shipping)');
    expect(Array.from(container.querySelectorAll('.runners li')).map(text)).toEqual([
      "Set 4 Booster Pack (Japanese) — $12.33 at Card Kingdom: 2% under TCGplayer's market price ($12.60), with estimated shipping",
      "Set 5 Booster Pack — $12.33 at Card Kingdom: 1% under TCGplayer's market price ($12.50), with estimated shipping",
    ]);
  });

  it('has no runners-up with three picks or fewer, and treats a failed live check as failed', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    const three = { ...resp, candidates: resp.candidates.slice(0, 3) };
    const { container } = mount(three, null);
    await waitFor(() => expect(text(container)).toContain("Couldn't reach the stores just now"));
    expect(container.querySelector('.more')).toBeNull();
  });

  it('waits the full 2 minutes before trying again, and stops its clock when closed', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const clear = vi.spyOn(globalThis, 'clearInterval');
    const { container, fetchMock, unmount } = mount(resp, null);
    const liveCalls = () => fetchMock.mock.calls.filter(c => String(c[0]).startsWith('/api/best-deals/live')).length;
    await waitFor(() => expect(text(container)).toContain("Couldn't reach the stores just now"));
    await act(async () => { await vi.advanceTimersByTimeAsync(61_000); });
    expect(liveCalls()).toBe(1);
    unmount();
    expect(clear).toHaveBeenCalled();
    vi.useRealTimers();
  });

  it("shows Card Kingdom's confirmed delivered price, and its costs can't be edited", async () => {
    const ck = { 'Card Kingdom': { shippingPerOrder: 9.07, packsPerOrder: 3, taxRate: 0.075 } };
    const r = { ...resp, confirmed: ck, shipping: { CardTrader: 5, TCGplayer: 4 },
      candidates: [cand(1, { price: 6.49, delivered: 10.23, market: 12 }), cand(2, { store: 'CardTrader' }), cand(3, { store: 'TCGplayer', price: 12 })] };
    localStorage.setItem('bestDealsShipping', JSON.stringify({ perOrder: { 'Card Kingdom': 0 }, packsPerOrder: 3 })); // an old saved guess
    const { container } = mount(r);
    // TCGplayer at market is the yardstick, not a pick.
    await waitFor(() => expect(names(container)).toEqual(['Set 1 Booster Pack', 'Set 2 Booster Pack']));
    const ckPick = container.querySelector('.pick')!;
    expect(text(ckPick.querySelector('.pick__buy'))).toBe('$10.23 delivered at Card Kingdom ($6.49 + shipping & tax)');
    expect(text(ckPick.querySelector('.pick__why li'))).toBe("15% under TCGplayer's market price ($12.00)");
    expect(Array.from(container.querySelectorAll('.ship label')).map(l => text(l).split(' $')[0])).toEqual(['CardTrader', 'TCGplayer', 'Packs per order']);
    expect(text(container.querySelector('.settings'))).toContain('Card Kingdom prices include shipping & tax ($9.07 shipping per 3 packs + 7.5% sales tax).');
  });

  it('lists boxes apart from the pack picks, even when a box scores best', async () => {
    const box = (id: number, market: number) => cand(id, { productType: 'Play Booster Box', packsPerBox: 30, price: 100, delivered: 106, market });
    // Boxes 29–47% under beat every pack; six of them, one also at TCGplayer (never a pick).
    const boxes = [box(11, 200), box(12, 190), box(13, 180), box(14, 170), box(15, 160), box(16, 150), { ...box(11, 200), store: 'TCGplayer', url: 'https://tcg/11' }];
    const cands = [...boxes, cand(1), cand(2), cand(3), cand(4)];
    const { container } = mount({ ...resp, candidates: cands });
    await waitFor(() => expect(container.querySelectorAll('.pick')).toHaveLength(3));
    expect(Array.from(container.querySelectorAll('.pick__name')).map(text)).toEqual(['Set 1 Booster Pack', 'Set 2 Booster Pack', 'Set 3 Booster Pack']);
    expect(Array.from(container.querySelectorAll('details:not(.boxes) .runners li')).map(text).map(t => t.split(' —')[0])).toEqual(['Set 4 Booster Pack']);
    const list = container.querySelector('details.boxes')!;
    expect((list as HTMLDetailsElement).open).toBe(false);
    expect(text(list.querySelector('summary'))).toBe('Booster boxes');
    const items = Array.from(list.querySelectorAll('li')).map(text);
    // The best five, one per set.
    expect(items.map(t => t.split(' —')[0])).toEqual(['Set 11 Play Booster Box', 'Set 12 Play Booster Box', 'Set 13 Play Booster Box', 'Set 14 Play Booster Box', 'Set 15 Play Booster Box']);
    expect(items[0]).toContain('$106.00 delivered ($3.53/pack · 30 packs) at Card Kingdom');
    expect(list.querySelector('a')!.getAttribute('href')).toBe('https://ck/11');
  });

  it('shows the boxes when there are no packs to rank', async () => {
    const box = cand(11, { productType: 'Play Booster Box', packsPerBox: 30, price: 100, delivered: 106, market: 120, url: '' });
    const { container } = mount({ ...resp, candidates: [box] });
    await waitFor(() => expect(container.querySelector('details.boxes')).not.toBeNull());
    expect(container.querySelectorAll('.pick')).toHaveLength(0);
    expect(text(container.querySelector('.best'))).toContain('No single pack is listed under market right now.');
    expect(container.querySelector('details.boxes a')).toBeNull();
  });

  it("labels a confirmed runner-up's price delivered", async () => {
    const ck = { 'Card Kingdom': { shippingPerOrder: 9.07, packsPerOrder: 3, taxRate: 0.075 } };
    const cands = [1, 2, 3].map(i => cand(i, { store: 'CardTrader', price: 5, market: 40 })).concat(cand(4, { price: 6.49, delivered: 10.23, market: 12 }));
    const { container } = mount({ ...resp, confirmed: ck, candidates: cands });
    await waitFor(() => expect(container.querySelectorAll('.runners li')).toHaveLength(1));
    expect(text(container.querySelector('.runners li'))).toBe("Set 4 Booster Pack — $10.23 delivered at Card Kingdom: 15% under TCGplayer's market price ($12.00)");
  });
});
