import { describe, it, expect } from 'vitest';
import { DAY, niceStep, priceRange, priceTicks, timeTicks, thinTicks, nearestIndex, keyStep, rangesFor, defaultRange, shownRange, inRange } from './chart';

const utc = (s: string) => Date.parse(`${s}T00:00:00Z`);

describe('chart math', () => {
  it('rounds steps to 1, 2 or 5 times a power of ten', () => {
    expect([0.3, 1, 1.5, 2, 3, 5, 6, 12, 0.07, 0].map(niceStep)).toEqual([0.5, 1, 2, 2, 5, 5, 10, 20, 0.1, 1]);
  });

  it('pads the price range 8% each way, never below $0, and gives a flat line room', () => {
    const r = priceRange([100, 150]);
    expect([r.lo, r.hi]).toEqual([96, 154]);
    expect(priceRange([1, 10]).lo).toBe(0.28);
    expect(priceRange([0.1, 5])).toEqual({ lo: 0, hi: 5 + 4.9 * 0.08 });
    expect(priceRange([20, 20])).toEqual({ lo: 18, hi: 22 }); // 10% of the price
    expect(priceRange([0, 0])).toEqual({ lo: 0, hi: 1 }); // $1 when there's nothing else
  });

  it('puts about four round ticks in the range, labelled in whole dollars from $1 steps', () => {
    const big = priceTicks(96, 154);
    expect(big.ticks).toEqual([100, 120, 140]);
    expect(big.ticks.map(big.label)).toEqual(['$100', '$120', '$140']);
    const small = priceTicks(3, 4);
    expect(small.ticks.map(small.label)).toEqual(['$3.00', '$3.50', '$4.00']); // 0.25 rounds up to 0.5
    expect(priceTicks(0, 4).ticks).toEqual([0, 1, 2, 3, 4]); // a tick on each end
    expect(priceTicks(0, 4).label(2)).toBe('$2');
  });

  it('ticks months up to 200 days, quarters up to 1100, then years', () => {
    expect(timeTicks(utc('2026-01-15'), utc('2026-04-10')).map(x => new Date(x.t).toISOString().slice(0, 10)))
      .toEqual(['2026-02-01', '2026-03-01', '2026-04-01']);
    expect(timeTicks(utc('2026-01-01'), utc('2026-01-01') + 200 * DAY)).toHaveLength(7); // still monthly
    const quarters = timeTicks(utc('2025-02-10'), utc('2025-02-10') + 201 * DAY);
    expect(quarters.map(x => new Date(x.t).toISOString().slice(0, 7))).toEqual(['2025-04', '2025-07']);
    expect(timeTicks(utc('2022-01-01'), utc('2022-01-01') + 1100 * DAY).length).toBe(13); // still quarterly
    const years = timeTicks(utc('2020-06-01'), utc('2024-01-01'));
    expect(years.map(x => x.label)).toEqual(['2021', '2022', '2023', '2024']);
    expect(timeTicks(utc('2026-02-01'), utc('2026-03-01'))[0].label).toBe(new Date(utc('2026-02-01')).toLocaleDateString(undefined, { month: 'short', year: '2-digit', timeZone: 'UTC' }));
  });

  it('keeps tick labels 64px apart', () => {
    const ticks = [1, 2, 3, 4, 5, 6, 7, 8];
    expect(thinTicks(ticks, 512)).toEqual(ticks); // exactly 64 each
    expect(thinTicks(ticks, 511)).toEqual([1, 3, 5, 7]);
    expect(thinTicks(ticks, 200)).toEqual([1, 4, 7]);
    expect(thinTicks(ticks, 100, 10)).toEqual(ticks);
  });

  it('snaps to the nearest day, a tie to the later one', () => {
    const times = [0, 10, 20, 30];
    expect([-5, 0, 4, 6, 14, 15, 16, 29, 99].map(t => nearestIndex(times, t))).toEqual([0, 0, 0, 1, 1, 2, 2, 3, 3]);
    expect(nearestIndex([5], 1)).toBe(0);
  });

  it('moves the crosshair a day with the arrows, 30 with Shift, within the data', () => {
    expect(keyStep(null, 'ArrowLeft', false, 100)).toBe(98);
    expect(keyStep(null, 'ArrowRight', false, 100)).toBe(1);
    expect(keyStep(50, 'ArrowLeft', true, 100)).toBe(20);
    expect(keyStep(80, 'ArrowRight', true, 100)).toBe(99);
    expect(keyStep(10, 'ArrowLeft', true, 100)).toBe(0);
    expect(keyStep(5, 'Enter', false, 100)).toBeNull();
  });

  it('offers ranges shorter than the history plus All, a year by default for older products', () => {
    expect(rangesFor(100).map(r => r.id)).toEqual(['3m', 'all']);
    expect(rangesFor(91).map(r => r.id)).toEqual(['all']); // a range must be shorter
    expect(rangesFor(2000).map(r => r.label)).toEqual(['3M', '6M', '1Y', '3Y', 'All']);
    expect([365, 366].map(defaultRange)).toEqual(['all', '1y']);
  });

  it('keeps the points of a range, counted back from the last', () => {
    const pts = [0, 30, 60, 90, 91, 120].map(d => ({ t: d * DAY }));
    expect(inRange(pts, '3m').map(p => p.t / DAY)).toEqual([30, 60, 90, 91, 120]); // 120 − 91 = 29 included
    expect(inRange(pts, 'all')).toBe(pts);
    expect(inRange([], '3m')).toEqual([]);
  });

  it('shows the range picked on any chart, All when the history is shorter, else the default', () => {
    expect([shownRange(null, 400), shownRange(null, 200)]).toEqual(['1y', 'all']);
    expect(shownRange('3m', 400)).toBe('3m');
    expect(shownRange('3y', 400)).toBe('all'); // 3 years asked, 400 days there: all of it
    expect(shownRange('6m', 182)).toBe('all'); // exactly 6 months: 6M isn't offered
  });
});
