import { describe, it, expect, vi, afterEach } from 'vitest';
import { render, fireEvent, act, waitFor } from '../../tests/svelte';
import PackCheck from './PackCheck.svelte';
import type { Breakdown } from '../../lib/deals';

afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals(); vi.useRealTimers(); });

const rna: Breakdown = {
  mtgstocksId: 7, setName: 'Ravnica Allegiance', productType: 'Collector Booster', price: 168, noSales: true,
  value: 12.28, ratio: 13.7, premium: true, cards: 15, pricesDay: '2026-11-19', sellableMin: 1,
  slots: [{ name: 'rare mythic', count: 3, value: 7.09 }, { name: 'foil', count: 2, value: 2.45 }, { name: 'common', count: 7, value: 0 }],
  top: [{ name: 'Smothering Tithe', foil: false, price: 52.42, chance: 3 / 55, value: 2.86 },
        { name: 'Rhythm of the Wild', foil: true, price: 4.71, chance: 0.6, value: 2.8 }],
};

function mount(contents: Breakdown | null) {
  const fetchMock = vi.fn(async (url: string): Promise<unknown> => {
    if (url.startsWith('/api/search')) {
      return { ok: true, status: 200, json: async (): Promise<unknown> => [
        { mtgstocksId: 7, setName: 'Ravnica Allegiance', productType: 'Collector Booster', marketPrice: 1875 },
        { mtgstocksId: 8, setName: 'Ravnica Allegiance', productType: 'Booster Pack', marketPrice: 4.99 },
      ] };
    }
    return contents
      ? { ok: true, status: 200, json: async (): Promise<unknown> => contents }
      : { ok: false, status: 404, text: async (): Promise<string> => 'no pull-rate data for this pack' };
  });
  vi.stubGlobal('fetch', fetchMock);
  return { ...render(PackCheck, {}), fetchMock };
}

async function find(container: HTMLElement, q: string) {
  vi.useFakeTimers();
  const input = container.querySelector('input[type=search]') as HTMLInputElement;
  await act(() => fireEvent.input(input, { target: { value: q } }));
  await act(async () => { await vi.advanceTimersByTimeAsync(400); });
  vi.useRealTimers();
}

describe('PackCheck', () => {
  it('finds a pack and breaks down what its contents are worth', async () => {
    const { container, fetchMock } = mount(rna);
    await find(container, 'ravnica allegiance');
    expect(fetchMock).toHaveBeenCalledWith('/api/search?q=ravnica%20allegiance', undefined);
    const options = Array.from(container.querySelectorAll('.results button'));
    expect(options.map(b => b.textContent)).toEqual(['Ravnica Allegiance — Collector Booster', 'Ravnica Allegiance — Booster Pack']);
    await act(() => fireEvent.click(options[0]));
    await waitFor(() => expect(container.querySelector('.summary')).not.toBeNull());
    const text = container.textContent ?? '';
    expect(text).toContain('contents worth $12.28 per pack');
    expect(text).toContain('against a price of $168.00 (asking prices only: no recent sales)');
    expect(text).toContain("⚠ you'd pay 13.7× what the cards inside are worth");
    expect(container.querySelector('.summary')?.classList.contains('premium')).toBe(true);
    expect(text).toContain('3 × rare mythic');
    expect(text).toContain('Smothering Tithe');
    expect(text).toContain('1 in 18 packs');
    expect(text).toContain('Rhythm of the Wild (foil)');
    expect(text).toContain('0.6 per pack');
  });

  it('says so when a pack has no breakdown, and ignores short queries', async () => {
    const { container, fetchMock } = mount(null);
    await find(container, 'r');
    expect(fetchMock).not.toHaveBeenCalled();
    await find(container, 'ravnica');
    await act(() => fireEvent.click(container.querySelectorAll('.results button')[1]));
    await waitFor(() => expect(container.textContent).toContain('No breakdown for Ravnica Allegiance Booster Pack'));
  });

  it('shows a contents value without a price, and a fractional slot count', async () => {
    const { container } = mount({ ...rna, price: undefined, ratio: undefined, premium: false, noSales: false,
      slots: [{ name: 'wildcard', count: 1.5, value: 3 }] });
    await find(container, 'ravnica');
    await act(() => fireEvent.click(container.querySelectorAll('.results button')[0]));
    await waitFor(() => expect(container.querySelector('.summary')).not.toBeNull());
    expect(container.textContent).not.toContain('against a price');
    expect(container.textContent).toContain('1.5 × wildcard');
  });
});

describe('PackCheck, details', () => {
  const text = (el: Element | null | undefined) => el?.textContent?.replace(/\s+/g, ' ').trim() ?? '';
  const searches = (f: ReturnType<typeof mount>['fetchMock']) => f.mock.calls.map(c => String(c[0])).filter(u => u.startsWith('/api/search'));
  const input = (c: HTMLElement) => c.querySelector('input[type=search]') as HTMLInputElement;

  it('starts empty and quiet', () => {
    const { container } = mount(rna);
    expect([input(container).value, text(container.querySelector('.search .note')), container.querySelector('.results')]).toEqual(['', '', null]);
    expect(text(container)).not.toContain('Working it out…');
  });

  it('searches from 2 characters (spaces aside), once typing pauses', async () => {
    vi.useFakeTimers();
    const { container, fetchMock } = mount(rna);
    await act(() => fireEvent.input(input(container), { target: { value: ' r ' } }));
    expect(text(container.querySelector('.search .note'))).toBe('');
    await act(() => fireEvent.input(input(container), { target: { value: 'ra' } }));
    expect(text(container.querySelector('.search .note'))).toBe('Searching…');
    await act(() => fireEvent.input(input(container), { target: { value: ' rav ' } }));
    await act(async () => { await vi.advanceTimersByTimeAsync(400); });
    expect(searches(fetchMock)).toEqual(['/api/search?q=rav']); // only the last, trimmed
    await waitFor(() => expect(text(container.querySelector('.search .note'))).toBe(''));
    expect(Array.from(container.querySelectorAll('.results li')).map(text)).toEqual([
      'Ravnica Allegiance — Collector Booster $1875.00', 'Ravnica Allegiance — Booster Pack $4.99',
    ]);
    await act(() => fireEvent.input(input(container), { target: { value: 'r' } }));
    expect(container.querySelector('.results')).toBeNull();
  });

  it('shows at most 8 results', async () => {
    const many = Array.from({ length: 12 }, (_, i) => ({ mtgstocksId: i, setName: `Set ${i}`, productType: 'Booster Pack', marketPrice: 1 }));
    vi.stubGlobal('fetch', vi.fn(async () => ({ ok: true, status: 200, json: async () => many })));
    const { container } = render(PackCheck, {});
    await find(container, 'set');
    await waitFor(() => expect(container.querySelectorAll('.results li')).toHaveLength(8));
  });

  it('picks a pack: names it, says it is working, and drops a search still in flight', async () => {
    let answerSearch!: (v: unknown) => void;
    let answerContents!: (v: unknown) => void;
    let searchCalls = 0;
    vi.stubGlobal('fetch', vi.fn((url: string) => {
      if (url.startsWith('/api/search')) {
        return searchCalls++ === 0
          ? Promise.resolve({ ok: true, status: 200, json: async () => [{ mtgstocksId: 7, setName: 'Ravnica Allegiance', productType: 'Collector Booster', marketPrice: 1 }] })
          : new Promise(r => { answerSearch = r; });
      }
      return new Promise(r => { answerContents = r; });
    }));
    const { container } = render(PackCheck, {});
    await find(container, 'rav');
    await waitFor(() => expect(container.querySelector('.results')).not.toBeNull());
    await find(container, 'ravn'); // a second search, still waiting
    await act(() => fireEvent.click(container.querySelector('.results .link')!));
    expect(input(container).value).toBe('Ravnica Allegiance Collector Booster');
    expect(text(container)).toContain('Working it out…');
    expect(container.querySelector('.results')).toBeNull();
    await act(() => answerSearch({ ok: true, status: 200, json: async () => [{ mtgstocksId: 9, setName: 'Late', productType: 'Booster Pack', marketPrice: 1 }] }));
    await act(() => answerContents({ ok: true, status: 200, json: async () => rna }));
    await waitFor(() => expect(container.querySelector('.summary')).not.toBeNull());
    expect(container.querySelector('.results')).toBeNull(); // the late search was dropped
    expect(text(container)).not.toContain('Working it out…');
  });

  it('lays out the breakdown exactly', async () => {
    const { container } = mount({ ...rna, cards: 14.6 });
    await find(container, 'rav');
    await waitFor(() => expect(container.querySelector('.results .link')).not.toBeNull());
    await act(() => fireEvent.click(container.querySelector('.results .link')!));
    await waitFor(() => expect(container.querySelector('.summary')).not.toBeNull());
    expect(text(container.querySelector('.summary__verdict'))).toBe("⚠ you'd pay 13.7× what the cards inside are worth: mostly a collectible premium.");
    expect(Array.from(container.querySelectorAll('.check__h3')).map(text)[0]).toBe('By slot (15 cards)');
    const tables = container.querySelectorAll('.mini');
    const rows = (t: Element) => Array.from(t.querySelectorAll('tr')).map(tr => Array.from(tr.querySelectorAll('td')).map(text));
    expect(rows(tables[0])).toEqual([['3 × rare mythic', '$7.09'], ['2 × foil', '$2.45'], ['7 × common', 'bulk']]);
    expect(text(container.querySelector('.summary .note'))).toContain("Only cards worth $1.00+ count: bulk under that doesn't sell as a single, so it adds nothing.");
    expect(rows(tables[1])).toEqual([
      ['Smothering Tithe1 in 18 packs', '$52.42adds $2.86'], ['Rhythm of the Wild (foil)0.6 per pack', '$4.71adds $2.80'],
    ]);
  });

  it('words a fair pack without the warning sign', async () => {
    const { container } = mount({ ...rna, ratio: 1, premium: false });
    await find(container, 'rav');
    await waitFor(() => expect(container.querySelector('.results .link')).not.toBeNull());
    await act(() => fireEvent.click(container.querySelector('.results .link')!));
    await waitFor(() => expect(text(container.querySelector('.summary__verdict'))).toBe('about what the cards inside are worth.'));
  });

  it("says why a pack's contents couldn't be worked out", async () => {
    const { toast } = await import('../../lib/toast.svelte');
    const err = vi.spyOn(toast, 'error').mockImplementation(() => 0);
    const { container } = mount(null);
    await find(container, 'rav');
    await waitFor(() => expect(container.querySelector('.results .link')).not.toBeNull());
    await act(() => fireEvent.click(container.querySelector('.results .link')!));
    await waitFor(() => expect(err).toHaveBeenCalledWith("Couldn't work out that pack's contents: no pull-rate data for this pack"));
  });
});
