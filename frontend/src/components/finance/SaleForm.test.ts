import { describe, it, expect, vi, afterEach } from 'vitest';
import { render, fireEvent, act, waitFor } from '../../tests/svelte';
import { field, type, button, pendingFetch, sentBody, submit } from '../../tests/forms';
import { toast } from '../../lib/toast.svelte';
import { localToday } from '../../lib/purchases';
import SaleForm from './SaleForm.svelte';

afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals(); });

const packs = [
  { id: 1, setName: 'Bloomburrow', productType: 'Play Booster', quantity: 5 },
  { id: 2, setName: 'Aetherdrift', productType: 'Play Booster', quantity: 0 },
];

function mount(costOf?: (packId: number) => { avg: number; costed: number } | null) {
  const oncreated = vi.fn();
  const r = render(SaleForm, { props: { packs, oncreated, ...(costOf ? { costOf } : {}) } });
  const c = r.container;
  const nums = c.querySelectorAll<HTMLInputElement>('input[type=number]');
  return {
    ...r, oncreated, form: c.querySelector('form')!,
    search: c.querySelector('input[type=search]') as HTMLInputElement,
    qty: nums[0], price: nums[1], fees: nums[2], shipping: nums[3], date: field(c, 'Date'),
    net: () => c.querySelector('.form__net')?.textContent?.replace(/\s+/g, ' ').trim() ?? null,
    save: c.querySelector('.btn-save') as HTMLButtonElement,
    hint: () => c.querySelector('.form__hint strong')?.textContent ?? null,
  };
}

async function pickBloomburrow(m: ReturnType<typeof mount>) {
  await act(() => fireEvent.focus(m.search));
  const items = Array.from(m.container.querySelectorAll('.picker__item'));
  expect(items.map(i => i.textContent)).toEqual(['Bloomburrow — Play Booster (5 in stock)']); // only packs in stock
  await act(() => fireEvent.click(items[0]));
}

describe('SaleForm', () => {
  it('sells at most what is in stock, at $0 or more, with fees of $0 or more and a date', async () => {
    const m = mount();
    expect(m.save.disabled).toBe(true);
    expect(m.qty.max).toBe(''); // no pack: no limit shown
    await pickBloomburrow(m);
    await type(m.price, '0');
    expect(m.save.disabled).toBe(false);
    expect(m.qty.max).toBe('5');
    await type(m.qty, '5');
    expect([m.save.disabled, m.hint()]).toEqual([false, null]);
    await type(m.qty, '6');
    expect([m.save.disabled, m.hint()]).toEqual([true, 'Only 5 in stock.']);
    for (const [input, bad, good] of [['qty', '0', '1'], ['price', '-1', '4'], ['price', '', '4'], ['fees', '-1', '0'], ['shipping', '-1', '0'], ['date', '', '2026-11-13']] as const) {
      await type(m[input], bad);
      expect(m.save.disabled, `${input} ${bad}`).toBe(true);
      await type(m[input], good);
      expect(m.save.disabled, `${input} ${good}`).toBe(false);
    }
    expect([m.date.max, m.fees.placeholder, m.shipping.placeholder, m.save.textContent]).toEqual([localToday(), 'e.g. TCG fee', 'you paid', 'Record sale']);
  });

  it('records a sale, then clears all but the date', async () => {
    const show = vi.spyOn(toast, 'show');
    const { fn, answer } = pendingFetch();
    const m = mount();
    await pickBloomburrow(m);
    await type(m.qty, '2');
    await type(m.price, '12');
    await type(m.fees, '1.5');
    await type(m.shipping, '0.75');
    await type(m.date, '2026-11-10');
    expect(await submit(m.form)).toBe(true);
    expect([fn.mock.calls[0][0], fn.mock.calls[0][1]?.method]).toEqual(['/api/sales', 'POST']);
    expect(sentBody(fn)).toEqual({ packId: 1, quantity: 2, saleTotal: 12, fees: 1.5, shipping: 0.75, soldOn: '2026-11-10' });
    expect([m.save.textContent, m.save.disabled]).toEqual(['Saving…', true]);
    const created = { id: 3, packId: 1 };
    await answer(new Response(JSON.stringify(created), { status: 201 }));
    await waitFor(() => expect(m.oncreated).toHaveBeenCalledWith(created));
    expect(show).toHaveBeenCalledWith('Sale recorded', 'success');
    expect([m.search.value, m.qty.value, m.price.value, m.fees.value, m.shipping.value, m.date.value]).toEqual(['', '1', '', '', '', '2026-11-10']);
  });

  it('sends a per-pack price as such, and no fees as $0', async () => {
    const { fn } = pendingFetch();
    const m = mount();
    await pickBloomburrow(m);
    await act(() => fireEvent.click(button(m.container, 'Each')));
    await type(m.price, '6');
    await submit(m.form);
    expect(sentBody(fn)).toEqual({ packId: 1, quantity: 1, salePrice: 6, fees: 0, shipping: 0, soldOn: localToday() });
  });

  it('keeps the form and says why when recording fails; an empty reply records nothing', async () => {
    const err = vi.spyOn(toast, 'error');
    vi.stubGlobal('fetch', vi.fn(async () => new Response('not enough stock', { status: 409 })));
    const m = mount();
    await pickBloomburrow(m);
    await type(m.price, '12');
    await submit(m.form);
    await waitFor(() => expect(err).toHaveBeenCalledWith('Failed to record sale: not enough stock'));
    expect([m.price.value, m.save.textContent]).toEqual(['12', 'Record sale']);

    vi.stubGlobal('fetch', vi.fn(async () => new Response(null, { status: 204 })));
    await submit(m.form);
    await waitFor(() => expect(m.save.textContent).toBe('Record sale'));
    expect(m.oncreated).not.toHaveBeenCalled();
    expect(m.price.value).toBe('12');
  });

  it('sends nothing while invalid', async () => {
    const fetchMock = vi.fn();
    vi.stubGlobal('fetch', fetchMock);
    const m = mount();
    await submit(m.form);
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it('shows the net after the fee and shipping, and the profit against the average cost', async () => {
    const m = mount(id => (id === 1 ? { avg: 4, costed: 3 } : null));
    expect(m.net()).toBeNull();
    await pickBloomburrow(m);
    await type(m.qty, '2');
    await type(m.price, '30');
    expect(m.net()).toBe('net $30.00 · +$22.00 profit');
    await type(m.fees, '3.98');
    await type(m.shipping, '1.25');
    expect(m.net()).toBe('net $24.77 · +$16.77 profit');
    await act(() => fireEvent.click(button(m.container, 'Each')));
    await type(m.price, '5');
    expect(m.net()).toBe('net $4.77 · −$3.23 profit');
    expect(m.container.querySelector('.form__net .tone--bad')).not.toBeNull();
    // More packs than have a logged cost: no profit to show.
    await type(m.qty, '4');
    expect(m.net()).toBe('net $14.77');
  });

  it('shows no profit without a logged cost', async () => {
    const m = mount();
    await pickBloomburrow(m);
    await type(m.price, '10');
    expect(m.net()).toBe('net $10.00');
  });
});
