import { describe, it, expect, vi, afterEach } from 'vitest';
import { render, fireEvent, act, waitFor } from '../../tests/svelte';
import { field, type, button, pendingFetch, sentBody, submit } from '../../tests/forms';
import { toast } from '../../lib/toast.svelte';
import { localToday, type Purchase } from '../../lib/purchases';
import PurchaseEdit from './PurchaseEdit.svelte';

afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals(); });

const purchase: Purchase = {
  id: 4, packId: 1, setName: 'Homelands', productType: 'Booster Pack', quantity: 2,
  totalPrice: 33.55, fees: 0, unitPrice: 16.78, currentPrice: 14, purchasedOn: '2026-11-13',
};

function mount(over: Partial<Purchase> = {}) {
  const onsaved = vi.fn();
  const oncancel = vi.fn();
  const r = render(PurchaseEdit, { props: { purchase: { ...purchase, ...over }, onsaved, oncancel } });
  const c = r.container;
  return {
    ...r, onsaved, oncancel,
    qty: field(c, 'Qty'), paid: c.querySelector('.price__input') as HTMLInputElement, fees: field(c, 'Tax'),
    date: field(c, 'Date'), save: c.querySelector('.btn-save') as HTMLButtonElement, form: c.querySelector('form')!,
  };
}

describe('PurchaseEdit', () => {
  it('starts from the saved purchase, as a total, no later than today', () => {
    const m = mount();
    expect([m.qty.value, m.paid.value, m.fees.value, m.date.value]).toEqual(['2', '33.55', '', '2026-11-13']);
    expect(m.fees.placeholder).toBe('incl. above');
    expect(m.date.max).toBe(localToday());
    expect(mount({ fees: 5.55 }).fees.value).toBe('5.55');
  });

  it('needs a pack, a price of $0 or more, fees of $0 or more and a date', async () => {
    for (const [input, bad, good] of [['qty', '0', '1'], ['paid', '-1', '0'], ['paid', '', '0'], ['fees', '-0.5', '0'], ['date', '', '2026-10-01']] as const) {
      const m = mount();
      await type(m[input], bad);
      expect(m.save.disabled, `${input} ${bad}`).toBe(true);
      await type(m[input], good);
      expect(m.save.disabled, `${input} ${good}`).toBe(false);
      m.unmount();
    }
  });

  it('PUTs the purchase as a total, showing it is saving, and hands it back', async () => {
    const { fn, answer } = pendingFetch();
    const m = mount();
    await type(m.fees, '5.55');
    expect(await submit(m.form)).toBe(true);
    expect(fn.mock.calls[0][0]).toBe('/api/purchases/4');
    expect(fn.mock.calls[0][1]?.method).toBe('PUT');
    expect(sentBody(fn)).toEqual({ quantity: 2, paidTotal: 33.55, fees: 5.55, purchasedOn: '2026-11-13' });
    expect([m.save.textContent, m.save.disabled]).toEqual(['Saving…', true]);
    await submit(m.form);
    expect(fn).toHaveBeenCalledTimes(1);
    await answer(new Response(JSON.stringify({ ...purchase, fees: 5.55 }), { status: 200 }));
    await waitFor(() => expect(m.onsaved).toHaveBeenCalledWith({ ...purchase, fees: 5.55 }));
    expect([m.save.textContent, m.save.disabled]).toEqual(['Save', false]);
  });

  it('sends a per-pack price as such, and no fees as $0', async () => {
    const { fn } = pendingFetch();
    const m = mount();
    await act(() => fireEvent.click(button(m.container, 'Each')));
    await type(m.paid, '14');
    await submit(m.form);
    expect(sentBody(fn)).toEqual({ quantity: 2, paidPrice: 14, fees: 0, purchasedOn: '2026-11-13' });
  });

  it('says why saving failed, and hands back nothing then or for an empty reply', async () => {
    const err = vi.spyOn(toast, 'error');
    vi.stubGlobal('fetch', vi.fn(async () => new Response('bad date', { status: 400 })));
    const m = mount();
    await submit(m.form);
    await waitFor(() => expect(err).toHaveBeenCalledWith('Failed to save: bad date'));
    expect(m.onsaved).not.toHaveBeenCalled();
    expect(m.save.textContent).toBe('Save');
    m.unmount();

    vi.stubGlobal('fetch', vi.fn(async () => new Response(null, { status: 204 })));
    const e = mount();
    await submit(e.form);
    await waitFor(() => expect(e.save.textContent).toBe('Save'));
    expect(e.onsaved).not.toHaveBeenCalled();
  });

  it('sends nothing while invalid, and cancels', async () => {
    const fetchMock = vi.fn();
    vi.stubGlobal('fetch', fetchMock);
    const m = mount();
    await type(m.qty, '0');
    await submit(m.form);
    expect(fetchMock).not.toHaveBeenCalled();
    await act(() => fireEvent.click(button(m.container, 'Cancel')));
    expect(m.oncancel).toHaveBeenCalled();
  });
});
