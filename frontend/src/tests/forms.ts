import { vi } from 'vitest';
import { fireEvent, act } from './svelte';

/** The input inside the label whose text starts with `text`. */
export function field(c: HTMLElement, text: string): HTMLInputElement {
  const label = Array.from(c.querySelectorAll('label')).find(l => l.textContent?.trim().startsWith(text));
  if (!label) throw new Error(`no field "${text}"`);
  return label.querySelector('input, select') as HTMLInputElement;
}

export async function type(input: HTMLInputElement, value: string) {
  await act(() => fireEvent.input(input, { target: { value } }));
}

export const button = (c: HTMLElement, text: string) =>
  Array.from(c.querySelectorAll('button')).find(b => b.textContent?.trim() === text) as HTMLButtonElement;

/** A fetch that answers only when told to, so a pending state can be seen. */
export function pendingFetch() {
  let answer!: (r: Response) => void;
  const fn = vi.fn((_url: string, _init?: RequestInit) => new Promise<Response>(r => { answer = r; }));
  vi.stubGlobal('fetch', fn);
  return { fn, answer: (r: Response) => act(() => answer(r)) };
}

/** The JSON body of the n-th fetch call. */
export const sentBody = (fn: { mock: { calls: unknown[][] } }, n = 0) =>
  JSON.parse((fn.mock.calls[n][1] as RequestInit).body as string);

/** Submits a form; true when the browser's default (a reload) was prevented. */
export async function submit(form: HTMLFormElement): Promise<boolean> {
  let notPrevented = true;
  await act(async () => { notPrevented = await fireEvent.submit(form); });
  return !notPrevented;
}
