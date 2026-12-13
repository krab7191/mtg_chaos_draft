import { describe, it, expect, beforeEach, vi, afterEach } from 'vitest';
import { render, fireEvent, act, waitFor } from '../../tests/svelte';
import Finance from './Finance.svelte';
import { toast } from '../../lib/toast.svelte';
import type { Purchase } from '../../lib/purchases';
import type { Disposal } from '../../lib/portfolio';

// 30 Bloomburrow bought for $121.50 + $10.68 fees ($4.05 a pack); 18 drafted
// for $60 (cost $72.90: −$12.90), 2 sold for $12 − $1 ($8.10: +$2.90); 12 in
// stock, 10 of them costed. Aetherdrift: 3 in stock, never bought, no price.
const packs = [
  { id: 1, setName: 'Bloomburrow', productType: 'Play Booster', quantity: 12, marketPrice: 5 },
  { id: 3, setName: 'Aetherdrift', productType: 'Play Booster', quantity: 3, marketPrice: null },
  { id: 4, setName: 'Aetherdrift', productType: 'Collector Booster', quantity: 0, marketPrice: 20 },
];
const buy: Purchase = {
  id: 10, packId: 1, setName: 'Bloomburrow', productType: 'Play Booster', quantity: 30,
  totalPrice: 132.18, fees: 10.68, unitPrice: 4.406, currentPrice: 5, purchasedOn: '2026-10-01',
};
const draft: Disposal = {
  id: 20, packId: 1, setName: 'Bloomburrow', productType: 'Play Booster', kind: 'draft', draftId: 7,
  quantity: 18, proceeds: 60, marketValue: 90, fees: 0, disposedOn: '2026-11-12',
};
const sale: Disposal = {
  id: 21, packId: 1, setName: 'Bloomburrow', productType: 'Play Booster', kind: 'sale', draftId: null,
  quantity: 2, proceeds: 12, marketValue: null, fees: 1, disposedOn: '2026-11-13',
};

const text = (el: Element | null | undefined) => el?.textContent?.replace(/\s+/g, ' ').trim() ?? '';
const button = (scope: ParentNode, label: string) =>
  Array.from(scope.querySelectorAll('button')).find(b => b.textContent?.includes(label)) as HTMLButtonElement;
const rowOf = (c: HTMLElement, tag: string, n = 0) =>
  Array.from(c.querySelectorAll('.log__item')).filter(li => li.querySelector('.tag')?.textContent === tag)[n];
const holding = (c: HTMLElement, name: string) =>
  Array.from(c.querySelectorAll('.holdings tbody tr')).find(tr => text(tr.querySelector('.holdings__name')).startsWith(name))!;
const cells = (tr: Element) => Array.from(tr.querySelectorAll('td')).slice(1).map(text);

let confirmSpy: ReturnType<typeof vi.spyOn>;
beforeEach(() => {
  localStorage.clear();
  vi.spyOn(toast, 'show');
  confirmSpy = vi.spyOn(toast, 'confirm').mockReturnValue(0);
});
afterEach(() => { vi.unstubAllGlobals(); vi.restoreAllMocks(); localStorage.clear(); });
const acceptConfirm = () => act(() => (confirmSpy.mock.lastCall![1] as () => Promise<void>)());

function setup(props: Record<string, unknown> = {}) {
  return render(Finance, { props: { purchases: [buy], disposals: [draft, sale], packs, canEdit: true, ...props } });
}

describe('Finance overview, exactly', () => {
  it('sums up purchases, fees, stock and what left', () => {
    const { container } = setup();
    expect(text(container.querySelector('.invested'))).toBe(
      'All purchases: $132.18 for 30 packs (incl. $10.68 tax & shipping). Of those, 10 in stock · 20 sold or drafted.');
    const cards = Array.from(container.querySelectorAll('.card')).map(c => text(c.querySelector('.card__sub')));
    expect(cards[0]).toBe("15 packs in stock at today's market, before any costs of selling · 5 with no logged cost");
    expect(cards[2]).toBe('recorded sales & drafts · $71.00 collected');
    const values = container.querySelectorAll('.card__value');
    expect(values[1].className).toContain('tone--good'); // +$9.50 unrealized
    expect(values[2].className).toContain('tone--bad');  // −$10.00 realized
  });

  it('leaves out what does not apply', () => {
    const quiet = { ...buy, fees: 0, quantity: 10, totalPrice: 40 };
    const { container } = setup({ purchases: [quiet], disposals: [], packs: [{ ...packs[0], quantity: 4 }] });
    expect(text(container.querySelector('.invested'))).toBe('All purchases: $40.00 for 10 packs. Of those, 4 in stock · 6 opened or given away.');
    expect(text(container.querySelector('.card .card__sub'))).toBe("4 packs in stock at today's market, before any costs of selling");
  });

  it('notes drafted packs that had no logged cost', () => {
    const early = { ...draft, disposedOn: '2026-09-01', quantity: 2, proceeds: 5, marketValue: 10 };
    const { container } = setup({ disposals: [early] });
    expect(text(container.querySelectorAll('.card .card__sub')[2])).toBe('recorded sales & drafts · $5.00 collected · 2 packs with no logged cost');
  });
});

describe('Finance holdings, cell by cell', () => {
  it('shows a bought pack and a stock-only one', () => {
    const { container } = setup();
    const bloom = holding(container, 'Bloomburrow');
    expect(text(bloom.querySelector('.holdings__detail'))).toBe('30 bought · 20 sold/drafted · 2 with no logged cost');
    expect(cells(bloom)).toEqual(['12', '$4.05', '$5.00', '$60.00', '+$9.50', '+23.5%', '−$10.00']);
    expect(bloom.querySelectorAll('td')[5].className).toContain('tone--good');
    expect(bloom.querySelectorAll('td')[7].className).toContain('tone--bad');
    const aether = holding(container, 'Aetherdrift Play');
    // Never logged: still says so, or the total's uncosted packs can't be found.
    expect(text(aether.querySelector('.holdings__detail'))).toBe('3 with no logged cost');
    expect(cells(aether)).toEqual(['3', '—', '—', '—', '—', '—', '—']);
    expect(aether.querySelectorAll('td')[5].className).toContain('tone--none');
  });

  it('opens nothing for a pack with neither purchases nor uncosted stock', () => {
    const { container } = setup({ packs: [packs[0], { ...packs[1], quantity: 0 }] });
    expect(container.querySelector('.holdings')?.textContent).not.toContain('Aetherdrift');
  });

  it('sorts by each column, marks it, and remembers it', async () => {
    const { container } = setup();
    const th = (title: string) => container.querySelector(`button[title="${title}"]`)!.closest('th')!;
    const titles = ['Sort by name', 'Sort by average cost', 'Sort by unrealized $', 'Sort by % gain', 'Sort by realized $'];
    const keys = ['name', 'avgCost', 'unrealized', 'gain', 'realized'];
    for (const t of titles) {
      expect(th(t).getAttribute('aria-sort')).toBe('none');
      expect(text(th(t).querySelector('.sort__icon'))).toBe('⇅');
    }
    for (const [i, t] of titles.entries()) {
      const first = keys[i] === 'name' ? ['ascending', '↑', 'asc'] : ['descending', '↓', 'desc'];
      await act(() => fireEvent.click(th(t).querySelector('button')!));
      expect([th(t).getAttribute('aria-sort'), text(th(t).querySelector('.sort__icon'))]).toEqual(first.slice(0, 2));
      expect(th(t).querySelector('button')!.className).toContain('sort--active');
      expect(JSON.parse(localStorage.getItem('finance-holdings-sort')!)).toEqual({ key: keys[i], dir: first[2] });
      for (const other of titles.filter(x => x !== t)) expect(th(other).getAttribute('aria-sort')).toBe('none');
    }
    // Realized: descending, then ascending, then back to no sort (forgotten).
    await act(() => fireEvent.click(th('Sort by realized $').querySelector('button')!));
    expect(th('Sort by realized $').getAttribute('aria-sort')).toBe('ascending');
    await act(() => fireEvent.click(th('Sort by realized $').querySelector('button')!));
    expect(th('Sort by realized $').getAttribute('aria-sort')).toBe('none');
    expect(localStorage.getItem('finance-holdings-sort')).toBeNull();
  });

  it('sorts from the menu (phones), in step with the headers', async () => {
    const { container } = setup();
    const menu = container.querySelector<HTMLSelectElement>('.holdings__sort select')!;
    const names = () => Array.from(container.querySelectorAll('.holdings tbody tr')).map(r => text(r.querySelector('.holdings__name')).split(' ')[0]);
    expect(menu.value).toBe('');
    expect(menu.options).toHaveLength(11); // default + both directions of every sortable header
    menu.value = 'name:desc';
    await act(() => fireEvent.change(menu));
    expect(names()).toEqual(['Bloomburrow', 'Aetherdrift']);
    expect(container.querySelector('button[title="Sort by name"]')!.closest('th')!.getAttribute('aria-sort')).toBe('descending');
    expect(JSON.parse(localStorage.getItem('finance-holdings-sort')!)).toEqual({ key: 'name', dir: 'desc' });
    await act(() => fireEvent.click(container.querySelector('button[title="Sort by % gain"]')!));
    expect(menu.value).toBe('gain:desc');
    menu.value = '';
    await act(() => fireEvent.change(menu));
    expect(localStorage.getItem('finance-holdings-sort')).toBeNull();
  });

  it('labels every number for the phone cards', () => {
    const { container } = setup();
    const row = container.querySelector('.holdings tbody tr')!;
    expect(Array.from(row.querySelectorAll('td[data-label]')).map(td => td.getAttribute('data-label')))
      .toEqual(['In stock', 'Avg cost', 'Market', 'Value', 'Unrealized', '%', 'Realized']);
    expect(row.querySelector('.holdings__name')!.hasAttribute('data-label')).toBe(false);
  });

  it('starts from the sort saved in this browser', () => {
    localStorage.setItem('finance-holdings-sort', JSON.stringify({ key: 'gain', dir: 'asc' }));
    const { container } = setup();
    expect(container.querySelector('button[title="Sort by % gain"]')!.closest('th')!.getAttribute('aria-sort')).toBe('ascending');
  });
});

describe('Finance activity rows, exactly', () => {
  it('shows a buy\'s price against today\'s market', () => {
    const { container } = setup();
    const nums = rowOf(container, 'Buy').querySelectorAll('.log__nums > span');
    expect(text(nums[0])).toBe('$132.18 for 30 packs ($4.05 each) · incl. $10.68 tax & shipping');
    expect(text(nums[1])).toBe('market $5.00 19% under');
    expect(nums[1].querySelector('.strong')!.className).toContain('tone--good');
    const unpriced = setup({ purchases: [{ ...buy, currentPrice: null }] }).container;
    expect(text(rowOf(unpriced, 'Buy').querySelectorAll('.log__nums > span')[1])).toBe('market —');
  });

  it('shows a sale\'s gain and a draft\'s sets', () => {
    const second = { ...draft, id: 22, packId: 4, setName: 'Aetherdrift', productType: 'Collector Booster', quantity: 1, proceeds: 0, marketValue: 20 };
    const { container } = setup({ disposals: [draft, second, sale] });
    const s = rowOf(container, 'Sale').querySelectorAll('.log__nums > span');
    expect(text(s[0])).toBe('$12.00 for 2 packs ($6.00 each) − $1.00 fee = $11.00 net');
    expect([text(s[1]), s[1].classList.contains('tone--good')]).toEqual(['+$2.90 gain', true]);
    const d = rowOf(container, 'Draft');
    expect(text(d.querySelector('.log__name'))).toBe('19 packs opened Bloomburrow, Aetherdrift');
    const dn = d.querySelectorAll('.log__nums > span');
    expect(text(dn[0])).toBe('$60.00 collected · market $110.00');
    expect([text(dn[1]), dn[1].classList.contains('tone--bad')]).toEqual(['−$12.90 gain', true]);
    expect(text(dn[2])).toBe('1 pack with no logged cost');
  });

  it('hides a row\'s own buttons while it is edited, and toggles each form', async () => {
    const { container } = setup({ purchases: [buy, { ...buy, id: 11, purchasedOn: '2026-09-01', quantity: 1, totalPrice: 5 }] });
    const first = rowOf(container, 'Buy');
    await act(() => fireEvent.click(button(first, 'Edit')));
    expect(button(first, 'Edit')).toBeUndefined();
    expect(first.querySelector('[title="Delete purchase"]')).toBeNull();
    expect(button(rowOf(container, 'Buy', 1), 'Edit')).toBeDefined();
    await act(() => fireEvent.click(button(first, 'Cancel')));
    expect(button(first, 'Edit')).toBeDefined();

    await act(() => fireEvent.click(button(container, 'Log a purchase')));
    expect(button(container, 'Log a purchase').className).toContain('btn-link--on');
    await act(() => fireEvent.click(button(container, 'Log a purchase')));
    expect(container.querySelector('form.form')).toBeNull();
  });

  it('edits one purchase without touching the others', async () => {
    const other = { ...buy, id: 11, purchasedOn: '2026-09-01', quantity: 1, totalPrice: 5, fees: 0 };
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ ...buy, totalPrice: 150 }))));
    const { container } = setup({ purchases: [buy, other] });
    await act(() => fireEvent.click(button(rowOf(container, 'Buy'), 'Edit')));
    await act(() => fireEvent.submit(rowOf(container, 'Buy').querySelector('form')!));
    await waitFor(() => expect(text(rowOf(container, 'Buy').querySelector('.log__nums'))).toContain('$150.00 for 30 packs'));
    expect(text(rowOf(container, 'Buy', 1).querySelector('.log__nums'))).toContain('$5.00 for 1 pack');
  });
});

describe('Finance deletes and stock', () => {
  it('deletes a purchase after asking, and keeps it when that fails', async () => {
    const fetchMock = vi.fn(async () => new Response('nope', { status: 500 }));
    vi.stubGlobal('fetch', fetchMock);
    const { container } = setup();
    await act(() => fireEvent.click(rowOf(container, 'Buy').querySelector('[title="Delete purchase"]')!));
    expect(confirmSpy.mock.lastCall!.slice(2)).toEqual([undefined, 'Delete']);
    expect(confirmSpy.mock.lastCall![0]).toBe('Delete the 2026-10-01 purchase of Bloomburrow Play Booster? Stock is not changed.');
    await acceptConfirm();
    expect(fetchMock).toHaveBeenCalledWith('/api/purchases/10', expect.objectContaining({ method: 'DELETE' }));
    expect(rowOf(container, 'Buy')).toBeDefined();
    fetchMock.mockResolvedValue(new Response(null, { status: 204 }));
    await acceptConfirm();
    await waitFor(() => expect(rowOf(container, 'Buy')).toBeUndefined());
  });

  it('undoes a sale after asking, putting the packs back in stock', async () => {
    const fetchMock = vi.fn(async () => new Response(null, { status: 204 }));
    vi.stubGlobal('fetch', fetchMock);
    const { container } = setup();
    await act(() => fireEvent.click(rowOf(container, 'Sale').querySelector('[title="Undo sale"]')!));
    expect(confirmSpy.mock.lastCall![0]).toBe('Undo the 2026-11-13 sale of 2 Bloomburrow Play Booster? The packs go back into stock.');
    expect(confirmSpy.mock.lastCall!.slice(2)).toEqual([undefined, 'Undo sale']);
    await acceptConfirm();
    expect(fetchMock).toHaveBeenCalledWith('/api/sales/21', expect.objectContaining({ method: 'DELETE' }));
    await waitFor(() => expect(rowOf(container, 'Sale')).toBeUndefined());
    expect(cells(holding(container, 'Bloomburrow'))[0]).toBe('14');
  });

  it('offers packs A–Z, and adds a purchase to stock only when asked', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ ...buy, id: 12, quantity: 2, totalPrice: 8, fees: 0 }), { status: 201 })));
    const { container } = setup();
    await act(() => fireEvent.click(button(container, 'Log a purchase')));
    const form = container.querySelector('form.form')!;
    const search = form.querySelector('input[type=search]')!;
    await act(() => fireEvent.focus(search));
    expect(Array.from(form.querySelectorAll('.picker__item')).map(b => text(b).split(' · ')[0])).toEqual([
      'Aetherdrift — Collector Booster', 'Aetherdrift — Play Booster', 'Bloomburrow — Play Booster',
    ]);
    await act(() => fireEvent.click(Array.from(form.querySelectorAll('.picker__item')).find(b => b.textContent?.startsWith('Bloomburrow'))!));
    await act(() => fireEvent.input(form.querySelectorAll('input[type=number]')[1], { target: { value: '8' } }));
    await act(() => fireEvent.submit(form));
    await waitFor(() => expect(container.querySelectorAll('.tag--buy')).toHaveLength(2));
    expect(cells(holding(container, 'Bloomburrow'))[0]).toBe('12'); // not ticked: stock unchanged
  });

  it('never lists a pack twice when the server answers with one already shown', async () => {
    const product = { mtgstocksId: 999, name: 'Booster Pack', setName: 'Bloomburrow', setCode: 'BLB', productType: 'Jumbo', marketPrice: 9 };
    vi.stubGlobal('fetch', vi.fn(async (url: string) => (url.startsWith('/api/search')
      ? new Response(JSON.stringify([product]))
      : new Response(JSON.stringify({ ...packs[0], purchase: { ...buy, id: 13 } }), { status: 201 }))));
    const { container } = setup();
    await act(() => fireEvent.click(button(container, 'Log a purchase')));
    const form = container.querySelector('form.form')!;
    await act(() => fireEvent.input(form.querySelector('input[type=search]')!, { target: { value: 'jumbo' } }));
    await waitFor(() => expect(form.querySelector('.picker__heading')).not.toBeNull(), { timeout: 2000 });
    await waitFor(() => expect(form.textContent).toContain('Jumbo'), { timeout: 2000 });
    await act(() => fireEvent.click(Array.from(form.querySelectorAll('.picker__item')).find(b => b.textContent?.includes('Jumbo'))!));
    await act(() => fireEvent.input(form.querySelectorAll('input[type=number]')[1], { target: { value: '9' } }));
    await act(() => fireEvent.submit(form));
    await waitFor(() => expect(container.querySelectorAll('.tag--buy')).toHaveLength(2));
    await act(() => fireEvent.focus(form.querySelector('input[type=search]')!));
    expect(Array.from(form.querySelectorAll('.picker__item')).filter(b => b.textContent?.startsWith('Bloomburrow — Play'))).toHaveLength(1);
  });
});
