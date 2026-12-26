import { describe, it, expect, vi, afterEach } from 'vitest';
import { render, fireEvent, act, waitFor } from '../../tests/svelte';
import CheapestPacks from './CheapestPacks.svelte';
import { clearFilters, setMaxPrice, setHideOwned, setHideJumpstart } from '../../lib/filters.svelte';
import { watched } from '../../lib/watches.svelte';
import { toast } from '../../lib/toast.svelte';
import type { Trend, TrendRow } from '../../lib/trends';

afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals(); watched.clear(); });

const trend = (over: Partial<Trend> = {}): Trend => ({
  current: 4, low: 3, lowDay: '2015-01-01', aboveLow: 0.3, change30: -0.05, releasePrice: 4, dropFromRelease: 0,
  band: 0.05, signal: 'stable', spark: [5, 4.5, 4], sparkStart: '2013-05-03', historyDays: 3000, released: '2013-05-03',
  usual: 5, vsUsual: -0.2, dip: true, ...over,
});
const row = (id: number, over: Partial<TrendRow> = {}): TrendRow => ({
  mtgstocksId: id, name: 'Booster Pack', setName: `Set ${id}`, setCode: 'S', releasedAt: '2013-05-03',
  productType: 'Booster Pack', marketPrice: 4, trend: trend(), watch: null, alerts: [], ...over,
});

function mount(products: TrendRow[] | null, props: Record<string, unknown> = { canEdit: true }, watchOk = true) {
  const fetchMock = vi.fn(async (url: string): Promise<unknown> => {
    if (url.startsWith('/api/cheapest/trends')) {
      return products
        ? { ok: true, status: 200, json: async (): Promise<unknown> => ({ products, dipBelowUsual: 0.15, muteAtStock: 20, notifications: true }) }
        : { ok: false, status: 502, text: async (): Promise<string> => 'down' };
    }
    if (url.endsWith('/history')) {
      return { ok: true, status: 200, json: async (): Promise<unknown> => [
        { day: '2026-01-01T00:00:00Z', price: 5 }, { day: '2026-06-01T00:00:00Z', price: 4 },
      ] };
    }
    return { ok: watchOk, status: watchOk ? 204 : 500, json: async (): Promise<unknown> => ({}), text: async (): Promise<string> => '' };
  });
  vi.stubGlobal('fetch', fetchMock);
  return { ...render(CheapestPacks, { props }), fetchMock };
}

const names = (c: HTMLElement) => Array.from(c.querySelectorAll('tbody td.name .link')).map(b => b.textContent);
const button = (c: HTMLElement, label: string) =>
  Array.from(c.querySelectorAll('button')).find(b => b.textContent?.trim() === label)!;

describe('CheapestPacks', () => {
  it('lists packs with how they compare to their usual price, and opens a chart', async () => {
    const { container, fetchMock } = mount([
      row(1, { watch: { mtgstocksId: 1, priceAlert: null }, alerts: ['dip'], ev: { value: 4.4, change: 0.08, day: '2026-11-19' } }),
      row(2, { trend: trend({ vsUsual: 0.05, dip: false }) }),
      row(3, { trend: trend({ vsUsual: 0.001, dip: false }) }),
      row(4, { trend: null, marketPrice: 6, priceDoubt: 'one of the two is likely wrong' }),
    ]);
    await waitFor(() => expect(names(container)).toEqual(['Set 1', 'Set 2', 'Set 3', 'Set 4']));
    expect(fetchMock).toHaveBeenCalledWith('/api/cheapest/trends?before=2020-01-01', undefined);
    const text = (id: number) => container.querySelector(`#cheap-${id}`)?.textContent ?? '';
    expect(text(1)).toContain('20% under usual');
    expect(text(1)).toContain('$4.00, 20% under its usual $5.00'); // the alert, in words
    expect(container.querySelector('#cheap-1')?.classList.contains('alerting')).toBe(true);
    expect(text(1)).toContain('$4.40↑8% 2 wk');
    expect(text(2)).toContain('5% over usual');
    expect(text(3)).toContain('at usual');
    expect(text(4)).toContain('$6.00');
    expect(text(4)).toContain('⚠ prices disagree');

    await act(() => fireEvent.click(button(container, 'Set 1')));
    await waitFor(() => expect(container.querySelector('.detail svg')).not.toBeNull());
    expect(container.querySelector('.detail')?.textContent).toContain('usual $5.00');
    await act(() => fireEvent.click(button(container, 'Set 1'))); // closes
    expect(container.querySelector('.detail')).toBeNull();
  });

  it('asks for the next cheapest when owned packs are hidden, and keeps the newest answer', async () => {
    const answers: { url: string; give: (rows: TrendRow[]) => void }[] = [];
    vi.stubGlobal('fetch', vi.fn((url: string) => new Promise(resolve => {
      answers.push({ url, give: products => resolve({ ok: true, status: 200, json: async () => ({ products, dipBelowUsual: 0.15, muteAtStock: 20, notifications: true }) }) });
    })));
    const { container } = render(CheapestPacks, { props: {} });
    await act(() => setHideOwned(true));
    expect(answers.map(a => a.url)).toEqual(['/api/cheapest/trends?before=2020-01-01', '/api/cheapest/trends?before=2020-01-01&hideStock=5']);
    await act(() => answers[1].give([row(2), row(3, { setName: 'Jumpstart 2020' })]));
    await waitFor(() => expect(names(container)).toEqual(['Set 2', 'Jumpstart 2020']));
    await act(() => answers[0].give([row(1, { stock: 9 })])); // the older request answers last
    expect(names(container)).toEqual(['Set 2', 'Jumpstart 2020']);
    await act(() => setHideJumpstart(true));
    expect(names(container)).toEqual(['Set 2']);
    expect(answers).toHaveLength(2); // Jumpstart needs no reload
    clearFilters();
  });

  it('follows the shared max price', async () => {
    const { container } = mount([row(1), row(2, { trend: trend({ current: 20 }) })]);
    await waitFor(() => expect(names(container)).toEqual(['Set 1', 'Set 2']));
    setMaxPrice(10);
    await waitFor(() => expect(names(container)).toEqual(['Set 1']));
    clearFilters();
  });

  it('watches a pack and says what will alert; snaps back if saving fails', async () => {
    const show = vi.spyOn(toast, 'show');
    const { container } = mount([row(1)]);
    await waitFor(() => expect(names(container)).toEqual(['Set 1']));
    const box = container.querySelector('tbody input[type=checkbox]') as HTMLInputElement;
    await act(() => fireEvent.click(box));
    await waitFor(() => expect(show).toHaveBeenCalledWith(expect.stringContaining("it's 15%+ under its usual price"), 'success'));
    expect(box.checked).toBe(true);
    await act(() => fireEvent.click(box));
    await waitFor(() => expect(box.checked).toBe(false));
  });

  it('keeps the box unticked when watching fails', async () => {
    const { container } = mount([row(1)], { canEdit: true }, false);
    await waitFor(() => expect(names(container)).toEqual(['Set 1']));
    const box = container.querySelector('tbody input[type=checkbox]') as HTMLInputElement;
    await act(() => fireEvent.click(box));
    await waitFor(() => expect(box.checked).toBe(false));
  });

  it('filters by release date, or shows every set', async () => {
    const { container, fetchMock } = mount([row(1)], { canEdit: false, before: '2010-01-01' });
    await waitFor(() => expect(names(container)).toEqual(['Set 1']));
    expect(container.querySelector('tbody input')).toBeNull(); // viewers can't watch
    expect(fetchMock).toHaveBeenLastCalledWith('/api/cheapest/trends?before=2010-01-01', undefined);
    await act(() => fireEvent.submit(container.querySelector('form')!));
    expect(fetchMock).toHaveBeenLastCalledWith('/api/cheapest/trends?before=2010-01-01', undefined);
    await act(() => fireEvent.click(button(container, 'All sets')));
    await waitFor(() => expect(fetchMock).toHaveBeenLastCalledWith('/api/cheapest/trends', undefined));
    expect(button(container, 'All sets')).toBeUndefined();
  });

  it('says so when there is nothing to show or the API is down', async () => {
    const empty = mount([]);
    await waitFor(() => expect(empty.container.textContent).toContain('No packs found'));
    empty.unmount();
    const failed = mount(null);
    await waitFor(() => expect(failed.container.textContent).toContain("aren't available right now"));
  });
});

describe('CheapestPacks, details', () => {
  const text = (el: Element | null | undefined) => el?.textContent?.replace(/\s+/g, ' ').trim() ?? '';
  const loads = (f: ReturnType<typeof mount>['fetchMock']) => f.mock.calls.map(c => String(c[0])).filter(u => u.startsWith('/api/cheapest/trends'));

  it('shows a spinner, then the packs numbered, with the watched ones ticked', async () => {
    const { container } = mount([row(1, { watch: { mtgstocksId: 1, priceAlert: null } }), row(2)]);
    expect(text(container)).toContain('Loading the cheapest packs…');
    await waitFor(() => expect(names(container)).toHaveLength(2));
    expect(Array.from(container.querySelectorAll('tbody > tr > td:first-child')).map(text)).toEqual(['1', '2']);
    expect(text(container.querySelector('.cheapest__sub'))).toMatch(/^The 2 cheapest draftable packs .* dips 15%\+ under its usual price/);
    const boxes = Array.from(container.querySelectorAll<HTMLInputElement>('tbody .watch input'));
    expect(boxes.map(b => b.checked)).toEqual([true, false]);
  });

  it('says so when it could not load', async () => {
    const err = vi.spyOn(toast, 'error').mockImplementation(() => 0);
    const { container } = mount(null);
    await waitFor(() => expect(text(container)).toContain("The cheapest packs aren't available right now."));
    expect(err).toHaveBeenCalledWith("Couldn't load the cheapest packs: down");
  });

  it('fills a row: release year and age, alerts, dashes without history', async () => {
    const alerting = row(1, { watch: { mtgstocksId: 1, priceAlert: null }, alerts: ['dip', 'new_low'], trend: trend({ newLow: true, prevLow: 4.5 }) });
    const { container } = mount([alerting, row(2, { trend: null })]);
    await waitFor(() => expect(names(container)).toHaveLength(2));
    const sub = text(container.querySelector('#cheap-1 .sub'));
    expect(sub).toMatch(/^Booster Pack · 2013 · \d+\.\d yr$/);
    expect(text(container.querySelector('#cheap-1 .alert-note'))).toBe('$4.00, 20% under its usual $5.00; new low at $4.00, below its previous low of $4.50');
    expect(container.querySelector('#cheap-2 .alert-note')).toBeNull();
    const cells = Array.from(container.querySelectorAll('#cheap-2 > td')).map(text);
    expect(cells.slice(3, 5)).toEqual(['—', '—']);
    expect(Array.from(container.querySelectorAll('#cheap-1 > td')).map(text)[4]).toBe('−5%');
  });

  it('filters by release date without reloading the page, or shows every set', async () => {
    const { container, fetchMock } = mount([row(1)], { canEdit: true, before: '2015-01-01' });
    await waitFor(() => expect(names(container)).toHaveLength(1));
    const form = container.querySelector('form.filter')!;
    let notPrevented = true;
    await act(async () => { notPrevented = await fireEvent.submit(form); });
    expect(notPrevented).toBe(false);
    await waitFor(() => expect(loads(fetchMock)).toEqual(['/api/cheapest/trends?before=2015-01-01', '/api/cheapest/trends?before=2015-01-01']));
    await act(() => fireEvent.click(button(container, 'All sets')));
    await waitFor(() => expect(loads(fetchMock).at(-1)).toBe('/api/cheapest/trends'));
    expect(button(container, 'All sets')).toBeUndefined();
  });

  it('loads a chart once, and closing it loads nothing', async () => {
    const { container, fetchMock } = mount([row(1)]);
    await waitFor(() => expect(names(container)).toHaveLength(1));
    const link = container.querySelector('#cheap-1 .link') as HTMLButtonElement;
    const histories = () => fetchMock.mock.calls.filter(c => String(c[0]).endsWith('/history')).length;
    await act(() => fireEvent.click(link));
    await waitFor(() => expect(histories()).toBe(1));
    expect(link.getAttribute('aria-expanded')).toBe('true');
    await act(() => fireEvent.click(link)); // close
    expect(link.getAttribute('aria-expanded')).toBe('false');
    await act(() => fireEvent.click(link));
    expect(histories()).toBe(1);
  });

  it('watches with the right request and message, quietly unwatches, and says why it failed', async () => {
    const show = vi.spyOn(toast, 'show');
    const { container, fetchMock } = mount([row(1)]);
    await waitFor(() => expect(names(container)).toHaveLength(1));
    const box = container.querySelector('tbody .watch input') as HTMLInputElement;
    await act(() => fireEvent.click(box));
    await waitFor(() => expect(show).toHaveBeenCalledWith("Watching Set 1 Booster Pack: you'll get an alert when it's 15%+ under its usual price or a store lists it well under market", 'success'));
    const put = fetchMock.mock.calls.find(c => String(c[0]) === '/api/trends/1/watch')! as unknown as [string, RequestInit];
    expect([put[1].method, JSON.parse(put[1].body as string)]).toEqual(['PUT', { watch: true, priceAlert: null }]);
    await act(() => fireEvent.click(box));
    await waitFor(() => expect(box.checked).toBe(false));
    expect(show).toHaveBeenCalledTimes(1);

    const err = vi.spyOn(toast, 'error').mockImplementation(() => 0);
    const failing = mount([row(5)], { canEdit: true }, false);
    await waitFor(() => expect(names(failing.container)).toHaveLength(1));
    await act(() => fireEvent.click(failing.container.querySelector('tbody .watch input')!));
    await waitFor(() => expect(err).toHaveBeenCalledWith(expect.stringMatching(/^Couldn't update the watch/)));
  });
});
