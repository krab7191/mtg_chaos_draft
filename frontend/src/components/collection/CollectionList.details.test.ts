import { describe, it, expect, vi, afterEach, beforeEach } from 'vitest';
import { render, fireEvent, act, waitFor } from '../../tests/svelte';
import CollectionList from './CollectionList.svelte';
import { toast } from '../../lib/toast.svelte';

let confirmSpy: ReturnType<typeof vi.spyOn>;
beforeEach(() => { confirmSpy = vi.spyOn(toast, 'confirm').mockReturnValue(0); });
afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals(); });

const packs = [
  { id: 1, setName: 'Alpha', setCode: 'LEA', productType: 'Draft Booster', marketPrice: 10, quantity: 2, cardsPerPack: 15 },
  { id: 2, setName: 'Beta', setCode: 'LEB', productType: 'Draft Booster', marketPrice: 5, quantity: 1, cardsPerPack: 8 },
  { id: 3, setName: 'Beta', setCode: 'LEB', productType: 'Mini Booster', marketPrice: null, quantity: 4, cardsPerPack: 9 },
];
const text = (el: Element | null | undefined) => el?.textContent?.replace(/\s+/g, ' ').trim() ?? '';
const ok = () => ({ ok: true, status: 204, text: async () => '' });
function mount(fetchImpl: () => unknown = ok) {
  const fetchMock = vi.fn(async (_url: string, _init?: RequestInit) => fetchImpl());
  vi.stubGlobal('fetch', fetchMock);
  const r = render(CollectionList, { props: { packs } });
  const qty = () => Array.from(r.container.querySelectorAll('.qty__val')).map(text);
  return { ...r, fetchMock, qty };
}
const acceptConfirm = () => act(() => (confirmSpy.mock.lastCall![1] as () => Promise<void>)());

describe('CollectionList, details', () => {
  it('totals packs and value, marks small packs, and labels the sorts', async () => {
    const { container, qty } = mount();
    expect(Array.from(container.querySelectorAll('.collection__value')).map(text)).toEqual(['7 packs', '$25.00']);
    expect(qty()).toEqual(['2', '1 *', '4']);
    expect(text(container.querySelector('.collection__footnote'))).toBe('* Non-standard pack size; multiples needed.');
    const sorts = () => Array.from(container.querySelectorAll('.sort-btn')).map(text);
    expect(sorts()).toEqual(['Set ↑', 'Qty', 'Price', 'Released']);
    await act(() => fireEvent.click(container.querySelectorAll('.sort-btn')[1]));
    expect(sorts()).toEqual(['Set', 'Qty ↓', 'Price', 'Released']);
    await act(() => fireEvent.click(container.querySelectorAll('.sort-btn')[2]));
    expect(sorts()).toEqual(['Set', 'Qty', 'Price ↓', 'Released']);
    expect(Array.from(container.querySelectorAll('.set-group__code')).map(text)).toContain('(LEA)');
  });

  it('changes the right pack by one, saving it, and undoes a failed save', async () => {
    const { container, fetchMock, qty } = mount();
    const row = container.querySelectorAll('.pack-row')[2]; // Beta Mini Booster
    await act(() => fireEvent.click(row.querySelector('.qty__btn--dec')!));
    expect(qty()).toEqual(['2', '1 *', '3']);
    expect([fetchMock.mock.calls[0][0], JSON.parse(fetchMock.mock.calls[0][1]!.body as string)]).toEqual(['/api/collection/3', { quantity: 3 }]);
    await act(() => fireEvent.click(row.querySelector('.qty__btn--inc')!));
    expect(qty()[2]).toBe('4');
    fetchMock.mockImplementation(async () => ({ ok: false, status: 500, text: async () => 'nope' }));
    vi.spyOn(toast, 'error').mockImplementation(() => 0);
    await act(() => fireEvent.click(row.querySelector('.qty__btn--inc')!));
    await waitFor(() => expect(qty()[2]).toBe('4'));
  });

  it('removes a pack after asking, and keeps it when that fails', async () => {
    const err = vi.spyOn(toast, 'error').mockImplementation(() => 0);
    const { container, fetchMock } = mount(() => ({ ok: false, status: 500, text: async () => 'nope' }));
    await act(() => fireEvent.click(container.querySelectorAll('.btn-delete')[0]));
    expect(confirmSpy.mock.lastCall![0]).toBe('Remove "Draft Booster"?');
    await acceptConfirm();
    expect(fetchMock).toHaveBeenCalledWith('/api/collection/1', { method: 'DELETE' });
    expect(err).toHaveBeenCalledWith('Failed to delete: nope');
    expect(container.querySelectorAll('.pack-row')).toHaveLength(3);
    fetchMock.mockImplementation(async () => { throw new Error('offline'); });
    await acceptConfirm();
    expect(err).toHaveBeenLastCalledWith(expect.stringMatching(/^Failed to delete: /));
    fetchMock.mockImplementation(async () => ok());
    await acceptConfirm();
    await waitFor(() => expect(container.querySelectorAll('.pack-row')).toHaveLength(2));
  });

  it('has no footnote without small packs', () => {
    vi.stubGlobal('fetch', vi.fn());
    const { container } = render(CollectionList, { props: { packs: [packs[0], packs[2]] } });
    expect(container.querySelector('.collection__footnote')).toBeNull();
  });

  it('sorts sets by release, newest first, then oldest, undated last', async () => {
    const dated = [
      { id: 1, setName: 'Alpha', setCode: 'LEA', productType: 'Draft Booster', marketPrice: 10, quantity: 2, cardsPerPack: 15, releasedAt: '1993-08-05' },
      { id: 2, setName: 'Zendikar', setCode: 'ZEN', productType: 'Draft Booster', marketPrice: 5, quantity: 1, cardsPerPack: 15, releasedAt: '2009-10-02' },
      { id: 3, setName: 'Homebrew', setCode: '', productType: 'Booster Pack', marketPrice: null, quantity: 1, cardsPerPack: 15 },
      { id: 4, setName: 'Zendikar', setCode: 'ZEN', productType: 'Fat Pack', marketPrice: 5, quantity: 1, cardsPerPack: 15, releasedAt: '2009-10-02' },
    ];
    vi.stubGlobal('fetch', vi.fn());
    const { container } = render(CollectionList, { props: { packs: dated } });
    const sets = () => Array.from(container.querySelectorAll('.set-group__name')).map(text);
    const released = Array.from(container.querySelectorAll('.sort-btn'))[3];
    await act(() => fireEvent.click(released));
    expect(text(released)).toBe('Released ↓');
    expect(sets()).toEqual(['Zendikar', 'Alpha', 'Homebrew']);
    await act(() => fireEvent.click(released));
    expect(sets()).toEqual(['Alpha', 'Zendikar', 'Homebrew']);
  });
});
