import { describe, it, expect, vi, afterEach } from 'vitest';
import { render, fireEvent, act, waitFor } from '../../tests/svelte';
import { field, type, button, pendingFetch, sentBody, submit } from '../../tests/forms';
import { toast } from '../../lib/toast.svelte';
import type { Purchase } from '../../lib/purchases';
import PurchaseForm from './PurchaseForm.svelte';
import PurchaseEdit from './PurchaseEdit.svelte';
import Finance from './Finance.svelte';

afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals(); });

const text = (el: Element | null | undefined) => el?.textContent?.replace(/\s+/g, ' ').trim() ?? '';

describe('PurchaseForm gifts', () => {
  const packs = [
    { id: 1, setName: 'Duskmourn', productType: 'Play Booster', mtgstocksId: 100, marketPrice: 6.5 },
    { id: 2, setName: 'Foundations', productType: 'Play Booster', mtgstocksId: 200, marketPrice: null, language: 'ja' },
  ];

  function mount() {
    const oncreated = vi.fn();
    const r = render(PurchaseForm, { props: { packs, loggedIds: new Set<number>(), oncreated, onpackadded: vi.fn() } });
    const c = r.container;
    return {
      ...r, oncreated, c, form: c.querySelector('form')!,
      search: c.querySelector('input[type=search]') as HTMLInputElement,
      qty: field(c, 'Qty'), value: c.querySelector('.price__input') as HTMLInputElement,
      save: c.querySelector('.btn-save') as HTMLButtonElement,
    };
  }
  async function pick(m: ReturnType<typeof mount>, label: string) {
    await act(() => fireEvent.focus(m.search));
    const item = Array.from(m.c.querySelectorAll('.picker__item')).find(b => b.textContent?.startsWith(label));
    await act(() => fireEvent.click(item!));
  }

  it('logs a gift at market value without tax & shipping', async () => {
    const show = vi.spyOn(toast, 'show');
    const { fn, answer } = pendingFetch();
    const m = mount();
    await act(() => fireEvent.click(button(m.c, 'Gift')));
    expect(() => field(m.c, 'Tax')).toThrow(); // no tax & shipping for a gift
    expect(m.save.textContent).toBe('Log gift');
    await pick(m, 'Duskmourn');
    await type(m.qty, '3');
    expect(m.value.placeholder).toBe('market $19.50');
    expect(m.save.disabled).toBe(false); // no value typed: the market price
    expect(await submit(m.form)).toBe(true);
    expect(sentBody(fn)).toMatchObject({ packId: 1, quantity: 3, gift: true, addToStock: false });
    expect(sentBody(fn)).not.toHaveProperty('paidTotal');
    expect(sentBody(fn)).not.toHaveProperty('fees');
    await answer(new Response(JSON.stringify({ id: 5, packId: 1, kind: 'gift' }), { status: 201 }));
    await waitFor(() => expect(show).toHaveBeenCalledWith('Gift logged', 'success'));
  });

  it('needs a typed value for a pack with no market price, and sends it', async () => {
    const { fn } = pendingFetch();
    const m = mount();
    await act(() => fireEvent.click(button(m.c, 'Gift')));
    await pick(m, 'Foundations — Play Booster (Japanese)');
    expect(m.save.disabled).toBe(true);
    expect(text(m.c.querySelector('.form__hint'))).toContain("type what it's worth");
    await type(m.value, '4');
    expect(m.save.disabled).toBe(false);
    await submit(m.form);
    expect(sentBody(fn)).toMatchObject({ packId: 2, paidTotal: 4, gift: true });
    // Back to buying: a price is required again.
    await act(() => fireEvent.click(button(m.c, 'Buying')));
    await type(m.value, '');
    expect(m.save.disabled).toBe(true);
  });
});

describe('PurchaseEdit gifts and languages', () => {
  const gift: Purchase = {
    id: 4, packId: 1, setName: 'Duskmourn', productType: 'Play Booster', quantity: 2, kind: 'gift',
    totalPrice: 13, fees: 0, unitPrice: 6.5, currentPrice: 6.5, purchasedOn: '2026-12-01', language: 'en',
  };
  function mount(over: Partial<Purchase> = {}, siblings: { id: number; language?: string }[] = []) {
    const onsaved = vi.fn();
    const r = render(PurchaseEdit, { props: { purchase: { ...gift, ...over }, siblings, onsaved, oncancel: vi.fn() } });
    return { ...r, c: r.container, form: r.container.querySelector('form')! };
  }

  it('keeps a gift a gift, with no tax & shipping', async () => {
    const { fn } = pendingFetch();
    const m = mount();
    expect(() => field(m.c, 'Tax')).toThrow();
    expect(button(m.c, 'Gift').getAttribute('aria-pressed')).toBe('true');
    await submit(m.form);
    expect(sentBody(fn)).toEqual({ quantity: 2, paidTotal: 13, fees: 0, purchasedOn: '2026-12-01' });
  });

  it('turns a purchase into a gift', async () => {
    const { fn } = pendingFetch();
    const m = mount({ kind: 'purchase', fees: 1 });
    await act(() => fireEvent.click(button(m.c, 'Gift')));
    await submit(m.form);
    expect(sentBody(fn)).toEqual({ quantity: 2, paidTotal: 13, fees: 0, purchasedOn: '2026-12-01', kind: 'gift' });
  });

  it('moves a purchase to the same product in another language', async () => {
    const { fn } = pendingFetch();
    const m = mount({ kind: 'purchase' }, [{ id: 7, language: 'ja' }]);
    const lang = field(m.c, 'Language') as unknown as HTMLSelectElement;
    expect(Array.from(lang.options).map(o => o.textContent)).toEqual(['English', 'Japanese']);
    await act(() => fireEvent.change(lang, { target: { value: '7' } }));
    await submit(m.form);
    expect(sentBody(fn)).toMatchObject({ packId: 7 });
    expect(() => field(mount().c, 'Language')).toThrow(); // no other language rows: no choice
  });
});

describe('Finance with gifts', () => {
  const bought: Purchase = {
    id: 1, packId: 1, setName: 'Duskmourn', productType: 'Play Booster', quantity: 10, kind: 'purchase',
    totalPrice: 40, fees: 0, unitPrice: 4, currentPrice: 6.5, purchasedOn: '2026-10-01',
  };
  const gift: Purchase = {
    id: 2, packId: 2, setName: 'Foundations', productType: 'Play Booster', quantity: 3, kind: 'gift', language: 'ja',
    totalPrice: 15, fees: 0, unitPrice: 5, currentPrice: 5, purchasedOn: '2026-12-01',
  };
  const packs = [
    { id: 1, setName: 'Duskmourn', productType: 'Play Booster', quantity: 10, marketPrice: 6.5, mtgstocksId: 100 },
    { id: 2, setName: 'Foundations', productType: 'Play Booster', quantity: 0, marketPrice: 5, mtgstocksId: 200, language: 'ja' },
  ];
  const setup = () => render(Finance, { props: { purchases: [bought, gift], disposals: [], packs, canEdit: true } });

  it('shows a gift as a gift: its value as its cost, no deal verdict, not money spent', () => {
    const { container } = setup();
    const row = Array.from(container.querySelectorAll('.log__item')).find(li => li.querySelector('.tag--gift'))!;
    expect(text(row.querySelector('.log__name'))).toBe('Foundations Play Booster Japanese');
    expect(text(row.querySelector('.log__nums'))).toBe('$15.00 at market for 3 packs ($5.00 each) · its cost market $5.00');
    expect(text(container.querySelector('.invested'))).toContain('All purchases: $40.00 for 10 packs.');
    expect(text(container.querySelector('.invested'))).toContain('Gifts: 3 packs worth $15.00 at market when received (their cost).');
  });

  it('counts opened gifts as no loss and no money spent', () => {
    const { container } = setup();
    const cards = Array.from(container.querySelectorAll('.card'));
    const opened = cards.find(c => text(c.querySelector('.card__label')) === 'Opened or given away')!;
    expect(text(opened.querySelector('.card__value'))).toBe('$0.00');
    expect(text(opened.querySelector('.card__sub'))).toContain('Not a loss; gifts among them, worth $15.00, cost nothing');
    const realized = cards.find(c => text(c.querySelector('.card__label')) === 'Realized')!;
    expect(text(realized.querySelector('.card__value'))).toBe('+$0.00');
    const holding = Array.from(container.querySelectorAll('.holdings tbody tr')).find(tr => tr.textContent?.includes('Foundations'))!;
    expect(text(holding.querySelector('.holdings__detail'))).toBe('3 gifted · 3 opened or given away');
  });
});
