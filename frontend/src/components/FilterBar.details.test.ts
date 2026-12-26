import { describe, it, expect, vi, afterEach } from 'vitest';
import { render, fireEvent, act, waitFor } from '../tests/svelte';
import FilterBar from './FilterBar.svelte';
import { filters, clearFilters, setMaxPrice, setLanguage } from '../lib/filters.svelte';

afterEach(() => { clearFilters(); localStorage.clear(); vi.restoreAllMocks(); vi.unstubAllGlobals(); });

const text = (el: Element | null | undefined) => el?.textContent?.replace(/\s+/g, ' ').trim() ?? '';
const box = (c: HTMLElement, label: string) =>
  Array.from(c.querySelectorAll('label')).find(l => text(l).startsWith(label))!.querySelector('input')!;
function serverLanguages(langs: string[] | null, ok = true) {
  const fetchMock = vi.fn(async (_url: string, init?: RequestInit) =>
    (init?.method === 'PUT' ? { ok: true, status: 204 } : { ok, status: ok ? 200 : 500, json: async () => ({ languages: langs }) }));
  vi.stubGlobal('fetch', fetchMock);
  return fetchMock;
}
const puts = (f: ReturnType<typeof serverLanguages>) => f.mock.calls.filter(c => c[1]?.method === 'PUT');

describe('FilterBar, details', () => {
  it('offers Clear for a max price alone', async () => {
    const { container } = render(FilterBar, {});
    expect(container.querySelector('.clear')).toBeNull();
    await act(() => setMaxPrice(7));
    expect(container.querySelector('.clear')).not.toBeNull();
  });

  it('hides owned packs and Jumpstart, each with its own box, until cleared', async () => {
    const { container } = render(FilterBar, {});
    await act(() => fireEvent.click(box(container, 'Hide packs with 5+ in the collection')));
    expect([filters.hideOwned, filters.hideJumpstart]).toEqual([true, false]);
    await act(() => fireEvent.click(container.querySelector('.clear')!));
    expect(box(container, 'Hide packs').checked).toBe(false);
    await act(() => fireEvent.click(box(container, 'Hide Jumpstart')));
    expect([filters.hideOwned, filters.hideJumpstart]).toEqual([false, true]);
    await act(() => fireEvent.click(container.querySelector('.clear')!));
    expect(box(container, 'Hide Jumpstart').checked).toBe(false);
    expect(container.querySelector('.clear')).toBeNull();
  });

  it("takes the admin's saved alert languages without saving them back", async () => {
    const fetchMock = serverLanguages(['en', 'ja']);
    render(FilterBar, { props: { canEdit: true } });
    await waitFor(() => expect(filters.languages).toEqual(['en', 'ja']));
    expect(fetchMock.mock.calls[0][0]).toBe('/api/alert-languages');
    expect(puts(fetchMock)).toHaveLength(0);
  });

  it('keeps this browser\'s languages when the server has none to give', async () => {
    serverLanguages(['en'], false);
    setLanguage('fr', false);
    const before = filters.languages;
    render(FilterBar, { props: { canEdit: true } });
    await act(() => new Promise(r => setTimeout(r, 0)));
    expect(filters.languages).toEqual(before);
  });

  it('saves a language change for phone alerts, and stops once closed', async () => {
    const fetchMock = serverLanguages(null);
    const { container, unmount } = render(FilterBar, { props: { canEdit: true } });
    await act(() => new Promise(r => setTimeout(r, 0)));
    await act(() => fireEvent.click(box(container, 'Japanese')));
    const [url, init] = puts(fetchMock)[0];
    expect([url, init?.headers, JSON.parse(init?.body as string).languages]).toEqual([
      '/api/alert-languages', { 'Content-Type': 'application/json' }, expect.not.arrayContaining(['ja']),
    ]);
    unmount();
    setLanguage('de', false);
    expect(puts(fetchMock)).toHaveLength(1);
  });

  it('shows the max price, and empties it when the typed value is not a price', async () => {
    setMaxPrice(12);
    const { container } = render(FilterBar, {});
    const max = container.querySelector('.max input') as HTMLInputElement;
    expect(max.value).toBe('12');
    await act(() => fireEvent.change(max, { target: { value: '12.5' } }));
    expect([max.value, filters.maxPrice]).toEqual(['12.5', 12.5]);
    await act(() => fireEvent.change(max, { target: { value: '-3' } }));
    expect([max.value, filters.maxPrice]).toEqual(['', null]);
  });

  it('says what the filters cover, phone alerts for the admin', () => {
    vi.stubGlobal('fetch', vi.fn(async () => ({ ok: false, status: 500 })));
    expect(text(render(FilterBar, {}).container.querySelector('.hint'))).toBe('Languages: store listings and Best Deals. Max price and hiding: every list.');
    expect(text(render(FilterBar, { props: { canEdit: true } }).container.querySelector('.hint')))
      .toBe('Languages: store listings and Best Deals, and phone deal alerts. Max price and hiding: every list.');
  });
});
