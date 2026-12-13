import { describe, it, expect, vi } from 'vitest';
import { render, fireEvent, act } from '../../tests/svelte';
import CollectionRow from './CollectionRow.svelte';
import CollectionList from './CollectionList.svelte';
import PackRow from '../weights/PackRow.svelte';
import { ESTIMATE_NOTE } from '../../lib/deals';

const pack: { id: number; productType: string; marketPrice: number | null; quantity: number; cardsPerPack: number; language: string; languages?: string[]; priceEstimated?: boolean } = { id: 1, productType: 'Collector Booster', marketPrice: 165.08, quantity: 6, cardsPerPack: 15, language: 'en' };

const btn = (c: HTMLElement, label: string) =>
  Array.from(c.querySelectorAll('button')).find(b => b.textContent?.trim() === label) as HTMLButtonElement;

function mount(over: Partial<typeof pack> = {}, onLanguage = vi.fn(async () => true)) {
  const r = render(CollectionRow, { props: { pack: { ...pack, ...over }, onQtyChange: vi.fn(), onDelete: vi.fn(), onLanguage } });
  return { ...r, onLanguage };
}

describe('CollectionRow language', () => {
  it('labels foreign packs, not English ones', () => {
    expect(mount().container.querySelector('.pack-row__lang')).toBeNull();
    const ja = mount({ language: 'ja', marketPrice: null }).container;
    expect(ja.querySelector('.pack-row__lang')?.textContent).toBe('Japanese');
    expect(ja.querySelector('.price-val')?.textContent?.trim()).toBe('—');
  });

  it('has no language control for a foreign printing already in its language', () => {
    // Renaissance's German Booster Pack: French and Italian are products of their own.
    expect(btn(mount({ language: 'de', languages: ['de'] }).container, 'Lang')).toBeUndefined();
  });

  it('offers a foreign printing only its own language', async () => {
    // A row marked with the wrong language can still be put back.
    const m = mount({ language: 'fr', languages: ['de'] });
    await act(() => fireEvent.click(btn(m.container, 'Lang')));
    const select = m.container.querySelector('.lang-form select') as HTMLSelectElement;
    expect(Array.from(select.options).map(o => o.value)).toEqual(['de']);
    expect(select.value).toBe('de');
  });

  it('has no language control without a handler', () => {
    const { container } = render(CollectionRow, { props: { pack, onQtyChange: vi.fn(), onDelete: vi.fn() } });
    expect(btn(container, 'Lang')).toBeUndefined();
  });

  it('moves every pack by default, which takes the history along', async () => {
    const m = mount();
    await act(() => fireEvent.click(btn(m.container, 'Lang')));
    const form = m.container.querySelector('.lang-form')!;
    const select = form.querySelector('select') as HTMLSelectElement;
    const qty = form.querySelector('input') as HTMLInputElement;
    expect([select.value, qty.value, qty.max]).toEqual(['ja', '6', '6']);
    expect((select.querySelector('option[value=en]') as HTMLOptionElement).disabled).toBe(true);
    expect(form.textContent).toContain('Its purchases and sales move too.');
    await act(() => fireEvent.submit(form));
    expect(m.onLanguage).toHaveBeenCalledWith(1, 'ja', null);
    expect(m.container.querySelector('.lang-form')).toBeNull(); // closes once done
  });

  it('moves part of the stock, leaving purchases behind', async () => {
    const m = mount();
    await act(() => fireEvent.click(btn(m.container, 'Lang')));
    const form = m.container.querySelector('.lang-form')!;
    const qty = form.querySelector('input') as HTMLInputElement;
    await act(() => fireEvent.input(qty, { target: { value: '2' } }));
    await act(() => fireEvent.change(form.querySelector('select')!, { target: { value: 'de' } }));
    expect(form.textContent).toContain('Only stock moves');
    await act(() => fireEvent.submit(form));
    expect(m.onLanguage).toHaveBeenCalledWith(1, 'de', 2);
  });

  it('refuses a bad count or the same language, and keeps the form open on failure', async () => {
    const m = mount({}, vi.fn(async () => false));
    await act(() => fireEvent.click(btn(m.container, 'Lang')));
    const form = m.container.querySelector('.lang-form')!;
    const qty = form.querySelector('input') as HTMLInputElement;
    const move = btn(m.container, 'Move');
    for (const bad of ['0', '7']) {
      await act(() => fireEvent.input(qty, { target: { value: bad } }));
      expect(move.disabled, bad).toBe(true);
    }
    await act(() => fireEvent.input(qty, { target: { value: '3' } }));
    await act(() => fireEvent.change(form.querySelector('select')!, { target: { value: 'en' } }));
    expect(move.disabled).toBe(true);
    await act(() => fireEvent.submit(form));
    expect(m.onLanguage).not.toHaveBeenCalled();
    await act(() => fireEvent.change(form.querySelector('select')!, { target: { value: 'ja' } }));
    await act(() => fireEvent.submit(form));
    expect(m.onLanguage).toHaveBeenCalledWith(1, 'ja', 3);
    expect(m.container.querySelector('.lang-form')).not.toBeNull();
    await act(() => fireEvent.click(btn(m.container, 'Cancel')));
    expect(m.container.querySelector('.lang-form')).toBeNull();
  });

  it('relabels a row with nothing in stock, and toggles closed from the button', async () => {
    const m = mount({ quantity: 0, language: 'ja' });
    await act(() => fireEvent.click(btn(m.container, 'Lang')));
    const form = m.container.querySelector('.lang-form')!;
    expect(form.querySelector('input')).toBeNull();
    expect((form.querySelector('select') as HTMLSelectElement).value).toBe('en');
    await act(() => fireEvent.submit(form));
    expect(m.onLanguage).toHaveBeenCalledWith(1, 'en', null);
    await act(() => fireEvent.click(btn(m.container, 'Lang')));
    await act(() => fireEvent.click(btn(m.container, 'Lang')));
    expect(m.container.querySelector('.lang-form')).toBeNull();
  });
});

describe('CollectionList language moves', () => {
  const packs = [
    { id: 1, setName: 'Final Fantasy', productType: 'Collector Booster', marketPrice: 165.08, quantity: 6, cardsPerPack: 15, language: 'en', releasedAt: '2025-06-13' },
    { id: 2, setName: 'Final Fantasy', productType: 'Play Booster', marketPrice: 9.8, quantity: 3, cardsPerPack: 14, language: 'en' },
  ];
  const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });

  async function moveVia(container: HTMLElement, rowIndex: number, qty: string | null, lang: string) {
    const row = container.querySelectorAll('.pack-row')[rowIndex];
    await act(() => fireEvent.click(btn(row as HTMLElement, 'Lang')));
    const form = container.querySelector('.lang-form')!;
    if (qty != null) await act(() => fireEvent.input(form.querySelector('input')!, { target: { value: qty } }));
    await act(() => fireEvent.change(form.querySelector('select')!, { target: { value: lang } }));
    await act(() => fireEvent.submit(form));
    await act(() => new Promise(r => setTimeout(r, 0)));
  }
  const rows = (c: HTMLElement) => Array.from(c.querySelectorAll('.pack-row')).map(r =>
    `${r.querySelector('.pack-row__type')?.textContent?.replace(/\s+/g, ' ').trim()} ${r.querySelector('.qty__val')?.textContent} ${r.querySelector('.price-val')?.textContent?.trim()}`);

  it('splits some packs off into the language row the server returns', async () => {
    const fetchMock = vi.fn(async (_url: string, _init?: RequestInit) => json({ ...packs[0], id: 9, language: 'ja', quantity: 2, marketPrice: 85.65, releasedAt: undefined }));
    vi.stubGlobal('fetch', fetchMock);
    const { container } = render(CollectionList, { props: { packs } });
    await moveVia(container, 0, '2', 'ja');
    expect(fetchMock.mock.calls[0][0]).toBe('/api/collection/1/language');
    expect(JSON.parse(fetchMock.mock.calls[0][1]!.body as string)).toEqual({ language: 'ja', quantity: 2 });
    expect(rows(container)).toEqual(expect.arrayContaining([
      'Collector Booster 4 $165.08', 'Collector Booster Japanese 2 $85.65', 'Play Booster 3 $9.80',
    ]));
    vi.unstubAllGlobals();
  });

  it('moves a whole row: it is replaced (or merged away) by what the server returns', async () => {
    const fetchMock = vi.fn(async (_url: string, _init?: RequestInit) => json({ ...packs[1], language: 'ja', marketPrice: null }));
    vi.stubGlobal('fetch', fetchMock);
    const { container } = render(CollectionList, { props: { packs } });
    await moveVia(container, 1, null, 'ja');
    expect(JSON.parse(fetchMock.mock.calls[0][1]!.body as string)).toEqual({ language: 'ja' });
    expect(rows(container)).toEqual(expect.arrayContaining(['Collector Booster 6 $165.08', 'Play Booster Japanese 3 —']));
    expect(rows(container)).toHaveLength(2);

    // Merged into an existing row: the moved row is gone, the other updated.
    fetchMock.mockImplementation(async () => json({ ...packs[1], language: 'ja', quantity: 9, marketPrice: null }));
    await moveVia(container, 0, null, 'ja');
    expect(rows(container)).toEqual(['Play Booster Japanese 9 —']);
    vi.unstubAllGlobals();
  });

  it('keeps everything as it was when the server refuses', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response('not enough packs in stock', { status: 409 })));
    const { container } = render(CollectionList, { props: { packs } });
    await moveVia(container, 0, '2', 'ja');
    expect(rows(container)).toEqual(['Collector Booster 6 $165.08', 'Play Booster 3 $9.80']);
    expect(container.querySelector('.lang-form')).not.toBeNull();
    vi.unstubAllGlobals();
  });
});

describe('estimated prices', () => {
  it('marks an estimate with an asterisk and says why', () => {
    const price = mount({ language: 'ja', marketPrice: 7.84, priceEstimated: true }).container.querySelector('.price-val')!;
    expect(price.textContent?.trim()).toBe('$7.84*');
    expect(price.getAttribute('title')).toBe(ESTIMATE_NOTE);
    const real = mount().container.querySelector('.price-val')!;
    expect(real.textContent?.trim()).toBe('$165.08');
    expect(real.hasAttribute('title')).toBe(false);
  });

  it('marks it on the weights page too', () => {
    const row = (over: Record<string, unknown>) => render(PackRow, { props: {
      pack: { id: 1, productType: 'Booster Pack', marketPrice: 8.09, quantity: 2, cardsPerPack: 15, ...over },
      odds: 10, multiplier: 1, onMultChange: vi.fn() } }).container.querySelector('.pack-row__price')!;
    expect(row({ priceEstimated: true }).textContent?.trim()).toBe('$8.09*');
    expect(row({ priceEstimated: true }).getAttribute('title')).toBe(ESTIMATE_NOTE);
    expect(row({}).textContent?.trim()).toBe('$8.09');
  });
});
