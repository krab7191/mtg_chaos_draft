// The price chart's math, kept apart from its drawing.

export const DAY = 86_400_000;

/** A round step near raw: 1, 2 or 5 times a power of ten. */
export function niceStep(raw: number): number {
  const mag = 10 ** Math.floor(Math.log10(raw || 1));
  const n = raw / mag;
  return (n <= 1 ? 1 : n <= 2 ? 2 : n <= 5 ? 5 : 10) * mag;
}

/** The price range shown: the data's, padded 8% each way (never below $0). */
export function priceRange(values: number[]): { lo: number; hi: number } {
  let lo = Math.min(...values), hi = Math.max(...values);
  const pad = (hi - lo) * 0.08 || hi * 0.1 || 1; // a flat line still gets room
  lo = Math.max(0, lo - pad);
  hi += pad;
  return { lo, hi };
}

/** About four round price ticks inside [lo, hi], and their labels: whole
 *  dollars once ticks are a dollar or more apart. */
export function priceTicks(lo: number, hi: number): { ticks: number[]; label: (v: number) => string } {
  const step = niceStep((hi - lo) / 4);
  const ticks: number[] = [];
  for (let v = Math.ceil(lo / step) * step; v <= hi; v += step) ticks.push(v);
  return { ticks, label: v => `$${step >= 1 ? v.toFixed(0) : v.toFixed(2)}` };
}

/** Time ticks from t0 to t1: monthly up to 200 days, quarterly up to 1100,
 *  then yearly, on calendar months (quarters start Jan, Apr, Jul, Oct). */
export function timeTicks(t0: number, t1: number): { t: number; label: string }[] {
  const spanDays = (t1 - t0) / DAY;
  const months = spanDays <= 200 ? 1 : spanDays <= 1100 ? 3 : 12;
  const out: { t: number; label: string }[] = [];
  const d = new Date(t0);
  d.setUTCDate(1);
  d.setUTCMonth(Math.floor(d.getUTCMonth() / months) * months);
  for (; d.getTime() <= t1; d.setUTCMonth(d.getUTCMonth() + months)) {
    if (d.getTime() >= t0) {
      out.push({
        t: d.getTime(),
        label: months === 12 ? String(d.getUTCFullYear()) : d.toLocaleDateString(undefined, { month: 'short', year: '2-digit', timeZone: 'UTC' }),
      });
    }
  }
  return out;
}

/** Every n-th tick so labels stay at least minGap px apart across width. */
export function thinTicks<T>(ticks: T[], width: number, minGap = 64): T[] {
  const every = Math.max(1, Math.ceil((ticks.length * minGap) / width));
  return ticks.filter((_, i) => i % every === 0);
}

/** The index of the time nearest t (times sorted ascending); a tie goes to the later one. */
export function nearestIndex(times: number[], t: number): number {
  let lo = 0, hi = times.length - 1;
  while (lo < hi) {
    const mid = (lo + hi) >> 1;
    if (times[mid] < t) lo = mid + 1; else hi = mid;
  }
  if (lo > 0 && Math.abs(times[lo - 1] - t) < Math.abs(times[lo] - t)) lo--;
  return lo;
}

/** Where the arrow keys move the crosshair: a day, or 30 with Shift. Null: not a key the chart uses. */
export function keyStep(hover: number | null, key: string, shift: boolean, length: number): number | null {
  const step = shift ? 30 : 1;
  if (key === 'ArrowLeft') return Math.max(0, (hover ?? length - 1) - step);
  if (key === 'ArrowRight') return Math.min(length - 1, (hover ?? 0) + step);
  return null;
}

export type Range = '3m' | '6m' | '1y' | '3y' | 'all';
export const RANGES: { id: Range; label: string; days: number }[] = [
  { id: '3m', label: '3M', days: 91 },
  { id: '6m', label: '6M', days: 182 },
  { id: '1y', label: '1Y', days: 365 },
  { id: '3y', label: '3Y', days: 1095 },
  { id: 'all', label: 'All', days: Infinity },
];

/** The ranges worth offering: those shorter than the history, and All. */
export const rangesFor = (spanDays: number) => RANGES.filter(r => r.days < spanDays || r.id === 'all');

/** The default range: the past year for older products, else everything. */
export const defaultRange = (spanDays: number): Range => (spanDays > 365 ? '1y' : 'all');

/** The range a chart shows: the one picked (on any chart), or All when the
 *  chart's history is shorter than it; the default when none was picked. */
export function shownRange(picked: Range | null, spanDays: number): Range {
  if (!picked) return defaultRange(spanDays);
  return rangesFor(spanDays).some(r => r.id === picked) ? picked : 'all';
}

/** The points within the range, counted back from the last one. */
export function inRange<P extends { t: number }>(points: P[], range: Range): P[] {
  const days = RANGES.find(r => r.id === range)!.days;
  if (!points.length || !Number.isFinite(days)) return points;
  const cutoff = points[points.length - 1].t - days * DAY;
  return points.filter(p => p.t >= cutoff);
}
