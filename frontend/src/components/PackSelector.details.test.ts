import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, fireEvent, act, waitFor } from '../tests/svelte';
import PackSelector from './PackSelector.svelte';
import { toast } from '../lib/toast.svelte';

type Pack = {
  id: number; name: string; setName: string; productType: string;
  quantity: number; cardsPerPack: number; marketPrice?: number | null;
};
const settings = { priceFloor: 0, priceCap: 0, quantityCap: 0, packWeights: {} as Record<string, number> };
const pack = (id: number, setName: string, extra: Partial<Pack> = {}): Pack => ({
  id, name: setName, setName, productType: 'Draft Booster', quantity: 20, cardsPerPack: 15, marketPrice: 5, ...extra,
});
const flush = () => new Promise(r => setTimeout(r, 0));
const button = (c: HTMLElement, text: string) =>
  Array.from(c.querySelectorAll('button')).find(b => b.textContent?.includes(text)) as HTMLButtonElement;
const text = (el: Element | null | undefined) => el?.textContent?.replace(/\s+/g, ' ').trim() ?? '';
const priceResponse = (marketPrice: unknown, ok = true) => ({ ok, json: async () => ({ marketPrice }) });

function mount(packs: Pack[], extra: Record<string, unknown> = {}) {
  return render(PackSelector, { props: { packs, settings: { ...settings, ...extra } } });
}
async function pick(c: HTMLElement) {
  await act(() => fireEvent.click(button(c, 'Pick a Pack')));
  await act(flush);
}

beforeEach(() => {
  localStorage.clear();
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok: false }));
});
afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals(); vi.useRealTimers(); });

describe('PackSelector, keeping toasts clear of the pick bar', () => {
  it('sets the offset from the bar, follows resizes and cleans up', async () => {
    const observed: Element[] = [];
    let disconnected = false;
    vi.stubGlobal('ResizeObserver', class {
      constructor(private cb: () => void) {}
      observe(el: Element) { observed.push(el); }
      disconnect() { disconnected = true; }
    });
    const root = document.documentElement;
    const { container, unmount } = mount([pack(1, 'A')]);
    const bar = container.querySelector('.pick-row')!;
    expect(observed).toEqual([bar]);
    expect(root.style.getPropertyValue('--toast-offset')).toBe(`${window.innerHeight}px`);
    vi.spyOn(bar, 'getBoundingClientRect').mockReturnValue({ top: window.innerHeight - 70 } as DOMRect);
    await act(() => window.dispatchEvent(new Event('resize')));
    expect(root.style.getPropertyValue('--toast-offset')).toBe('70px');
    vi.spyOn(bar, 'getBoundingClientRect').mockReturnValue({ top: window.innerHeight + 50 } as DOMRect);
    await act(() => window.dispatchEvent(new Event('resize')));
    expect(root.style.getPropertyValue('--toast-offset')).toBe('0px'); // never negative
    unmount();
    expect(disconnected).toBe(true);
    expect(root.style.getPropertyValue('--toast-offset')).toBe('');
  });

  it('works without ResizeObserver', () => {
    vi.stubGlobal('ResizeObserver', undefined);
    const { unmount } = mount([pack(1, 'A')]);
    expect(document.documentElement.style.getPropertyValue('--toast-offset')).not.toBe('');
    unmount();
  });
});

describe('PackSelector, details', () => {
  it('keeps the draft history in this browser', async () => {
    vi.spyOn(Math, 'random').mockReturnValue(0);
    const { container } = mount([pack(1, 'A')]);
    await pick(container);
    const saved = JSON.parse(localStorage.getItem('draft-history')!);
    expect(saved.map((e: { packId: number; setName: string }) => [e.packId, e.setName])).toEqual([[1, 'A']]);
  });

  it('labels the sort buttons and sorts unpriced packs as $0', async () => {
    const { container } = mount([pack(1, 'Mid', { marketPrice: 5 }), pack(2, 'None', { marketPrice: null }), pack(3, 'Low', { marketPrice: 2 })]);
    const sorts = () => Array.from(container.querySelectorAll('.sort-btn')).map(b => b.textContent);
    const names = () => Array.from(container.querySelectorAll('.pack-item__name')).map(n => n.textContent);
    expect(sorts()).toEqual(['Name ↑', 'Qty', 'Price']);
    await act(() => fireEvent.click(button(container, 'Price')));
    expect(sorts()).toEqual(['Name', 'Qty', 'Price ↓']);
    expect(names()).toEqual(['Mid', 'Low', 'None']);
    await act(() => fireEvent.click(button(container, 'Price')));
    expect(names()).toEqual(['None', 'Low', 'Mid']);
    expect(Array.from(container.querySelectorAll('.pack-item__price')).map(p => p.textContent)).toEqual(['—', '$2.00', '$5.00']);
  });

  it('marks 8-card packs as small, not 9-card ones, and explains their slots', () => {
    const { container } = mount([
      pack(1, 'Eight', { cardsPerPack: 8, marketPrice: 3 }),
      pack(2, 'Nine', { cardsPerPack: 9 }),
      pack(3, 'Unpriced', { cardsPerPack: 5, marketPrice: null }),
    ]);
    const metas = Array.from(container.querySelectorAll('.pack-item__meta')).map(m => m.textContent);
    expect(metas).toEqual(['Draft Booster (10 *)', 'Draft Booster (20)', 'Draft Booster (6 *)']);
    expect(Array.from(container.querySelectorAll('.pack-footnote li')).map(text)).toEqual([
      '* Eight Draft Booster: 8 cards/pack, 2 packs per slot (2 × $3.00 = $6.00 per slot)',
      '* Unpriced Draft Booster: 5 cards/pack, 3 packs per slot',
    ]);
    expect(mount([pack(4, 'Nine', { cardsPerPack: 9 })]).container.querySelector('.pack-footnote')).toBeNull();
  });

  it('counts down what Roll all will roll, and says why it is off', async () => {
    vi.spyOn(Math, 'random').mockReturnValue(0);
    const { container } = mount([pack(1, 'A')]);
    const roll = () => button(container, 'Roll all');
    expect([roll().textContent, roll().title]).toEqual(['🎲 Roll all (12)', 'Roll the remaining 12 packs']);
    expect(container.querySelector('.pick-row .draft-full')).toBeNull();
    await pick(container);
    expect([roll().textContent, roll().title]).toEqual(['🎲 Roll all (11)', 'Roll the remaining 11 packs']);
    expect(text(container.querySelector('.pick-row .draft-full'))).toBe('1/12');
    expect(text(container.querySelector('.cost__row'))).toBe('Pack total so far $5.00');
    await act(() => fireEvent.click(container.querySelector('.history-toggle input')!));
    expect(roll().title).toBe('Turn on "Record draft" to roll all');
    expect(roll().disabled).toBe(true);
  });

  it('lets Roll all fill a pool that has exactly enough slots', () => {
    const { container } = mount([pack(1, 'A', { quantity: 12 })]);
    expect(button(container, 'Roll all').disabled).toBe(false);
    expect(container.querySelector('.stock-warning, .warning')).toBeNull();
  });

  it('draws nothing from a pool whose packs all have zero weight', async () => {
    const { container } = mount([pack(1, 'A')], { packWeights: { 1: -1 } });
    await pick(container);
    expect(container.querySelector('.history')).toBeNull();
    expect(container.querySelector('.toast')).toBeNull();
  });

  it('says when Roll all ran out partway, and shows the history', async () => {
    vi.spyOn(Math, 'random').mockReturnValue(0);
    const show = vi.spyOn(toast, 'show');
    const scroll = vi.fn();
    Element.prototype.scrollIntoView = scroll;
    // Twelve slots on paper, but B can never be drawn.
    const { container } = mount([pack(1, 'A', { quantity: 6 }), pack(2, 'B', { quantity: 6 })], { packWeights: { 2: -1 } });
    await act(() => fireEvent.click(button(container, 'Roll all')));
    await act(flush);
    expect(show).toHaveBeenCalledWith('Only 6 of 12 packs could be rolled — the pool ran out', 'error');
    expect(text(container.querySelector('.toast'))).toBe('Rolled 6 packs');
    await waitFor(() => expect(scroll).toHaveBeenCalledWith({ behavior: 'smooth', block: 'start' }));
    expect(scroll.mock.contexts[0]).toBe(container.querySelector('.history'));
  });

  it('dismisses a result 12 seconds after the latest pick', async () => {
    vi.useFakeTimers();
    vi.spyOn(Math, 'random').mockReturnValue(0);
    const { container } = mount([pack(1, 'A')]);
    await act(() => fireEvent.click(button(container, 'Pick a Pack')));
    await act(() => vi.advanceTimersByTime(10_000));
    await act(() => fireEvent.click(button(container, 'Pick a Pack')));
    await act(() => vi.advanceTimersByTime(10_000));
    expect(container.querySelector('.toast')).not.toBeNull(); // the second pick started the clock over
    await act(() => vi.advanceTimersByTime(2_000));
    expect(container.querySelector('.toast')).toBeNull();
  });

  it('prices a small-pack slot before its live price comes back, and says it is fetching', async () => {
    vi.spyOn(Math, 'random').mockReturnValue(0);
    let answers = 0;
    vi.stubGlobal('fetch', vi.fn(() => (answers++ === 0 ? Promise.resolve(priceResponse(2.5)) : new Promise(() => {}))));
    const { container } = mount([pack(1, 'Small', { cardsPerPack: 5, marketPrice: 2, quantity: 30 })]);
    await pick(container); // priced: 3 × $2.50
    await pick(container); // still fetching: 3 × the live $2.50 already known
    const prices = Array.from(container.querySelectorAll('.history__pack-price')).map(text);
    expect(prices).toEqual(['3× $2.50 = $7.50', '3× $2.50 = $7.50']);
    expect(container.querySelector('.history__pack-price--pending')).not.toBeNull();
    expect(text(container.querySelector('.cost__note'))).toBe('Fetching current prices…');
    expect(Array.from(container.querySelectorAll('.history__pack-set')).map(text)).toEqual(['Draft Booster · 3 packs', 'Draft Booster · 3 packs']);
    expect(text(container.querySelector('.pack-item__price'))).toBe('$2.50'); // the list shows the live price too
  });

  it('asks for a pack\'s live price again on a later pick, and ignores a failed answer\'s body', async () => {
    vi.spyOn(Math, 'random').mockReturnValue(0);
    const fetchMock = vi.fn().mockResolvedValueOnce(priceResponse(99, false)).mockResolvedValue(priceResponse(6));
    vi.stubGlobal('fetch', fetchMock);
    const { container } = mount([pack(1, 'A')]);
    await pick(container);
    expect(text(container.querySelector('.history__pack-price'))).toBe('$5.00'); // not 99
    await pick(container);
    expect(fetchMock.mock.calls.filter(c => c[0] === '/api/collection/1/refresh-price')).toHaveLength(2);
    expect(text(container.querySelectorAll('.history__pack-price')[1])).toBe('$6.00');
  });

  it('saves the full draft with every pick, older ones without a pack or price as null', async () => {
    vi.spyOn(Math, 'random').mockReturnValue(0);
    const fetchMock = vi.fn(async (url: string) => (url === '/api/drafts' ? { ok: true, json: async () => ({}) } : priceResponse(5)));
    vi.stubGlobal('fetch', fetchMock);
    localStorage.setItem('draft-pod-size', '2');
    const old = { key: 'o', setName: 'Old', productType: 'Booster', unitPrice: null, marketPrice: null };
    const one = { key: 'p', packId: 1, setName: 'A', productType: 'Draft Booster', unitPrice: 5, packCount: 1, marketPrice: 5 };
    localStorage.setItem('draft-history', JSON.stringify([old, one, one, one, one]));
    const { container } = mount([pack(1, 'A')]);
    await pick(container);
    await waitFor(() => expect(fetchMock.mock.calls.some(c => c[0] === '/api/drafts')).toBe(true));
    const [, init] = fetchMock.mock.calls.find(c => c[0] === '/api/drafts')! as unknown as [string, RequestInit];
    expect(init.method).toBe('POST');
    expect(init.headers).toEqual({ 'Content-Type': 'application/json' });
    const a = { packId: 1, setName: 'A', productType: 'Draft Booster', marketPrice: 5 };
    expect(JSON.parse(init.body as string)).toEqual({
      podSize: 2, picks: [{ packId: null, setName: 'Old', productType: 'Booster', marketPrice: null }, a, a, a, a, a],
    });
    expect(text(container.querySelector('.cost__row'))).toBe('Pack total $25.00');
  });

  it('can start and save a new draft after clearing a saved one, or after a failed save', async () => {
    vi.spyOn(Math, 'random').mockReturnValue(0);
    vi.stubGlobal('fetch', vi.fn(async (url: string) => (url === '/api/drafts' ? Promise.reject(new Error('down')) : priceResponse(5))));
    localStorage.setItem('draft-pod-size', '2');
    const { container } = mount([pack(1, 'A')]);
    const pod = container.querySelector('#pod-size') as HTMLInputElement;
    await act(() => fireEvent.click(button(container, 'Roll all')));
    await act(flush);
    await waitFor(() => expect(pod.disabled).toBe(false)); // the failed save unlocked it
    localStorage.setItem('pack-selector-prefs', JSON.stringify({ draftSaved: true }));
    const saved = mount([pack(1, 'A')]).container;
    const savedPod = saved.querySelector('#pod-size') as HTMLInputElement;
    expect(savedPod.disabled).toBe(true);
    await act(() => fireEvent.click(button(saved, 'Clear')));
    expect(savedPod.disabled).toBe(false);
  });
});
