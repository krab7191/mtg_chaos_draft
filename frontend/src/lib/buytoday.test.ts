import { describe, it, expect } from 'vitest';
import { buyToday, daysSince, windowStart } from './buytoday';
import type { Ranked } from './bestdeals';

const box = (id: number, releasedAt: string, over: Partial<Ranked> = {}): Ranked => ({
  mtgstocksId: id, setName: `Set ${id}`, productType: 'Play Booster Box', packsPerBox: 30, releasedAt, store: 'Card Kingdom', url: 'u', title: 't',
  language: 'en', price: 90, market: 100, contents: 0, signal: 'stable', expected: 0, expectedFrom: '',
  delivered: 95, confirmed: true, later: 100, score: 0.05, ...over,
});
const ids = (l: Ranked[]) => l.map(r => r.mtgstocksId);

describe('buyToday', () => {
  it('counts days and the start of the cheap period', () => {
    expect(daysSince('2026-10-02', '2026-12-26')).toBe(85);
    expect(windowStart('2026-11-13')).toBe('2027-01-12');
  });

  it('takes boxes from day 60 to day 120, both included', () => {
    // 2026-12-26 is day 59, 60, 120 and 121 of these.
    const out = buyToday([box(1, '2026-10-28'), box(2, '2026-10-27'), box(3, '2026-08-28'), box(4, '2026-08-27')], '2026-12-26');
    expect(ids(out.buy)).toEqual([2, 3]);
    expect(ids(out.upcoming)).toEqual([1]);
    expect(out.targets).toEqual([]);
  });

  it('lists a box once, at its best price, and keeps the ranking', () => {
    const out = buyToday([box(1, '2026-10-02', { score: 0.2 }), box(2, '2026-10-02', { score: 0.1 }), box(1, '2026-10-02', { score: 0.05 })], '2026-12-26');
    expect(out.buy.map(r => [r.mtgstocksId, r.score])).toEqual([[1, 0.2], [2, 0.1]]);
  });

  it('is only a buy under market at a store: TCGplayer is the yardstick', () => {
    const out = buyToday([
      box(1, '2026-10-02', { score: 0 }), box(2, '2026-10-02', { score: -0.1 }), box(3, '2026-10-02', { store: 'TCGplayer', score: 0.01 }),
    ], '2026-12-26');
    expect(out.buy).toEqual([]);
    expect(ids(out.targets.map(t => t.box))).toEqual([1, 2, 3]);
  });

  it('gives each target its best store listing and TCGplayer page', () => {
    const tcg = box(1, '2026-10-02', { store: 'TCGplayer', url: 'https://tcg/1', score: -0.01 });
    const [t] = buyToday([tcg, box(1, '2026-10-02', { url: 'https://ck/1', score: -0.4 }), box(1, '2026-10-02', { url: 'worse', score: -0.5 })], '2026-12-26').targets;
    expect([t.box.store, t.store?.url, t.tcgUrl]).toEqual(['TCGplayer', 'https://ck/1', 'https://tcg/1']);
    const [none] = buyToday([box(2, '2026-10-02', { score: -0.4 })], '2026-12-26').targets;
    expect(none.tcgUrl).toBe('');
    expect(buyToday([tcg], '2026-12-26').targets[0].store).toBeUndefined();
  });

  it('leaves out packs, and puts the next box first', () => {
    const out = buyToday([box(1, '2026-10-02', { packsPerBox: undefined }), box(2, '2026-12-11'), box(3, '2026-11-13')], '2026-12-26');
    expect(out.buy).toEqual([]);
    expect(ids(out.upcoming)).toEqual([3, 2]);
  });
});
