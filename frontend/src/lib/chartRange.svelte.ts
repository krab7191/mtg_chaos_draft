// The price charts' time range, shared by every chart on the page and
// remembered in this browser: pick 3M once and each chart opens at 3M.

import { RANGES, type Range } from './chart';

export const CHART_RANGE_KEY = 'priceChartRange';

function load(): Range | null {
  try {
    const raw = localStorage.getItem(CHART_RANGE_KEY);
    return RANGES.some(r => r.id === raw) ? (raw as Range) : null;
  } catch {
    return null;
  }
}

/** The range picked last (null: none yet, each chart uses its default). */
export const chartRange = $state<{ picked: Range | null }>({ picked: load() });

export function pickChartRange(r: Range) {
  chartRange.picked = r;
  try { localStorage.setItem(CHART_RANGE_KEY, r); } catch { /* private mode: not remembered */ }
}
