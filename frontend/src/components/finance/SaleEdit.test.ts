import { describe, it, expect, vi, afterEach } from 'vitest';
import { render, fireEvent, act, waitFor } from '../../tests/svelte';
import { field, type, button, pendingFetch, sentBody, submit } from '../../tests/forms';
import { toast } from '../../lib/toast.svelte';
import { localToday } from '../../lib/purchases';
import type { Disposal } from '../../lib/portfolio';
import SaleEdit from './SaleEdit.svelte';

afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals(); });

const sale: Disposal = {
  id: 9, packId: 1, setName: 'Bloomburrow', productType: 'Play Booster', kind: 'sale', draftId: null,
  quantity: 3, proceeds: 15, marketValue: 18, fees: 0, disposedOn: '2026-11-01',
};

function mount(over: Partial<Disposal> = {}) {
  const onsaved = vi.fn();
  const oncancel = vi.fn();
  const r = render(SaleEdit, { props: { sale: { ...sale, ...over }, onsaved, oncancel } });
  const c = r.container;
  return {
    ...r, onsaved, oncancel,
    qty: field(c, 'Qty'), price: c.querySelector('.price__input') as HTMLInputElement, fees: field(c, 'Marketplace fee'), shipping: field(c, 'Shipping'),
    date: field(c, 'Date'), save: c.querySelector('.btn-save') as HTMLButtonElement, form: c.querySelector('form')!,
  };
}

describe('SaleEdit', () => {
  it('starts from the saved sale, as a total, no later than today', () => {
    const m = mount();
    expect([m.qty.value, m.price.value, m.fees.value, m.date.value]).toEqual(['3', '15', '', '2026-11-01']);
    expect(m.date.max).toBe(localToday());
    expect(m.save.disabled).toBe(false);
    expect(mount({ fees: 1.5 }).fees.value).toBe('1.5');
    expect(mount({ shipping: 1.1 }).shipping.value).toBe('1.1');
  });

  it('needs a pack, a price of $0 or more, fees of $0 or more and a date', async () => {
    for (const [input, bad, good] of [['qty', '0', '1'], ['price', '-1', '0'], ['price', '', '0'], ['fees', '-0.5', '0'], ['shipping', '-1', '0'], ['date', '', '2026-10-01']] as const) {
      const m = mount();
      await type(m[input], bad);
      expect(m.save.disabled, `${input} ${bad}`).toBe(true);
      await type(m[input], good);
      expect(m.save.disabled, `${input} ${good}`).toBe(false);
      m.unmount();
    }
  });

  it('PUTs the sale as a total, showing it is saving, and hands it back', async () => {
    const { fn, answer } = pendingFetch();
    const m = mount();
    await type(m.fees, '2');
    await type(m.shipping, '1.25');
    expect(await submit(m.form)).toBe(true);
    expect(fn.mock.calls[0][0]).toBe('/api/sales/9');
    expect(fn.mock.calls[0][1]?.method).toBe('PUT');
    expect(sentBody(fn)).toEqual({ quantity: 3, saleTotal: 15, fees: 2, shipping: 1.25, soldOn: '2026-11-01' });
    expect([m.save.textContent, m.save.disabled]).toEqual(['Saving…', true]);
    await submit(m.form);
    expect(fn).toHaveBeenCalledTimes(1);
    await answer(new Response(JSON.stringify({ ...sale, proceeds: 16 }), { status: 200 }));
    await waitFor(() => expect(m.onsaved).toHaveBeenCalledWith({ ...sale, proceeds: 16 }));
    expect([m.save.textContent, m.save.disabled]).toEqual(['Save', false]);
  });

  it('sends a per-pack price as such, and no fees as $0', async () => {
    const { fn } = pendingFetch();
    const m = mount();
    await act(() => fireEvent.click(button(m.container, 'Each')));
    await type(m.price, '5.5');
    await submit(m.form);
    expect(sentBody(fn)).toEqual({ quantity: 3, salePrice: 5.5, fees: 0, shipping: 0, soldOn: '2026-11-01' });
  });

  it('says why saving failed, and hands back nothing then or for an empty reply', async () => {
    const err = vi.spyOn(toast, 'error');
    vi.stubGlobal('fetch', vi.fn(async () => new Response('too many packs', { status: 400 })));
    const m = mount();
    await submit(m.form);
    await waitFor(() => expect(err).toHaveBeenCalledWith('Failed to save: too many packs'));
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
