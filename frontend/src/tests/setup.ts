import '@testing-library/jest-dom/vitest';
import '@testing-library/svelte/vitest';
import { afterEach } from 'vitest';
import { chartRange, CHART_RANGE_KEY } from '../lib/chartRange.svelte';

// The chart range is shared page state: each test starts with none picked.
afterEach(() => {
  chartRange.picked = null;
  try { localStorage.removeItem(CHART_RANGE_KEY); } catch { /* node environment */ }
});

// jsdom has no ResizeObserver (Svelte's bind:clientWidth uses it); every
// browser does. A no-op stand-in: sizes stay 0, so components use defaults.
if (typeof globalThis.ResizeObserver === 'undefined') {
  globalThis.ResizeObserver = class {
    observe() {}
    unobserve() {}
    disconnect() {}
  } as unknown as typeof ResizeObserver;
}
