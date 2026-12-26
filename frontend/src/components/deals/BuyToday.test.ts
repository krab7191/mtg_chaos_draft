import { describe, it, expect, vi, afterEach } from 'vitest';
import { render, waitFor } from '../../tests/svelte';
import BuyToday from './BuyToday.svelte';
import type { BestDealsResponse, Candidate } from '../../lib/bestdeals';
import { clearFilters, setMaxPrice } from '../../lib/filters.svelte';

afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals(); clearFilters(); localStorage.clear(); });

const box = (id: number, over: Partial<Candidate> = {}): Candidate => ({
  mtgstocksId: id, setName: `Set ${id}`, productType: 'Collector Booster Box', packsPerBox: 12, releasedAt: '2026-10-02', store: 'Card Kingdom',
  url: `https://ck/${id}`, title: 't', language: 'en', price: 300, delivered: 336, market: 370, contents: 0, signal: 'stable', expected: 0, expectedFrom: '', ...over,
});
const tcg = (id: number, over: Partial<Candidate> = {}) => box(id, { store: 'TCGplayer', url: `https://tcg/${id}`, price: 370, delivered: undefined, ...over });
const resp = (candidates: Candidate[], over: Partial<BestDealsResponse> = {}): BestDealsResponse =>
  ({ candidates, shipping: { CardTrader: 5, TCGplayer: 4 }, confirmed: {}, asOf: '2026-12-26', ...over });

/** live: what the stores list now; null = unreachable. */
function mount(body: BestDealsResponse | null, live: unknown[] | null = []) {
  const fetchMock = vi.fn(async (url: string): Promise<unknown> => url.startsWith('/api/best-deals/live')
    ? { ok: live !== null, status: live ? 200 : 502, json: async (): Promise<unknown> => ({ offers: live }) }
    : { ok: body !== null, status: body ? 200 : 502, json: async (): Promise<unknown> => body, text: async (): Promise<string> => 'down' });
  vi.stubGlobal('fetch', fetchMock);
  return { ...render(BuyToday, {}), fetchMock };
}
const listing = (id: number, price: number, delivered: number) =>
  ({ mtgstocksId: id, store: 'Card Kingdom', url: `https://ck/${id}`, title: 't', language: 'en', price, delivered, costsIncluded: true });
const text = (c: Element) => c.textContent!.replace(/\s+/g, ' ').trim();

describe('BuyToday', () => {
  it('shows a box in its cheap period under market, checked live', async () => {
    const { container, fetchMock } = mount(resp([box(1), tcg(1), tcg(2, { releasedAt: '2026-11-13' })]), [listing(1, 310, 347.8)]);
    await waitFor(() => expect(text(container)).toContain('Store prices checked live just now.'));
    expect(fetchMock).toHaveBeenCalledWith('/api/best-deals/live?ids=1');
    const pick = container.querySelector('.pick')!;
    expect(text(pick)).toContain('Set 1 Collector Booster Box $347.80 delivered at Card Kingdom $28.98/pack · 12 packs');
    expect(text(pick)).toContain("85 days since release");
    expect(text(pick)).toContain("6% under TCGplayer's market price ($370.00)");
    expect(pick.querySelector('a')!.getAttribute('href')).toBe('https://ck/1');
    expect(text(container)).toContain('Coming up Set 2 Collector Booster Box: from 2027-01-12. Market now $370.00.');
    expect(text(container)).not.toContain('Nothing today');
  });

  it('names the price to beat when the deal sold out', async () => {
    const { container } = mount(resp([box(1), tcg(1)]), []);
    await waitFor(() => expect(text(container)).toContain('No store is under market today.'));
    expect(text(container)).toContain('In their cheap period: pay market price or less, delivered Set 1 Collector Booster Box: $370.00 or less. TCGplayer listings. 85 days since release How this works');
    expect(container.querySelector('.rows a')!.getAttribute('href')).toBe('https://tcg/1');
  });

  it('keeps the last read when the stores cannot be reached', async () => {
    const { container } = mount(resp([box(1), tcg(1)]), null);
    await waitFor(() => expect(text(container)).toContain("Couldn't reach the stores just now: prices are from the last read."));
    expect(container.querySelectorAll('.pick')).toHaveLength(1);
  });

  it('says so when no box is the right age, without asking the stores', async () => {
    const { container, fetchMock } = mount(resp([box(1, { releasedAt: '2025-10-02' })]));
    await waitFor(() => expect(text(container)).toContain('Nothing today. No box is 2 to 4 months old right now, or your filters leave it out.'));
    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(container.querySelector('.rows')).toBeNull();
  });

  it('uses the filters and the shipping set on Best Deals', async () => {
    localStorage.setItem('bestDealsShipping', JSON.stringify({ perOrder: { CardTrader: 60 } }));
    const ct = box(1, { store: 'CardTrader', url: '', price: 320, delivered: undefined });
    const { container } = mount(resp([ct]), null);
    await waitFor(() => expect(text(container)).toContain("$370.00 or less. 85 days since release. CardTrader: $380.00, 3% over TCGplayer's market price"));
    expect(container.querySelector('.rows a')).toBeNull(); // no page to link to
    setMaxPrice(10);
    await waitFor(() => expect(text(container)).toContain('or your filters leave it out'));
  });

  it('works without browser storage', async () => {
    vi.stubGlobal('localStorage', { getItem: () => { throw new Error('blocked'); }, setItem: () => {}, clear: () => {} });
    const { container } = mount(resp([box(1)]), null);
    await waitFor(() => expect(container.querySelectorAll('.pick')).toHaveLength(1));
  });

  it('names stores whose prices are out of date', async () => {
    const at = new Date(Date.now() - 96 * 3_600_000).toISOString();
    const { container } = mount(resp([tcg(1)], { readAt: { 'Card Kingdom': at } }));
    await waitFor(() => expect(text(container)).toContain("Card Kingdom's prices were last read 4 days ago, so those listings are left out."));
  });

  it('says when prices could not be loaded', async () => {
    const { container } = mount(null);
    await waitFor(() => expect(text(container)).toContain("Prices aren't available right now."));
  });
});
