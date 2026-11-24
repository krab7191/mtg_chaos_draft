import { describe, it, expect, vi, afterEach } from 'vitest';
import { render, fireEvent, act, waitFor } from '../../tests/svelte';
import { type } from '../../tests/forms';
import PackPicker from './PackPicker.svelte';

afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals(); vi.useRealTimers(); });

const pack = (id: number, setName: string, productType = 'Play Booster', mtgstocksId: number | null = id * 100) =>
  ({ id, setName, productType, mtgstocksId });
const packs = [pack(1, 'Bloomburrow'), pack(2, 'Bloomburrow', 'Collector Booster'), pack(3, 'Aetherdrift')];
const product = (mtgstocksId: number, setName: string, marketPrice: number | null = 9.5) =>
  ({ mtgstocksId, name: 'Booster Pack', setName, setCode: 'X', productType: 'Booster Pack', marketPrice });

function mount(props: Record<string, unknown> = {}) {
  const r = render(PackPicker, { props: { packs, ...props } });
  const input = r.container.querySelector('input')!;
  const items = () => Array.from(r.container.querySelectorAll('.picker__item')).map(b => b.textContent);
  const list = () => r.container.querySelector('[role=listbox]');
  const selected = () => Array.from(r.container.querySelectorAll('[role=option]')).map(o => o.getAttribute('aria-selected'));
  return { ...r, input, items, list, selected };
}

const click = (c: HTMLElement, text: string) =>
  act(() => fireEvent.click(Array.from(c.querySelectorAll('.picker__item')).find(b => b.textContent?.startsWith(text))!));

describe('PackPicker', () => {
  it('is labelled, closed until focused, and lists up to 8 packs before typing', async () => {
    const many = Array.from({ length: 10 }, (_, i) => pack(i + 1, `Set ${i + 1}`));
    const m = mount({ packs: many });
    expect(m.container.querySelector('span')?.textContent).toBe('Pack');
    expect(m.input.placeholder).toBe('Search…');
    expect(m.list()).toBeNull();
    await act(() => fireEvent.focus(m.input));
    expect(m.input.getAttribute('aria-expanded')).toBe('true');
    expect(m.items()).toEqual(many.slice(0, 8).map(p => `${p.setName} — Play Booster`));
    expect(mount({ label: 'Sell', searchCatalog: true }).input.placeholder).toBe('Search your collection or any set…');
  });

  it('matches every word typed, in any case and spacing', async () => {
    const m = mount();
    await type(m.input, '  BLOOM   collector ');
    expect(m.items()).toEqual(['Bloomburrow — Collector Booster']);
    await type(m.input, 'bloom aether');
    expect(m.items()).toEqual([]);
    expect(m.container.querySelector('.picker__empty')?.textContent).toBe('No matches');
    await type(m.input, 'aether');
    expect(m.container.querySelector('.picker__empty')).toBeNull();
  });

  it('picks a pack by click, shows it, closes, and marks it chosen', async () => {
    const m = mount({ describe: (p: { id: number }) => ` (${p.id} in stock)` });
    await act(() => fireEvent.focus(m.input));
    expect(m.items()[0]).toBe('Bloomburrow — Play Booster (1 in stock)');
    // Pressing on an item doesn't blur the input first.
    const first = m.container.querySelector('.picker__item')!;
    expect(await fireEvent.mouseDown(first)).toBe(false);
    await click(m.container, 'Aetherdrift');
    expect(m.input.value).toBe('Aetherdrift — Play Booster');
    expect(m.list()).toBeNull();
    await act(() => fireEvent.focus(m.input));
    expect(m.selected()).toEqual(['true']); // the query now matches just the chosen pack, marked chosen
    await type(m.input, '');
    expect(m.selected()).toEqual(['false', 'false', 'false']); // typing clears the choice
  });

  it('picks the first match with Enter, closes with Escape and on blur', async () => {
    const m = mount();
    await type(m.input, 'bloom');
    expect(await fireEvent.keyDown(m.input, { key: 'Enter' })).toBe(false); // the form isn't submitted
    expect(m.input.value).toBe('Bloomburrow — Play Booster');
    await act(() => fireEvent.keyDown(m.input, { key: 'Enter' })); // closed: nothing
    expect(m.input.value).toBe('Bloomburrow — Play Booster');
    await type(m.input, 'aeth');
    expect(await fireEvent.keyDown(m.input, { key: 'a' })).toBe(true);
    await act(() => fireEvent.keyDown(m.input, { key: 'Escape' }));
    expect(m.list()).toBeNull();
    await act(() => fireEvent.focus(m.input));
    vi.useFakeTimers();
    await act(() => fireEvent.blur(m.input));
    expect(m.list()).not.toBeNull(); // a click on an item still lands
    await act(() => vi.advanceTimersByTime(150));
    expect(m.list()).toBeNull();
  });

  it('searches the catalog for packs not in the collection, after a pause', async () => {
    let answer!: (r: Response) => void;
    const fetchMock = vi.fn((url: string) => {
      void url;
      return new Promise<Response>(r => { answer = r; });
    });
    vi.stubGlobal('fetch', fetchMock);
    const m = mount({ searchCatalog: true });
    await type(m.input, ' m ');
    expect(m.container.textContent).not.toContain('Not in your collection');
    await type(m.input, 'my');
    await type(m.input, 'mys'); // the pause starts over
    expect(m.container.querySelector('.picker__empty')?.textContent).toBe('Searching…');
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(1), { timeout: 1500 });
    expect(fetchMock.mock.calls[0][0]).toBe('/api/search?q=mys');
    await act(() => answer(new Response(JSON.stringify([
      product(100, 'Bloomburrow'), // already in the collection: not offered again
      product(13300, 'Mystery Booster: Commander Edition', 27.92),
      product(7822, 'Mystery Booster 2', null),
    ]))));
    await waitFor(() => expect(m.items()).toEqual([
      'Mystery Booster: Commander Edition — Booster Pack $27.92',
      'Mystery Booster 2 — Booster Pack',
    ]));
    expect(m.container.querySelector('.picker__heading')?.textContent).toBe('Not in your collection');
    expect(m.container.querySelector('.picker__note')).toBeNull();
    await click(m.container, 'Mystery Booster 2');
    expect(m.container.querySelector('.picker__note')?.textContent).toBe("Not in your collection yet: it'll be added.");
    await act(() => fireEvent.focus(m.input));
    expect(m.selected()).toEqual(['false', 'true']);
  });

  it('picks the first catalog product with Enter when the collection has no match', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify([product(9, 'Alpha'), product(10, 'Alpha Two')]))));
    const m = mount({ searchCatalog: true });
    await type(m.input, 'alpha');
    await waitFor(() => expect(m.items()).toHaveLength(2), { timeout: 1500 });
    await act(() => fireEvent.keyDown(m.input, { key: 'Enter' }));
    expect(m.input.value).toBe('Alpha — Booster Pack');
    expect(m.container.querySelector('.picker__note')).not.toBeNull();
  });

  it('says so when the catalog has nothing else, and ignores a search answered after a pick', async () => {
    let answer!: (r: Response) => void;
    vi.stubGlobal('fetch', vi.fn(() => new Promise<Response>(r => { answer = r; })));
    const m = mount({ searchCatalog: true });
    await type(m.input, 'bloom');
    await waitFor(() => expect(answer).toBeDefined(), { timeout: 1500 });
    await click(m.container, 'Bloomburrow — Play');
    await act(() => answer(new Response(JSON.stringify([product(5, 'Late Set')]))));
    await act(() => fireEvent.focus(m.input));
    expect(m.items()).not.toContain('Late Set — Booster Pack');
    expect(m.container.querySelector('.picker__empty')?.textContent).toBe('No other matches');
  });
});
