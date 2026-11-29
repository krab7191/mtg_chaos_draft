import { describe, it, expect } from 'vitest';
import { rank, topPicks, reasons, withLive, toCheck, shippingSettings, shippingCost, packsPerOrder, type Candidate } from './bestdeals';
import { NO_FILTERS } from './deals';

const cand = (over: Partial<Candidate> = {}): Candidate => ({
  mtgstocksId: 1, setName: 'Set A', productType: 'Booster Pack', releasedAt: '2007-01-01', store: 'CardTrader',
  url: 'u', title: 't', language: 'en', price: 10, market: 12, contents: 12, signal: 'stable', timing: 1, ...over,
});
const ship = { perOrder: { CardTrader: 6, 'Card Kingdom': 0, TCGplayer: 0 }, packsPerOrder: 3 };

describe('best deals ranking', () => {
  it('scores contents per delivered dollar, times the timing factor', () => {
    const [r] = rank([cand()], NO_FILTERS, ship);
    expect(r.delivered).toBe(12); // $10 + $6 / 3 packs
    expect(r.perDollar).toBe(1);
    expect(rank([cand({ timing: 1.1 })], NO_FILTERS, ship)[0].score).toBeCloseTo(1.1);
  });

  it('shipping can change the order', () => {
    const ct = cand({ mtgstocksId: 1, setName: 'A', store: 'CardTrader', price: 9, contents: 12 });   // 12 / 11 = 1.09
    const ck = cand({ mtgstocksId: 2, setName: 'B', store: 'Card Kingdom', price: 10, contents: 12 }); // 12 / 10 = 1.2
    expect(rank([ct, ck], NO_FILTERS, ship).map(r => r.setName)).toEqual(['B', 'A']);
    expect(rank([ct, ck], NO_FILTERS, { ...ship, perOrder: { CardTrader: 0 } }).map(r => r.setName)).toEqual(['A', 'B']);
  });

  it('a store without a shipping setting is charged a cautious $8 per order, not $0', () => {
    const [r] = rank([cand({ store: 'Some Shop', price: 4.5 })], NO_FILTERS, ship);
    expect(r.delivered).toBeCloseTo(4.5 + 8 / 3);
  });

  it('keeps 3 different sets, and an excluded language is replaced by the next pack', () => {
    const all = [
      cand({ mtgstocksId: 1, setName: 'A', contents: 30, language: 'fr' }),
      cand({ mtgstocksId: 1, setName: 'A', contents: 28, url: 'a2' }),
      cand({ mtgstocksId: 2, setName: 'B', contents: 25 }),
      cand({ mtgstocksId: 3, setName: 'C', contents: 20, language: 'fr' }),
      cand({ mtgstocksId: 4, setName: 'D', contents: 15 }),
    ];
    expect(topPicks(rank(all, NO_FILTERS, ship)).map(r => `${r.setName}/${r.language}`)).toEqual(['A/fr', 'B/en', 'C/fr']);
    const noFrench = topPicks(rank(all, { ...NO_FILTERS, languages: ['en'] }, ship));
    expect(noFrench.map(r => `${r.setName}/${r.language}`)).toEqual(['A/en', 'B/en', 'D/en']);
    expect(topPicks(rank(all, { ...NO_FILTERS, maxPrice: 5 }, ship))).toEqual([]);
  });

  it('explains each pick', () => {
    const [r] = rank([cand({ price: 9, market: 12, contents: 13.66, signal: 'climbing', timing: 1.082, evChange: 0.05 })], NO_FILTERS, ship);
    const why = reasons(r);
    expect(why[0]).toBe('$1.24 of cards per $1: contents $13.66 for $11.00 delivered');
    expect(why).toContain("25% under TCGplayer's market price ($12.00)");
    expect(why.some(w => w.startsWith('↗ Climbing: packs like this were up ~8%'))).toBe(true);
    expect(why).toContain('Contents ↑5% over 2 weeks');
    const tcg = reasons(rank([cand({ store: 'TCGplayer', price: 12, signal: 'new', timing: 0.935 })], NO_FILTERS, ship)[0]);
    expect(tcg.some(w => w.includes('under'))).toBe(false);
    expect(tcg.some(w => w.startsWith('New set: usually ~7% cheaper'))).toBe(true); // 0.935: 6.5% rounds up
    expect(reasons(rank([cand({ signal: 'floor' })], NO_FILTERS, ship)[0])).toContain('◆ Possible floor: near its low');
    expect(reasons(rank([cand({ signal: 'falling', timing: 1.045 })], NO_FILTERS, ship)[0]).some(w => w.includes('+5%'))).toBe(true);
    expect(reasons(rank([cand({ signal: '', market: 10 })], NO_FILTERS, ship)[0])).toHaveLength(1); // at market, no signal: just the value
  });

  it('words falling, flat and shrinking values with the right sign', () => {
    const why = (over: Partial<Candidate>) => reasons(rank([cand({ market: 10, ...over })], NO_FILTERS, ship)[0]);
    expect(why({ signal: 'falling', timing: 0.97 })).toContain('Price falling: typical 3-month change for that is −3%');
    expect(why({ signal: 'stable', timing: 1 })).toContain('Price stable: typical 3-month change for that is +0%');
    expect(why({ signal: '', evChange: -0.05 })).toContain('Contents ↓5% over 2 weeks');
    expect(why({ signal: '', evChange: 0.01 })).toContain('Contents ↑1% over 2 weeks');
    expect(why({ signal: '', evChange: 0.009 })).toHaveLength(1);
  });

  it('keeps picks priced above market (that filter is for listings)', () => {
    const above = cand({ price: 20, market: 12 });
    expect(rank([above], NO_FILTERS, ship)).toHaveLength(1);
  });
});

describe('live CardTrader prices', () => {
  it('swaps the checked packs\' CardTrader candidates for live ones', () => {
    const all = [cand({ mtgstocksId: 1, store: 'TCGplayer', price: 12 }), cand({ mtgstocksId: 1, store: 'CardTrader', price: 6 }),
      cand({ mtgstocksId: 2, store: 'CardTrader', price: 7, setName: 'B' })];
    const out = withLive(all, [1], [{ mtgstocksId: 1, store: 'CardTrader', url: 'n', title: 'new', language: '', price: 8.19 },
      { mtgstocksId: 99, store: 'CardTrader', url: 'x', title: 'unknown pack', language: 'en', price: 1 }]);
    expect(out.map(c => [c.mtgstocksId, c.store, c.price, c.language])).toEqual([
      [1, 'TCGplayer', 12, 'en'], [2, 'CardTrader', 7, 'en'], [1, 'CardTrader', 8.19, 'en'],
    ]);
  });

  it('checks the CardTrader packs among the best, once', () => {
    const ranked = rank([cand({ mtgstocksId: 1, store: 'CardTrader' }), cand({ mtgstocksId: 2, setName: 'B', store: 'TCGplayer' }),
      cand({ mtgstocksId: 3, setName: 'C', store: 'CardTrader', contents: 5 })], NO_FILTERS, ship);
    // Packs 1 and 3 have CardTrader listings; 2 only TCGplayer (nothing to check live).
    expect(toCheck(ranked, () => false)).toEqual([1, 3]);
    expect(toCheck(ranked, id => id === 1)).toEqual([3]); // 1 checked recently
  });
});

describe('shipping settings', () => {
  it('puts what this browser saved over the defaults', () => {
    const defaults = { CardTrader: 5, 'Card Kingdom': 7 };
    expect(shippingSettings(defaults, null)).toEqual({ perOrder: defaults, packsPerOrder: 3 });
    expect(shippingSettings(defaults, '{nope')).toEqual({ perOrder: defaults, packsPerOrder: 3 });
    expect(shippingSettings(defaults, 'null')).toEqual({ perOrder: defaults, packsPerOrder: 3 });
    expect(shippingSettings(defaults, JSON.stringify({ perOrder: { CardTrader: 3 }, packsPerOrder: 6 })))
      .toEqual({ perOrder: { CardTrader: 3, 'Card Kingdom': 7 }, packsPerOrder: 6 });
  });

  it('takes typed costs of $0 or more and pack counts of 1 or more', () => {
    expect(['4.5', '0', '-1', 'x', ''].map(shippingCost)).toEqual([4.5, 0, 0, 0, 0]);
    expect(['6', '1', '2.7', '0', '-3', 'x'].map(packsPerOrder)).toEqual([6, 1, 2, 1, 1, 1]);
  });
});

describe('confirmed store costs', () => {
  it("ranks a store's confirmed delivered price as is, and compares it with market", () => {
    const [r] = rank([cand({ store: 'Card Kingdom', price: 6.49, delivered: 10.23, market: 9.64, contents: 10.23 })], NO_FILTERS, ship);
    expect([r.delivered, r.confirmed, r.perDollar]).toEqual([10.23, true, 1]);
    expect(reasons(r).some(w => w.includes('under TCGplayer'))).toBe(false); // 6% over, delivered
    const [est] = rank([cand({ price: 9, market: 12 })], NO_FILTERS, ship);
    expect([est.delivered, est.confirmed]).toEqual([11, false]);
    expect(reasons(est)).toContain("25% under TCGplayer's market price ($12.00)"); // listed vs market
  });

  it('filters candidates on the price they cost', () => {
    const ck = cand({ store: 'Card Kingdom', price: 6.49, delivered: 10.23 });
    expect(rank([ck, cand({ mtgstocksId: 2, setName: 'B', price: 9 })], { ...NO_FILTERS, maxPrice: 10 }, ship).map(r => r.setName)).toEqual(['B']);
  });

  it("keeps a live listing's confirmed delivered price", () => {
    const out = withLive([cand({ store: 'Card Kingdom' })], [1], [
      { mtgstocksId: 1, store: 'Card Kingdom', url: 'n', title: 't', language: 'en', price: 6.49, delivered: 10.23, costsIncluded: true },
      { mtgstocksId: 1, store: 'CardTrader', url: 'm', title: 't', language: 'en', price: 7, delivered: 7 },
    ]);
    expect(out.map(c => [c.store, c.delivered])).toEqual([['Card Kingdom', 10.23], ['CardTrader', undefined]]);
  });

  it("drops confirmed stores from the shipping guesses, even old saved ones", () => {
    const saved = JSON.stringify({ perOrder: { 'Card Kingdom': 0, CardTrader: 3 }, packsPerOrder: 6 });
    expect(shippingSettings({ CardTrader: 5, TCGplayer: 4 }, saved, ['Card Kingdom']))
      .toEqual({ perOrder: { CardTrader: 3, TCGplayer: 4 }, packsPerOrder: 6 });
  });
});
