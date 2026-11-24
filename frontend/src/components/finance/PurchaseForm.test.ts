import { describe, it, expect, vi, afterEach } from 'vitest';
import { render, fireEvent, act, waitFor } from '../../tests/svelte';
import { field, type, pendingFetch, sentBody, submit } from '../../tests/forms';
import { toast } from '../../lib/toast.svelte';
import { localToday } from '../../lib/purchases';
import PurchaseForm from './PurchaseForm.svelte';

afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals(); });

const packs = [
  { id: 1, setName: 'Bloomburrow', productType: 'Play Booster', mtgstocksId: 100 },
  { id: 2, setName: 'Aetherdrift', productType: 'Play Booster', mtgstocksId: 200 },
];
const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });

function mount(loggedIds = new Set([1])) {
  const oncreated = vi.fn();
  const onpackadded = vi.fn();
  const r = render(PurchaseForm, { props: { packs, loggedIds, oncreated, onpackadded } });
  const c = r.container;
  const nums = c.querySelectorAll<HTMLInputElement>('input[type=number]');
  return {
    ...r, oncreated, onpackadded, form: c.querySelector('form')!,
    search: c.querySelector('input[type=search]') as HTMLInputElement,
    qty: nums[0], paid: nums[1], fees: nums[2], date: field(c, 'Date'),
    stock: c.querySelector('.check input') as HTMLInputElement,
    save: c.querySelector('.btn-save') as HTMLButtonElement,
  };
}

async function pick(m: ReturnType<typeof mount>, text: string) {
  await act(() => fireEvent.focus(m.search));
  const item = Array.from(m.container.querySelectorAll('.picker__item')).find(b => b.textContent?.startsWith(text));
  if (!item) throw new Error(`no pick "${text}"`);
  await act(() => fireEvent.click(item));
}

describe('PurchaseForm', () => {
  it('needs a pack, a price of $0 or more, fees of $0 or more and a date', async () => {
    const m = mount();
    expect(m.save.disabled).toBe(true); // nothing picked
    await pick(m, 'Bloomburrow');
    await type(m.paid, '0');
    expect(m.save.disabled).toBe(false);
    for (const [input, bad, good] of [['qty', '0', '1'], ['paid', '-1', '4'], ['paid', '', '4'], ['fees', '-1', '0'], ['date', '', '2026-11-13']] as const) {
      await type(m[input], bad);
      expect(m.save.disabled, `${input} ${bad}`).toBe(true);
      await type(m[input], good);
      expect(m.save.disabled, `${input} ${good}`).toBe(false);
    }
    expect(m.date.max).toBe(localToday());
    expect(m.save.textContent).toBe('Log purchase');
  });

  it('logs a collection pack, then clears all but the date for the next line', async () => {
    const show = vi.spyOn(toast, 'show');
    const { fn, answer } = pendingFetch();
    const m = mount();
    await pick(m, 'Bloomburrow');
    await type(m.qty, '2');
    await type(m.paid, '33.55');
    await type(m.fees, '5.55');
    await type(m.date, '2026-11-13');
    await act(() => fireEvent.click(m.stock));
    expect(await submit(m.form)).toBe(true);
    expect(fn.mock.calls[0][0]).toBe('/api/purchases');
    expect(fn.mock.calls[0][1]?.method).toBe('POST');
    expect(sentBody(fn)).toEqual({ packId: 1, quantity: 2, paidTotal: 33.55, fees: 5.55, purchasedOn: '2026-11-13', addToStock: true });
    expect([m.save.textContent, m.save.disabled]).toEqual(['Saving…', true]);

    const created = { id: 5, packId: 1 };
    await answer(json(created, 201));
    await waitFor(() => expect(m.oncreated).toHaveBeenCalledWith(created, true));
    expect(show).toHaveBeenCalledWith('Purchase logged', 'success');
    expect([m.search.value, m.qty.value, m.paid.value, m.fees.value, m.date.value]).toEqual(['', '1', '', '', '2026-11-13']);
    expect(m.save.textContent).toBe('Log purchase');
  });

  it('adds a pack from the catalog together with its purchase', async () => {
    const product = { mtgstocksId: 13300, name: 'Booster Pack', setName: 'Mystery Booster: Commander Edition', setCode: 'MBC', productType: 'Booster Pack', marketPrice: 27.92 };
    const added = { id: 9, setName: product.setName, productType: product.productType, mtgstocksId: 13300, quantity: 0, marketPrice: 27.92 };
    const bought = { id: 6, packId: 9 };
    const fetchMock = vi.fn(async (url: string, _init?: RequestInit) => (url.startsWith('/api/search') ? json([product]) : json({ ...added, purchase: bought }, 201)));
    vi.stubGlobal('fetch', fetchMock);
    const m = mount();
    await type(m.search, 'mystery');
    await waitFor(() => expect(m.container.textContent).toContain('Mystery Booster: Commander Edition — Booster Pack'), { timeout: 2000 });
    await pick(m, 'Mystery Booster');
    await type(m.paid, '57.19');
    await submit(m.form);
    await waitFor(() => expect(m.oncreated).toHaveBeenCalledWith(bought, false));
    const [url, init] = fetchMock.mock.calls.at(-1)!;
    expect([url, init?.method]).toEqual(['/api/collection', 'POST']);
    expect(JSON.parse(init?.body as string)).toEqual({
      mtgstocksId: 13300, name: 'Booster Pack', setName: product.setName, setCode: 'MBC', productType: 'Booster Pack',
      marketPrice: 27.92, weight: 1, quantity: 1, paidTotal: 57.19, fees: 0, purchasedOn: localToday(), addToStock: false,
    });
    expect(m.onpackadded).toHaveBeenCalledWith(added);
  });

  it('keeps the form and says why when logging fails', async () => {
    const err = vi.spyOn(toast, 'error');
    vi.stubGlobal('fetch', vi.fn(async () => new Response('bad', { status: 400 })));
    const m = mount();
    await pick(m, 'Bloomburrow');
    await type(m.paid, '4');
    await submit(m.form);
    await waitFor(() => expect(err).toHaveBeenCalledWith('Failed to log purchase: bad'));
    expect(m.oncreated).not.toHaveBeenCalled();
    expect([m.paid.value, m.save.textContent]).toEqual(['4', 'Log purchase']);
  });

  it('says why adding a new pack failed, and logs nothing without a purchase back', async () => {
    const err = vi.spyOn(toast, 'error');
    const product = { mtgstocksId: 7, name: 'Booster Pack', setName: 'Alpha', setCode: 'LEA', productType: 'Booster Pack', marketPrice: null };
    let reply = new Response('down', { status: 500 });
    vi.stubGlobal('fetch', vi.fn(async (url: string) => (url.startsWith('/api/search') ? json([product]) : reply)));
    const m = mount();
    await type(m.search, 'alpha');
    await waitFor(() => expect(m.container.textContent).toContain('Alpha — Booster Pack'), { timeout: 2000 });
    await pick(m, 'Alpha');
    await type(m.paid, '900');
    await submit(m.form);
    await waitFor(() => expect(err).toHaveBeenCalledWith('Failed to add pack: down'));
    expect(m.onpackadded).not.toHaveBeenCalled();

    reply = json({ id: 3, setName: 'Alpha', productType: 'Booster Pack', quantity: 0, marketPrice: null }, 201); // no purchase in it
    await submit(m.form);
    await waitFor(() => expect(m.onpackadded).toHaveBeenCalled());
    expect(m.oncreated).not.toHaveBeenCalled();
  });

  it('logs nothing for an empty reply', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(null, { status: 204 })));
    const m = mount();
    await pick(m, 'Bloomburrow');
    await type(m.paid, '4');
    await submit(m.form);
    await waitFor(() => expect(m.save.textContent).toBe('Log purchase'));
    expect(m.oncreated).not.toHaveBeenCalled();
  });

  it('counts the pack types with no price yet', () => {
    const hint = (ids: number[]) => mount(new Set(ids)).container.querySelector('.form__hint strong')?.textContent ?? null;
    expect(hint([1, 2])).toBeNull();
    expect(hint([1])).toBe('1 pack type with no price yet.');
    expect(hint([])).toBe('2 pack types with no price yet.');
  });
});
