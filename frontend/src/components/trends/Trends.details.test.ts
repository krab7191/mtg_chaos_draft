import { describe, it, expect, vi, afterEach, beforeEach } from 'vitest';
import { render, fireEvent, act, waitFor } from '../../tests/svelte';
import Trends from './Trends.svelte';
import { clearFilters, setHideOwned } from '../../lib/filters.svelte';
import { toast } from '../../lib/toast.svelte';
import type { TrendRow, TrendsResponse, Trend, RuleProposal } from '../../lib/trends';

beforeEach(() => { localStorage.clear(); clearFilters(); });
afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals(); });

const trend = (over: Partial<Trend> = {}): Trend => ({
  current: 120, low: 100, lowDay: '2026-03-01', aboveLow: 0.2, change30: -0.02, releasePrice: 150,
  dropFromRelease: 0.2, band: 0.05, signal: 'stable', spark: [150, 130, 120], sparkStart: '2026-01-01',
  historyDays: 300, released: '2026-01-01', ...over,
});
const row = (id: number, over: Partial<TrendRow> = {}): TrendRow => ({
  mtgstocksId: id, name: 'Play Booster Display', setName: `Set ${id}`, setCode: 'S', releasedAt: '2026-01-01',
  productType: 'Play Booster Box', marketPrice: 118, packsPerBox: 36, trend: trend(), watch: null, alerts: [], ...over,
});
const pack = (id: number, over: Partial<TrendRow> = {}) => row(id, { packsPerBox: undefined, productType: 'Play Booster', ...over });
const rule = { minAge: 150, drop: 0.1, window: 14, band: 0.12, near: 0.1 };
const thresholds = { newSetDays: 45, trendWindow: 30, trendMove: 0.05, floorRules: { regular: rule, collector: { ...rule, drop: 0 } } };
const response = (products: TrendRow[], over: Partial<TrendsResponse> = {}): TrendsResponse =>
  ({ products, notifications: false, backfilled: 10, tracked: 10, thresholds, ...over });
const ok = (body: unknown, status = 200) => ({ ok: true, status, json: async () => body, text: async () => '' });
const fail = (status = 500) => ({ ok: false, status, json: async () => ({}), text: async () => 'nope' });

/** Routes fetches by URL prefix; a function route gets (url, init). */
function api(routes: Record<string, unknown>) {
  const fn = vi.fn(async (url: string, init?: RequestInit) => {
    const key = Object.keys(routes).filter(k => url.startsWith(k)).sort((a, b) => b.length - a.length)[0];
    if (!key) throw new Error(`unexpected fetch ${url}`);
    const body = routes[key];
    return typeof body === 'function' ? (body as (u: string, i?: RequestInit) => unknown)(url, init) : ok(body);
  });
  vi.stubGlobal('fetch', fn);
  return fn;
}
async function mount(products: TrendRow[], over: Partial<TrendsResponse> = {}, extra: Record<string, unknown> = {}, canEdit = true) {
  const fetchMock = api({ '/api/trends?': response(products, over), ...extra });
  const r = render(Trends, { props: { canEdit } });
  await waitFor(() => expect(r.container.querySelector('table, .note')).not.toBeNull());
  return { ...r, fetchMock };
}
const text = (el: Element | null | undefined) => el?.textContent?.replace(/\s+/g, ' ').trim() ?? '';
const button = (c: ParentNode, label: string) =>
  Array.from(c.querySelectorAll('button')).find(b => b.textContent?.includes(label)) as HTMLButtonElement;
const pressed = (c: HTMLElement) =>
  Object.fromEntries(Array.from(c.querySelectorAll('.seg button')).map(b => [text(b).replace(/ \(\d+\)$/, ''), b.getAttribute('aria-pressed')]));
const cellsOf = (c: HTMLElement, id: number) => Array.from(c.querySelectorAll(`#trend-${id} td`)).map(text);

describe('Trends loading', () => {
  it('shows a spinner until the first answer, and keeps the table if a reload fails', async () => {
    let answer!: (v: unknown) => void;
    let calls = 0;
    api({ '/api/trends?': () => (calls++ === 0 ? new Promise(r => { answer = r; }) : fail()) });
    vi.spyOn(toast, 'error').mockImplementation(() => 0);
    const { container } = render(Trends, { props: {} });
    expect(text(container)).toContain('Loading price trends…');
    await act(() => answer(ok(response([row(1)]))));
    await waitFor(() => expect(container.querySelector('#trend-1')).not.toBeNull());
    const select = container.querySelector('.years select') as HTMLSelectElement;
    await act(() => fireEvent.change(select, { target: { value: '5' } }));
    await waitFor(() => expect(calls).toBe(2));
    expect(container.querySelector('#trend-1')).not.toBeNull();
    expect(text(container)).not.toContain('Loading price trends…');
  });

  it('loads once when the watched packs already fit the window', async () => {
    const old = row(9, { releasedAt: '2025-01-01', watch: { mtgstocksId: 9, priceAlert: null } });
    const { fetchMock } = await mount([old]);
    await act(() => new Promise(r => setTimeout(r, 0)));
    expect(fetchMock.mock.calls.filter(c => c[0].startsWith('/api/trends?'))).toHaveLength(1);
  });

  it('shows how much price history has loaded until it all has', async () => {
    expect(text((await mount([row(1)], { backfilled: 8, tracked: 10 })).container.querySelector('.filters .history'))).toBe('History 8/10');
    expect((await mount([row(1)])).container.querySelector('.filters .history')).toBeNull();
  });
});

describe('Trends filters', () => {
  it('hides what the collection has 5 of, in the table and the alerts', async () => {
    const { container } = await mount([row(1, { stock: 5, alerts: ['drop'], watch: { mtgstocksId: 1, priceAlert: 130 } }), row(2, { stock: 4 })]);
    const ids = () => Array.from(container.querySelectorAll('tr[id^="trend-"]')).map(r => r.id).sort();
    expect(ids()).toEqual(['trend-1', 'trend-2']);
    expect(text(container)).toContain('1 watched product needs a look');
    await act(() => setHideOwned(true));
    expect(ids()).toEqual(['trend-2']);
    expect(text(container)).not.toContain('needs a look');
  });

  it('marks the kind and view pressed, and "Needs a look" spans both kinds', async () => {
    const alertingPack = pack(2, { trend: trend({ signal: 'floor' }), watch: { mtgstocksId: 2, priceAlert: null }, alerts: ['floor'] });
    const { container } = await mount([row(1), alertingPack]);
    expect(pressed(container)).toEqual({
      'Booster boxes': 'true', 'Single packs': 'false', All: 'true', 'Needs a look': 'false', '◆ Possible floors': 'false', Watched: 'false',
    });
    await act(() => fireEvent.click(button(container, 'Single packs')));
    expect(pressed(container)).toMatchObject({ 'Booster boxes': 'false', 'Single packs': 'true' });
    await act(() => fireEvent.click(button(container, 'Possible floors')));
    expect(pressed(container)).toMatchObject({ All: 'false', '◆ Possible floors': 'true' });
    await act(() => fireEvent.click(button(container, 'Watched')));
    expect(pressed(container)).toMatchObject({ '◆ Possible floors': 'false', Watched: 'true' });
    await act(() => fireEvent.click(button(container, 'Needs a look')));
    expect(pressed(container)).toMatchObject({ 'Booster boxes': 'false', 'Single packs': 'false', 'Needs a look': 'true', Watched: 'false' });
    await act(() => fireEvent.click(button(container, 'Booster boxes')));
    expect(pressed(container)).toMatchObject({ 'Booster boxes': 'true', All: 'true', 'Needs a look': 'false' });
  });

  it('leaves "Needs a look" once nothing alerts', async () => {
    const alertingPack = pack(2, { trend: trend({ signal: 'floor' }), watch: { mtgstocksId: 2, priceAlert: null }, alerts: ['floor'] });
    const { container } = await mount([alertingPack], {}, { '/api/trends/2/watch': {} });
    await act(() => fireEvent.click(button(container, 'Needs a look')));
    await act(() => fireEvent.click(container.querySelector('#trend-2 .watch__box input')!));
    await waitFor(() => expect(button(container, 'Needs a look')).toBeUndefined());
    expect(pressed(container).All).toBe('true');
  });
});

describe('Trends rows', () => {
  it('fills each cell, with dashes and notes where they apply', async () => {
    const { container } = await mount([
      pack(1, { trend: null, marketPrice: 4.5 }),
      pack(2, { trend: trend({ signal: 'preorder', aboveLow: 0.004, current: 9 }) }),
      pack(3, { trend: trend({ signal: 'climbing', change365: 0.3, aboveLow: 0.02, change30: null }) }),
      pack(4, { trend: trend({ signal: 'rising', change365: 0.3 }), watch: { mtgstocksId: 4, priceAlert: 3.25 } }),
    ], { thresholds: { ...thresholds, trendWindow: 45 } });
    await act(() => fireEvent.click(button(container, 'Single packs')));
    expect(Array.from(container.querySelectorAll('thead th')).map(text)[5]).toBe('45 days');
    const [, price1, since1, life1, low1, change1] = cellsOf(container, 1);
    expect([price1, since1, life1, low1, change1]).toEqual(['$4.50', '—', '—', '—', '—']);
    expect(container.querySelector('#trend-2 td:nth-child(3)')?.getAttribute('title')).toBe('Not released yet');
    expect(container.querySelector('#trend-3 td:nth-child(3)')?.getAttribute('title')).toBeNull();
    expect(cellsOf(container, 2).slice(2, 5)).toEqual(['—', '—', '$100.00 at the low']);
    expect(cellsOf(container, 3).slice(4, 6)).toEqual(['$100.00 +2% above', '—']);
    expect(text(container.querySelector('#trend-3 .signal')?.parentElement)).toContain('+30% in a year');
    expect(text(container.querySelector('#trend-4 .signal')?.parentElement)).not.toContain('in a year');
    expect(text(container.querySelector('#trend-4 .signal')?.parentElement)).toContain('−2% in 30 days');
    expect(container.querySelector('#trend-4 .signal')?.getAttribute('title')).toMatch(/^Up 5%\+ over the last 30 days\. No proven edge/);
    expect(text(container.querySelector('#trend-3 .signal')?.parentElement)).not.toContain('in 30 days');
    expect((container.querySelector('#trend-4 .watch__drop input') as HTMLInputElement).value).toBe('3.25');
    // A box's alert is for the whole box, not per pack.
    expect(container.querySelector('#trend-4 .watch__drop')?.getAttribute('title')).toBe('Also alert when the price is this or less');
    expect(text(container.querySelector('#trend-4 .watch__box .sr-only'))).toBe('Watch Set 4 Play Booster');
  });

  it('opens a row\'s chart, loading its history once, and retries a failed load', async () => {
    let calls = 0;
    const { container } = await mount([row(1)], {}, { '/api/trends/1/history': () => (calls++ === 0 ? fail() : ok([{ day: '2026-01-01', price: 100 }])) });
    vi.spyOn(toast, 'error').mockImplementation(() => 0);
    const name = container.querySelector('#trend-1 .link') as HTMLButtonElement;
    await act(() => fireEvent.click(name));
    expect(name.getAttribute('aria-expanded')).toBe('true');
    await waitFor(() => expect(calls).toBe(1));
    expect(text(container.querySelector('.detail'))).toContain('Loading history…');
    await act(() => fireEvent.click(name)); // close
    expect(name.getAttribute('aria-expanded')).toBe('false');
    await act(() => fireEvent.click(name));
    await waitFor(() => expect(text(container.querySelector('.detail'))).not.toContain('Loading history…'));
    await act(() => fireEvent.click(name));
    await act(() => fireEvent.click(name));
    expect(calls).toBe(2); // loaded once it worked
  });

  it('scrolls to a pack from its alert, showing its kind', async () => {
    const scroll = vi.fn();
    Element.prototype.scrollIntoView = scroll;
    const alertingPack = pack(2, { trend: trend({ signal: 'floor' }), watch: { mtgstocksId: 2, priceAlert: null }, alerts: ['floor', 'new_low'] });
    const { container } = await mount([row(1), alertingPack], {}, { '/api/trends/2/history': [] });
    expect(text(container.querySelector('.alerts li'))).toContain('— possible floor at $120.00, −20% since release; new low at $120.00');
    await act(() => fireEvent.click(container.querySelector('.alerts .link')!));
    expect(pressed(container)['Single packs']).toBe('true');
    await waitFor(() => expect(scroll).toHaveBeenCalledWith({ behavior: 'smooth', block: 'start' }));
  });
});

describe('Trends watching', () => {
  it('says so when a changed price alert starts firing, and not when it already was', async () => {
    const show = vi.spyOn(toast, 'show');
    const watched = pack(1, { trend: trend({ current: 20 }), watch: { mtgstocksId: 1, priceAlert: null } });
    const { container } = await mount([watched], {}, { '/api/trends/1/watch': {} });
    await act(() => fireEvent.click(button(container, 'Single packs')));
    const drop = () => container.querySelector('#trend-1 .watch__drop input') as HTMLInputElement;
    await act(() => fireEvent.change(drop(), { target: { value: '15' } })); // not reached: quiet
    await waitFor(() => expect(drop().value).toBe('15'));
    expect(show).not.toHaveBeenCalled();
    await act(() => fireEvent.change(drop(), { target: { value: '20' } })); // reached: says so
    await waitFor(() => expect(show).toHaveBeenCalledTimes(1));
    expect(show.mock.calls[0][0]).toContain('alert now');
    await act(() => fireEvent.change(drop(), { target: { value: '25' } })); // still alerting: quiet
    await waitFor(() => expect(drop().value).toBe('25'));
    expect(show).toHaveBeenCalledTimes(1);
  });

  it('watches every row shown, and says how the box stands', async () => {
    const show = vi.spyOn(toast, 'show');
    const { container, fetchMock } = await mount([row(1, { watch: { mtgstocksId: 1, priceAlert: 95 } }), row(2), row(3)], {}, { '/api/trends/watch': {} });
    const all = container.querySelector('.watch__all') as HTMLLabelElement;
    const box = all.querySelector('input') as HTMLInputElement;
    expect([all.title, box.checked, box.indeterminate]).toEqual(['Watch every row shown', false, true]);
    await act(() => fireEvent.click(box));
    await waitFor(() => expect(show).toHaveBeenCalledWith('Watching 2 · none alerting right now', 'info'));
    const put = fetchMock.mock.calls.find(c => c[0] === '/api/trends/watch')!;
    expect([put[1]?.method, JSON.parse(put[1]?.body as string)]).toEqual(['PUT', { ids: [2, 3], watch: true }]);
    expect([all.title, box.checked, box.indeterminate]).toEqual(['Stop watching every row shown', true, false]);
    expect((container.querySelector('#trend-2 .watch__drop input') as HTMLInputElement).value).toBe('');
    expect(container.querySelector('#trend-2 .watch__drop')?.getAttribute('title')).toBe('Also alert when the price is this or less (for the whole box)');
  });

  it('says why watching all failed', async () => {
    const err = vi.spyOn(toast, 'error').mockImplementation(() => 0);
    const { container } = await mount([row(1), row(2)], {}, { '/api/trends/watch': () => fail() });
    await act(() => fireEvent.click(container.querySelector('.watch__all input')!));
    await waitFor(() => expect(err).toHaveBeenCalledWith("Couldn't update the watches: nope"));
    expect((container.querySelector('.watch__all input') as HTMLInputElement).checked).toBe(false);
  });

  it('sends a test alert, saying so while it does', async () => {
    let answer!: (v: unknown) => void;
    const show = vi.spyOn(toast, 'show');
    const err = vi.spyOn(toast, 'error').mockImplementation(() => 0);
    const { container } = await mount([row(1)], { notifications: true }, { '/api/trends/notify-test': () => new Promise(r => { answer = r; }) });
    await act(() => fireEvent.click(button(container, 'Send test alert')));
    expect([button(container, 'Sending…').disabled]).toEqual([true]);
    await act(() => answer(ok({}, 204)));
    await waitFor(() => expect(show).toHaveBeenCalledWith('Test alert sent: check your phone', 'success'));
    expect(button(container, 'Send test alert').disabled).toBe(false);
    await act(() => fireEvent.click(button(container, 'Send test alert')));
    await act(() => answer(fail()));
    await waitFor(() => expect(err).toHaveBeenCalledWith('Test alert failed: nope'));
  });
});

describe('Trends rule proposals and the backtest', () => {
  const proposal: RuleProposal = {
    id: 5, kind: 'regular', rule: { ...rule, near: 0.05 }, current: rule,
    metrics: {
      products: 40,
      current: { products: 40, coverage: 0.5, hit5: 0.2, hit10: 0.4, median: 0.12, mean: 0.15, falseRate: 0.3 },
      proposed: { products: 40, coverage: 0.45, hit5: 0.31, hit10: 0.5, median: 0.1, mean: 0.12, falseRate: 0.2 },
    },
  } as RuleProposal;

  it('compares the current and proposed rules', async () => {
    const { container } = await mount([row(1)], { proposals: [proposal] });
    const rows = Array.from(container.querySelectorAll('.proposal__table tbody tr')).map(tr => Array.from(tr.querySelectorAll('td')).map(text));
    expect(rows.slice(1)).toEqual([
      ['Alerts within 5% of the eventual low', '20%', '31%'],
      ['Alerts within 10% of the eventual low', '40%', '50%'],
      ['Bought above the eventual low (median)', '12%', '10%'],
      ['Bought above the eventual low (average)', '15%', '12%'],
      ['Fired on', '50% of products', '45% of products'],
      ['Price fell another 10%+ afterwards', '30%', '20%'],
    ]);
    expect(text(container.querySelector('.proposal__title'))).toBe('The quarterly backtest found a better floor rule for regular packs & boxes');
  });

  it('applies or dismisses a proposal, waiting for the answer', async () => {
    const show = vi.spyOn(toast, 'show');
    let answer!: (v: unknown) => void;
    const { container, fetchMock } = await mount([row(1)], { proposals: [proposal] }, { '/api/trends/rules/': () => new Promise(r => { answer = r; }) });
    await act(() => fireEvent.click(button(container, 'Apply')));
    expect([button(container, 'Apply').disabled, button(container, 'Dismiss').disabled]).toEqual([true, true]);
    expect(fetchMock.mock.calls.at(-1)![0]).toBe('/api/trends/rules/5/apply');
    await act(() => answer(ok({})));
    await waitFor(() => expect(show).toHaveBeenCalledWith('New regular packs & boxes rule applied', 'success'));
    expect(fetchMock.mock.calls.filter(c => c[0].startsWith('/api/trends?'))).toHaveLength(2); // reloaded
    await act(() => fireEvent.click(button(container, 'Dismiss')));
    expect(fetchMock.mock.calls.at(-1)![0]).toBe('/api/trends/rules/5/dismiss');
    await act(() => answer(ok({})));
    await waitFor(() => expect(show).toHaveBeenCalledWith('Proposal dismissed', 'success'));
  });

  it('says why deciding failed, and changes nothing', async () => {
    const err = vi.spyOn(toast, 'error').mockImplementation(() => 0);
    const { container, fetchMock } = await mount([row(1)], { proposals: [proposal] }, { '/api/trends/rules/': () => fail() });
    await act(() => fireEvent.click(button(container, 'Dismiss')));
    await waitFor(() => expect(err).toHaveBeenCalledWith("Couldn't dismiss the proposal: nope"));
    await act(() => fireEvent.click(button(container, 'Apply')));
    await waitFor(() => expect(err).toHaveBeenCalledWith("Couldn't apply the rule: nope"));
    expect(button(container, 'Apply').disabled).toBe(false);
    expect(fetchMock.mock.calls.filter(c => c[0].startsWith('/api/trends?'))).toHaveLength(1);
  });

  it('runs the backtest and says what it found', async () => {
    const show = vi.spyOn(toast, 'show');
    let answer!: (v: unknown) => void;
    let loads = 0;
    const { container } = await mount([row(1)], { lastBacktest: '2026-11-01T00:00:00Z' }, {
      '/api/trends/backtest': () => new Promise(r => { answer = r; }),
      '/api/trends?': () => ok(response([row(1)], { lastBacktest: '2026-11-01T00:00:00Z', ...(loads++ === 0 ? {} : { proposals: [proposal] }) })),
    });
    expect(text(container.querySelector('.explain'))).toContain(`Last run: ${new Date('2026-11-01T00:00:00Z').toLocaleDateString()}.`);
    expect(text(container.querySelector('.explain'))).toContain('moved more than 5% over 30 days');
    await act(() => fireEvent.click(button(container, 'Run backtest now')));
    expect(button(container, 'Running…').disabled).toBe(true);
    await act(() => answer(ok({ ranAt: 'x', kinds: { collector: { proposed: false }, regular: { proposed: true } } })));
    await waitFor(() => expect(show).toHaveBeenCalledWith('Backtest done: a new rule was proposed, see the top of the page', 'success'));
  });

  it('says when the backtest kept the rules, and changes nothing when it fails', async () => {
    const show = vi.spyOn(toast, 'show');
    vi.spyOn(toast, 'error').mockImplementation(() => 0);
    let ok1 = true;
    const { container, fetchMock } = await mount([row(1)], {}, { '/api/trends/backtest': () => (ok1 ? ok({}) : fail()) });
    expect(text(container.querySelector('.explain'))).toContain('Not run yet.');
    await act(() => fireEvent.click(button(container, 'Run backtest now')));
    await waitFor(() => expect(show).toHaveBeenCalledWith('Backtest done: no rule clearly beat the current ones. Results are under "How the signals work".', 'success'));
    ok1 = false;
    const loads = fetchMock.mock.calls.filter(c => c[0].startsWith('/api/trends?')).length;
    await act(() => fireEvent.click(button(container, 'Run backtest now')));
    await waitFor(() => expect(button(container, 'Run backtest now').disabled).toBe(false));
    expect(fetchMock.mock.calls.filter(c => c[0].startsWith('/api/trends?'))).toHaveLength(loads);
  });
});

describe('Trends price dates and backtest results', () => {
  it('dates the prices, flags a stale price, and shows the last backtest in words', async () => {
    const m = (hit5: number, median: number) => ({ products: 104, coverage: 0.4, median, mean: median, falseRate: 0.3, hit5 });
    const { container } = await mount([
      row(1, { trend: trend({ lastDay: '2026-12-06T00:00:00Z' }) }),
      row(2, { trend: trend({ lastDay: '2026-11-20T00:00:00Z' }) }),
    ], { lastBacktest: '2026-12-06T00:00:00Z', lastBacktestSummary: { ranAt: '2026-12-06T00:00:00Z', kinds: {
      regular: { products: 104, current: rule, currentMetrics: m(0.51, 0.045), tunedMetrics: m(0.35, 0.089),
        baselineMetrics: m(0.12, 0.165), baselineDay: 90, proposed: false },
    } } });
    expect(text(container.querySelector('.asof'))).toBe('Market prices: TCGplayer, via MTGStocks, as of 2026-12-06.');
    expect(text(container.querySelector('#trend-2 .doubt'))).toBe('price from 2026-11-20');
    expect(container.querySelector('#trend-1 .doubt')).toBeNull();
    expect(text(container.querySelector('.explain .findings'))).toContain('35% of floor alerts landed within 5% of the eventual low');
    // Long tables keep their header row in view.
    expect(container.querySelector('.table-wrap')?.classList.contains('sticky-head')).toBe(true);
  });

  it('says when there are no backtest results yet', async () => {
    const { container } = await mount([row(1)]);
    expect(text(container.querySelector('.explain'))).toContain('No backtest results on this server yet.');
    expect(text(container.querySelector('.explain'))).toContain('climbing proved itself for every product, rising for Collector products');
    expect(container.querySelector('.asof')).toBeNull();
  });

  it("fades buy signals without a proven edge, doesn't alert on them, and shows every signal's record", async () => {
    const rec = (over: object) => ({ onsets: 105, products: 56, hit5: 0.52, typicalHit5: 0.52, saved: 0.091, typicalSaved: 0.078, buy: true, proven: false, ...over });
    const watch = (id: number) => ({ mtgstocksId: id, priceAlert: null });
    const { container } = await mount([
      row(1, { trend: trend({ signal: 'floor' }), watch: watch(1), stock: 25 }),
      row(2, { trend: trend({ signal: 'climbing', change365: 0.3 }), watch: watch(2), stock: 25 }),
      row(3, { trend: trend({ signal: 'stable' }) }),
    ], {
      proven: { regular: ['climbing'], collector: ['climbing', 'rising'] },
      lastBacktest: '2026-12-06T00:00:00Z',
      lastBacktestSummary: { ranAt: '2026-12-06T00:00:00Z', kinds: {}, signals: { regular: {
        climbing: rec({ hit5: 0.68, typicalHit5: 0.63, saved: 0.053, typicalSaved: 0.058, proven: true, onsets: 333, products: 119 }),
        floor: rec({}),
        new: rec({ buy: false, hit5: 0.02, typicalHit5: 0.12 }),
      } } },
    });
    expect(container.querySelector('#trend-1 .signal')?.classList.contains('signal--unproven')).toBe(true);
    expect(container.querySelector('#trend-1 .signal')?.getAttribute('title')).toContain('No proven edge');
    expect(container.querySelector('#trend-2 .signal')?.classList.contains('signal--unproven')).toBe(false);
    expect(container.querySelector('#trend-3 .signal')?.classList.contains('signal--unproven')).toBe(false);
    // Muted by stock only where it would otherwise alert: the proven climb.
    expect(text(container.querySelector('#trend-1'))).not.toContain('alert muted');
    expect(text(container.querySelector('#trend-2'))).toContain('alert muted · you own 25');
    const table = container.querySelector('.explain table.records');
    expect(text(table?.querySelector('caption'))).toContain('when the signal appeared');
    const rows = Array.from(table?.querySelectorAll('tbody tr') ?? []).map(r => Array.from(r.querySelectorAll('td')).map(text));
    expect(rows).toEqual([
      ['↗ Climbing', '68%', '63%', '5%', '6%', '333× on 119', 'Proven: alerts'],
      ['◆ Possible floor', '52%', '52%', '9%', '8%', '105× on 56', 'No proven edge: no alerts'],
      ['★ New', '2%', '12%', '9%', '8%', '105× on 56', 'Buying then was worse than usual'],
    ]);
    expect(table?.querySelector('tbody tr')?.classList.contains('proven')).toBe(true);
    expect(container.querySelectorAll('.explain table.records')).toHaveLength(1); // no collector records
  });

  it('colours prices by their 6-month low, and leaves new releases plain', async () => {
    const { container } = await mount([
      row(1, { trend: trend({ current: 150, aboveRecentLow: 0.7, recentLow: 88 }) }),
      row(2, { trend: trend({ aboveRecentLow: 0 }) }),
      row(3, { trend: trend({ signal: 'new', aboveRecentLow: 0.7 }) }),
    ]);
    const price = container.querySelector('#trend-1 .price');
    expect(price?.classList.contains('tone--highest')).toBe(true);
    expect(text(price)).toBe('$150.00');
    expect(price?.getAttribute('title')).toBe('70% above its lowest of the last 6 months ($88.00, 7-day median)');
    expect(container.querySelector('#trend-2 .price')?.classList.contains('tone--great')).toBe(true);
    expect(container.querySelector('#trend-3 .price')).toBeNull();
    expect(text(container.querySelector('.explain'))).toContain('Price colour: how the price compares with its lowest of the last 6 months');
  });

  it('shows where each product is in its lifecycle', async () => {
    const lifecycle = { month: 5, stage: 'bottom' as const, typical: { median: 0.86, lo: 0.72, hi: 0.95, n: 98 }, ratio: 1.2,
      bottomFrom: 3, bottomTo: 16, fromYear: 2021, toYear: 2026, ahead: { change: 0.013, up: 0.56, n: 1164 } };
    const { container } = await mount([row(1, { lifecycle }), row(2)]);
    const cell = container.querySelector('#trend-1 td.lifecycle');
    expect(text(cell)).toBe('Month 5 · usually +1% next 3 mo1.20× release · usual 0.86×');
    expect(cell?.querySelector('.sub')?.className).not.toMatch(/tone--/);
    expect(cell?.querySelector('span')?.getAttribute('title')).toContain('Pricier than most at this age');
    expect(text(container.querySelector('#trend-2 td.lifecycle'))).toBe('—');
    expect(text(container.querySelector('.explain'))).toContain("Lifecycle: months since release, against the usual life of a set's price");
  });

  it('labels a change that only runs from a late start of our history', async () => {
    const { container } = await mount([
      row(1, { releasedAt: '2019-01-19', trend: trend({ releasePriceDay: '2021-06-08T00:00:00Z', dropFromRelease: -0.4 }) }),
      row(2, { trend: trend({ releasePriceDay: '2026-01-01T00:00:00Z' }) }),
    ]);
    const cell = container.querySelector('#trend-1 td:nth-child(3)');
    expect(text(cell)).toBe('+40% since Jun 2021');
    expect(cell?.getAttribute('title')).toContain('Our price history starts 2021-06-08');
    expect(text(container.querySelector('#trend-2 td:nth-child(3)'))).toBe('−20%');
    expect(container.querySelector('#trend-2 td:nth-child(3)')?.getAttribute('title')).toBeNull();
  });
});
