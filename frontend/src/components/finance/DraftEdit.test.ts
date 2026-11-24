import { describe, it, expect, vi, afterEach } from 'vitest';
import { render, fireEvent, act, waitFor } from '../../tests/svelte';
import DraftEdit from './DraftEdit.svelte';

afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals(); });

/** A fetch that answers when told to, so the pending state can be seen. */
function pendingFetch() {
  let answer!: (r: Response) => void;
  const fn = vi.fn(() => new Promise<Response>(r => { answer = r; }));
  vi.stubGlobal('fetch', fn);
  return { fn, answer: (r: Response) => answer(r) };
}

function mount(collected = 60.004) {
  const onsaved = vi.fn();
  const oncancel = vi.fn();
  const r = render(DraftEdit, { props: { draftId: 7, collected, onsaved, oncancel } });
  const input = r.container.querySelector('input')!;
  const save = r.container.querySelector('.btn-save') as HTMLButtonElement;
  return { ...r, input, save, onsaved, oncancel };
}

describe('DraftEdit', () => {
  it('starts from what was collected, to the cent', () => {
    expect(mount().input.value).toBe('60');
  });

  it('can save $0, but not nothing or a negative amount', async () => {
    const { input, save } = mount();
    await act(() => fireEvent.input(input, { target: { value: '0' } }));
    expect(save.disabled).toBe(false);
    await act(() => fireEvent.input(input, { target: { value: '-1' } }));
    expect(save.disabled).toBe(true);
    await act(() => fireEvent.input(input, { target: { value: '' } }));
    expect(save.disabled).toBe(true);
  });

  it('PUTs the amount, says it is saving, and hands back the records', async () => {
    const { fn, answer } = pendingFetch();
    const { container, input, save, onsaved } = mount();
    await act(() => fireEvent.input(input, { target: { value: '45' } }));
    const form = container.querySelector('form')!;
    let notPrevented = true;
    await act(async () => { notPrevented = await fireEvent.submit(form); });
    expect(notPrevented).toBe(false); // no page reload
    expect(fn).toHaveBeenCalledWith('/api/drafts/7/collected', expect.objectContaining({ method: 'PUT', body: JSON.stringify({ amount: 45 }) }));
    expect(save.textContent).toBe('Saving…');
    expect(save.disabled).toBe(true);
    // A second submit while saving sends nothing.
    await act(() => fireEvent.submit(form));
    expect(fn).toHaveBeenCalledTimes(1);

    const records = [{ id: 1 }];
    await act(() => answer(new Response(JSON.stringify(records), { status: 200 })));
    await waitFor(() => expect(onsaved).toHaveBeenCalledWith(records));
    expect(save.textContent).toBe('Save');
    expect(save.disabled).toBe(false);
  });

  it('hands back nothing for an empty reply or a failure', async () => {
    for (const res of [new Response(null, { status: 204 }), new Response('nope', { status: 500 })]) {
      vi.stubGlobal('fetch', vi.fn(async () => res));
      const { container, onsaved, save, unmount } = mount();
      await act(() => fireEvent.submit(container.querySelector('form')!));
      await waitFor(() => expect(save.textContent).toBe('Save'));
      expect(onsaved).not.toHaveBeenCalled();
      unmount();
    }
  });

  it('cancels', async () => {
    const { container, oncancel } = mount();
    await act(() => fireEvent.click(Array.from(container.querySelectorAll('button')).find(b => b.textContent === 'Cancel')!));
    expect(oncancel).toHaveBeenCalled();
  });
});
