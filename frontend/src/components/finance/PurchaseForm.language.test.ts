import { describe, it, expect, vi, afterEach } from 'vitest';
import { render, fireEvent, act, waitFor } from '../../tests/svelte';
import { type, pendingFetch, sentBody, submit } from '../../tests/forms';
import PurchaseForm from './PurchaseForm.svelte';

afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals(); });

// Final Fantasy collector packs: the English row, plus its Japanese row.
const ff = { name: 'Collector Booster Pack', setName: 'Universes Beyond: Final Fantasy', setCode: 'FIN', productType: 'Collector Booster Pack', mtgstocksId: 8893 };
const packs = [
  { id: 1, ...ff, marketPrice: 165.08 },
  { id: 2, ...ff, language: 'ja', marketPrice: 85.65 },
  { id: 3, setName: 'Aetherdrift', productType: 'Play Booster', mtgstocksId: 200, marketPrice: 5 },
  { id: 4, setName: 'Homemade', productType: 'Cube Pack', mtgstocksId: null },
];
const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });

function mount() {
  const oncreated = vi.fn();
  const onpackadded = vi.fn();
  const r = render(PurchaseForm, { props: { packs, loggedIds: new Set([1, 2, 3, 4]), oncreated, onpackadded } });
  const c = r.container;
  return {
    ...r, oncreated, onpackadded, form: c.querySelector('form')!,
    search: c.querySelector('input[type=search]') as HTMLInputElement,
    lang: c.querySelector('select[aria-label="Language of these packs"]') as HTMLSelectElement,
    paid: c.querySelectorAll<HTMLInputElement>('input[type=number]')[1],
    save: c.querySelector('.btn-save') as HTMLButtonElement,
    hint: () => c.querySelector('.form__hint')!.textContent ?? '',
  };
}

async function pick(m: ReturnType<typeof mount>, text: string) {
  await act(() => fireEvent.focus(m.search));
  const item = Array.from(m.container.querySelectorAll('.picker__item')).find(b => b.textContent?.startsWith(text));
  if (!item) throw new Error(`no pick "${text}"`);
  await act(() => fireEvent.click(item));
}

async function setLang(m: ReturnType<typeof mount>, code: string) {
  m.lang.value = code;
  await act(() => fireEvent.change(m.lang));
}

describe('PurchaseForm language', () => {
  it('offers "as listed" and every language but the catch-all', () => {
    const m = mount();
    const options = Array.from(m.lang.options).map(o => o.value);
    expect(options[0]).toBe('');
    expect(options).toContain('en');
    expect(options).toContain('ja');
    expect(options).not.toContain('other');
    expect(m.lang.value).toBe('');
  });

  it('logs to the same product\'s row in the chosen language when there is one', async () => {
    const { fn, answer } = pendingFetch();
    const m = mount();
    await pick(m, 'Universes Beyond: Final Fantasy — Collector Booster Pack'); // the English row
    await setLang(m, 'ja');
    expect(m.hint()).toContain("this product's Japanese row");
    await type(m.paid, '170');
    expect(await submit(m.form)).toBe(true);
    expect(fn.mock.calls[0][0]).toBe('/api/purchases');
    expect(sentBody(fn)).toMatchObject({ packId: 2, quantity: 1, paidTotal: 170 });
    await answer(json({ id: 9, packId: 2 }, 201));
    await waitFor(() => expect(m.oncreated).toHaveBeenCalled());
    expect(m.lang.value).toBe(''); // back to "as listed" for the next line
  });

  it('logs to the chosen row when its own language is picked', async () => {
    const { fn } = pendingFetch();
    const m = mount();
    await pick(m, 'Aetherdrift');
    await setLang(m, 'en');
    await type(m.paid, '5');
    expect(await submit(m.form)).toBe(true);
    expect(fn.mock.calls[0][0]).toBe('/api/purchases');
    expect(sentBody(fn)).toMatchObject({ packId: 3 });
  });

  it('starts the language row without borrowing the chosen row\'s price', async () => {
    const { fn, answer } = pendingFetch();
    const m = mount();
    await pick(m, 'Aetherdrift');
    await setLang(m, 'de');
    await type(m.paid, '4');
    expect(await submit(m.form)).toBe(true);
    expect(fn.mock.calls[0][0]).toBe('/api/collection');
    const body = sentBody(fn) as Record<string, unknown>;
    expect(body).toMatchObject({ mtgstocksId: 200, setName: 'Aetherdrift', productType: 'Play Booster', language: 'de', paidTotal: 4, weight: 1 });
    expect(body).not.toHaveProperty('marketPrice');
    const added = { id: 7, setName: 'Aetherdrift', productType: 'Play Booster', mtgstocksId: 200, language: 'de', quantity: 0, marketPrice: null };
    await answer(json({ ...added, purchase: { id: 10, packId: 7 } }, 201));
    await waitFor(() => expect(m.onpackadded).toHaveBeenCalledWith(added));
    expect(m.oncreated).toHaveBeenCalledWith({ id: 10, packId: 7 }, false);
  });

  it('lets a gift in another language be valued by the server', async () => {
    pendingFetch();
    const m = mount();
    await act(() => fireEvent.click(m.container.querySelector('.kind__btn:nth-child(2)')!));
    await pick(m, 'Aetherdrift');
    await setLang(m, 'ja');
    // The English market price isn't offered as the Japanese gift's value.
    expect(m.paid.placeholder).not.toContain('market');
    expect(m.save.disabled).toBe(false);
  });

  it('refuses another language for a row with no MTGStocks product', async () => {
    const m = mount();
    await pick(m, 'Homemade');
    await type(m.paid, '3');
    expect(m.save.disabled).toBe(false);
    await setLang(m, 'ja');
    expect(m.save.disabled).toBe(true);
    expect(m.hint()).toContain("isn't linked to an MTGStocks product");
  });

  it('sends the language with a product new to the collection', async () => {
    const product = { mtgstocksId: 11586, name: 'Basic Booster Pack (Japanese)', setName: 'Universes Beyond: Final Fantasy', setCode: 'FIN', productType: 'Basic Booster Pack', marketPrice: 9.53 };
    const fetchMock = vi.fn().mockResolvedValueOnce(json([product])).mockReturnValue(new Promise(() => {}));
    vi.stubGlobal('fetch', fetchMock);
    vi.useFakeTimers();
    const m = mount();
    await act(() => fireEvent.input(m.search, { target: { value: 'basic booster' } }));
    await act(() => vi.advanceTimersByTimeAsync(400));
    vi.useRealTimers();
    await waitFor(() => expect(m.container.textContent).toContain('Basic Booster Pack'));
    const item = Array.from(m.container.querySelectorAll('.picker__item')).find(b => b.textContent?.includes('Basic Booster Pack'))!;
    await act(() => fireEvent.click(item));
    await setLang(m, 'ja');
    await type(m.paid, '10');
    expect(await submit(m.form)).toBe(true);
    const [url, init] = fetchMock.mock.calls[1];
    expect(url).toBe('/api/collection');
    expect(JSON.parse(init.body)).toMatchObject({ mtgstocksId: 11586, language: 'ja', marketPrice: 9.53 });
  });
});
