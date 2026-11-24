import { describe, it, expect, vi, afterEach, beforeEach } from 'vitest';
import { render, fireEvent, act, waitFor } from '../../tests/svelte';
import DraftsList from './DraftsList.svelte';
import { toast } from '../../lib/toast.svelte';

let confirmSpy: ReturnType<typeof vi.spyOn>;
beforeEach(() => { confirmSpy = vi.spyOn(toast, 'confirm').mockReturnValue(0); });
afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals(); });

const pick = (id: number, packId: number, marketPrice: number | null, setName = 'Zendikar') =>
  ({ id, packId, setName, productType: 'Draft Booster', marketPrice });
const draft = (id: number, over: Record<string, unknown> = {}) => ({
  id, podSize: 2, draftedAt: '2024-01-15T10:30:00Z', approvedAt: null, approvedBy: null,
  picks: [pick(1, 1, 5), pick(2, 1, 5), pick(3, 2, 4, 'Alpha')], ...over,
});
const text = (el: Element | null | undefined) => el?.textContent?.replace(/\s+/g, ' ').trim() ?? '';
const button = (c: ParentNode, label: string) => Array.from(c.querySelectorAll('button')).find(b => text(b) === label) as HTMLButtonElement;
const acceptConfirm = () => act(() => (confirmSpy.mock.lastCall![1] as () => Promise<void>)());

describe('DraftsList, details', () => {
  it('shows the date, each pack line with its price, and the cost per player', () => {
    const { container } = render(DraftsList, { props: { drafts: [draft(1)], isAdmin: false } });
    expect(text(container.querySelector('.draft-card__date'))).toBe(new Date('2024-01-15T10:30:00Z').toLocaleString());
    expect(Array.from(container.querySelectorAll('.pick-item__price')).map(text)).toEqual(['2× $5.00 = $10.00', '$4.00']);
    expect(Array.from(container.querySelectorAll('.draft-cost span')).map(text)).toEqual(['2 players · 3 packs · $14.00', '$7.00 / player']);
  });

  it('counts older drafts saved without a pod size as 4 players', () => {
    const { container } = render(DraftsList, { props: { drafts: [draft(1, { podSize: undefined })], isAdmin: false } });
    expect(text(container.querySelector('.draft-card__per, .draft-cost__per'))).toBe('$3.50 / player');
  });

  it('removes only the confirmed draft', async () => {
    const fetchMock = vi.fn(async () => ({ ok: true, status: 204, text: async () => '' }));
    vi.stubGlobal('fetch', fetchMock);
    const { container } = render(DraftsList, { props: { drafts: [draft(1), draft(2)], isAdmin: true } });
    await act(() => fireEvent.click(container.querySelectorAll('.btn-remove')[1]));
    expect(confirmSpy.mock.lastCall![0]).toBe('Remove this draft?');
    await acceptConfirm();
    expect(fetchMock).toHaveBeenCalledWith('/api/drafts/2', { method: 'DELETE' });
    await waitFor(() => expect(container.querySelectorAll('.draft-card')).toHaveLength(1));
  });

  it('says why removing failed, also when the server is unreachable', async () => {
    const err = vi.spyOn(toast, 'error').mockImplementation(() => 0);
    vi.stubGlobal('fetch', vi.fn(async () => { throw new Error('offline'); }));
    const { container } = render(DraftsList, { props: { drafts: [draft(1)], isAdmin: true } });
    await act(() => fireEvent.click(container.querySelector('.btn-remove')!));
    await acceptConfirm();
    await waitFor(() => expect(err).toHaveBeenCalledWith(expect.stringMatching(/^Failed to remove draft: /)));
    expect(container.querySelectorAll('.draft-card')).toHaveLength(1);
  });

  it('approves with a POST, saying so while it waits', async () => {
    let answer!: (v: unknown) => void;
    const fetchMock = vi.fn(() => new Promise(r => { answer = r; }));
    vi.stubGlobal('fetch', fetchMock);
    const show = vi.spyOn(toast, 'show');
    const { container } = render(DraftsList, { props: { drafts: [draft(1)], isAdmin: true } });
    await act(() => fireEvent.click(button(container, 'Approve')));
    expect(fetchMock).toHaveBeenCalledWith('/api/drafts/1/approve', { method: 'POST' });
    expect(button(container, 'Approving…').disabled).toBe(true);
    await act(() => answer({ ok: true, status: 200 }));
    await waitFor(() => expect(container.querySelector('.badge--approved')).not.toBeNull());
    expect(show).toHaveBeenCalledWith('Draft approved', 'success');
    expect(container.querySelector('.btn-approve')).toBeNull();
  });
});
