import { describe, it, expect } from 'vitest';
import { rank, topPicks, reasons, verdict, isDeal, perPackText, withLive, toCheck, shippingSettings, shippingCost, packsPerOrder, type Candidate } from './bestdeals';
import type { RowLifecycle } from './trends';
import { NO_FILTERS } from './deals';

const cand = (over: Partial<Candidate> = {}): Candidate => ({
  mtgstocksId: 1, setName: 'Set A', productType: 'Booster Pack', releasedAt: '2007-01-01', store: 'CardTrader',
  url: 'u', title: 't', language: 'en', price: 10, market: 12, contents: 12, signal: 'stable', expected: 0, expectedFrom: '', ...over,
});
const ship = { perOrder: { CardTrader: 6, 'Card Kingdom': 0, TCGplayer: 0 }, packsPerOrder: 3 };
const lifecycle = (over: Partial<RowLifecycle> = {}): RowLifecycle => ({
  month: 14, stage: 'past', bottomFrom: 3, bottomTo: 9, fromYear: 2021, toYear: 2026, ahead: { change: 0.06, up: 0.72, n: 500 }, ...over,
});

describe('best deals ranking', () => {
  it('scores how far under today\'s market price it is, delivered; the outlook doesn\'t change the score', () => {
    const [r] = rank([cand()], NO_FILTERS, ship);
    expect(r.delivered).toBe(12); // $10 + $6 / 3 packs
    expect([r.later, r.score]).toEqual([12, 0]);
    const up = rank([cand({ expected: 0.1 })], NO_FILTERS, ship)[0];
    expect([up.later, up.score]).toEqual([expect.closeTo(13.2), 0]);
    const cheap = rank([cand({ price: 8 })], NO_FILTERS, ship)[0];
    expect(cheap.score).toBeCloseTo(1 - 10 / 12);
    expect(verdict(cheap)).toBe("17% under TCGplayer's market price ($12.00), with estimated shipping");
    expect(verdict(rank([cand({ price: 13 })], NO_FILTERS, ship)[0])).toBe("25% over TCGplayer's market price ($12.00), with estimated shipping");
    expect(verdict(rank([cand({ delivered: 9 })], NO_FILTERS, ship)[0])).toBe("25% under TCGplayer's market price ($12.00)");
  });

  it('leaves out what the hide filters hide, live listings too', () => {
    const f = { ...NO_FILTERS, hideOwned: true };
    const all = [cand({ stock: 5 }), cand({ mtgstocksId: 2, stock: 4 })];
    expect(rank(all, f, ship).map(r => r.mtgstocksId)).toEqual([2]);
    const live = withLive(all, [1], [{ mtgstocksId: 1, store: 'CardTrader', url: 'n', title: 't', language: 'en', price: 1 }]);
    expect(rank(live, f, ship).map(r => r.mtgstocksId)).toEqual([2]);
  });

  it('a deal is a store listing under market; TCGplayer at market is the yardstick', () => {
    const [deal, atMarket, tcgCheap, over] = [cand({ price: 8 }), cand({ price: 10 }), cand({ store: 'TCGplayer', price: 8 }), cand({ price: 13 })]
      .map(c => rank([c], NO_FILTERS, ship)[0]);
    expect([deal, atMarket, tcgCheap, over].map(isDeal)).toEqual([true, false, false, false]);
  });

  it('says when a product sells rarely, right under the verdict', () => {
    const [r] = rank([cand({ price: 8, priceChanges: 2 })], NO_FILTERS, ship);
    expect(reasons(r)[1]).toBe("Few sales: its market price changed only twice in 90 days, so it's a rough guide");
    expect(reasons(rank([cand({ price: 8, priceChanges: 9 })], NO_FILTERS, ship)[0]).some(w => w.startsWith('Few sales'))).toBe(false);
  });

  it('warns when the product usually falls below what this costs', () => {
    const down = rank([cand({ price: 8, expected: -0.2, expectedFrom: 'signal', signal: 'new' })], NO_FILTERS, ship)[0];
    expect(reasons(down)).toContain('Usually about $9.60 in 3 months, under this price: waiting may pay');
    // A smaller fall that stays above the price: no warning.
    const mild = rank([cand({ price: 8, expected: -0.1, expectedFrom: 'signal', signal: 'new' })], NO_FILTERS, ship)[0];
    expect(reasons(mild).some(w => w.includes('waiting may pay'))).toBe(false);
  });

  it('shipping can change the order', () => {
    const ct = cand({ mtgstocksId: 1, setName: 'A', store: 'CardTrader', price: 9 });    // 1 − 11 / 12 = 8%
    const ck = cand({ mtgstocksId: 2, setName: 'B', store: 'Card Kingdom', price: 10 }); // 1 − 10 / 12 = 17%
    expect(rank([ct, ck], NO_FILTERS, ship).map(r => r.setName)).toEqual(['B', 'A']);
    expect(rank([ct, ck], NO_FILTERS, { ...ship, perOrder: { CardTrader: 0 } }).map(r => r.setName)).toEqual(['A', 'B']);
  });

  it('a store without a shipping setting is charged a cautious $8 per order, not $0', () => {
    const [r] = rank([cand({ store: 'Some Shop', price: 4.5 })], NO_FILTERS, ship);
    expect(r.delivered).toBeCloseTo(4.5 + 8 / 3);
  });

  it('a box ships as its own order and shows its delivered price per pack', () => {
    const [box] = rank([cand({ productType: 'Play Booster Box', packsPerBox: 30, price: 100, market: 120 })], NO_FILTERS, ship);
    expect(box.delivered).toBe(106); // the whole $6 order, not a third of it
    expect(perPackText(box)).toBe('$3.53/pack · 30 packs');
    expect(perPackText(rank([cand()], NO_FILTERS, ship)[0])).toBe('');
  });

  it('the max price filter compares a box per pack', () => {
    const box = cand({ productType: 'Play Booster Box', packsPerBox: 30, price: 100, market: 120, delivered: 105 });
    expect(rank([box], { ...NO_FILTERS, maxPrice: 4 }, ship)).toHaveLength(1);  // $3.50 a pack
    expect(rank([box], { ...NO_FILTERS, maxPrice: 3 }, ship)).toHaveLength(0);
  });

  it('keeps 3 different sets, and an excluded language is replaced by the next pack', () => {
    const all = [
      cand({ mtgstocksId: 1, setName: 'A', market: 30, language: 'fr' }),
      cand({ mtgstocksId: 1, setName: 'A', market: 28, url: 'a2' }),
      cand({ mtgstocksId: 2, setName: 'B', market: 25 }),
      cand({ mtgstocksId: 3, setName: 'C', market: 20, language: 'fr' }),
      cand({ mtgstocksId: 4, setName: 'D', market: 15 }),
    ];
    expect(topPicks(rank(all, NO_FILTERS, ship)).map(r => `${r.setName}/${r.language}`)).toEqual(['A/fr', 'B/en', 'C/fr']);
    const noFrench = topPicks(rank(all, { ...NO_FILTERS, languages: ['en'] }, ship));
    expect(noFrench.map(r => `${r.setName}/${r.language}`)).toEqual(['A/en', 'B/en', 'D/en']);
    expect(topPicks(rank(all, { ...NO_FILTERS, maxPrice: 5 }, ship))).toEqual([]);
  });

  it('explains an old product from the record of products its age', () => {
    const band = { fromMonths: 240, up: 0.48, products: 96 };
    const old = rank([cand({ setName: 'Planeshift', productType: 'Booster Box', packsPerBox: 36, price: 1499.99, delivered: 1620, market: 2350,
      signal: 'climbing', expected: 0, expectedFrom: 'age', ageBand: band, contents: 0 })], NO_FILTERS, ship)[0];
    expect(reasons(old).slice(0, 2)).toEqual([
      "31% under TCGplayer's market price ($2350.00)",
      'Products 20+ years old moved 0% over the next 3 months (up 48% of the time)',
    ]);
    const mid = rank([cand({ signal: 'climbing', expected: 0.019, expectedFrom: 'age', ageBand: { fromMonths: 120, toMonths: 240, up: 0.53, products: 121, climbing: true } })], NO_FILTERS, ship)[0];
    expect(reasons(mid)).toContain('↗ Climbing: climbing products 10–20 years old were up ~2% 3 months later');
    const slow = rank([cand({ expected: 0.014, expectedFrom: 'age', ageBand: { fromMonths: 60, toMonths: 120, up: 0.58, products: 124 } })], NO_FILTERS, ship)[0];
    expect(reasons(slow)).toContain('Products 5–10 years old moved +1% over the next 3 months (up 58% of the time)');
    const flat = rank([cand({ expected: 0.005, expectedFrom: 'age', ageBand: { fromMonths: 120, toMonths: 240, up: 0.53, products: 114 } })], NO_FILTERS, ship)[0];
    expect(reasons(flat)).toContain('Products 10–20 years old moved +0.5% over the next 3 months (up 53% of the time)');
    const dip = rank([cand({ expected: -0.004, expectedFrom: 'age', ageBand: { fromMonths: 240, up: 0.45, products: 79 } })], NO_FILTERS, ship)[0];
    expect(reasons(dip)).toContain('Products 20+ years old moved −0.4% over the next 3 months (up 45% of the time)');
    // No band sent: no outlook.
    expect(reasons(rank([cand({ expectedFrom: 'age' })], NO_FILTERS, ship)[0])).toContain('No price outlook: not enough history for products like this');
  });

  it('explains each pick', () => {
    const [r] = rank([cand({ price: 9, market: 12, contents: 13.66, signal: 'climbing', expected: 0.082, expectedFrom: 'signal', evChange: 0.05, aboveRecentLow: 0.2 })], NO_FILTERS, ship);
    expect(reasons(r)).toEqual([
      "8% under TCGplayer's market price ($12.00), with estimated shipping",
      '↗ Climbing: products like this were up ~8% 3 months later, so waiting rarely pays',
      '20% over its lowest of the last 6 months',
      'Sellable cards inside: $13.66 (↑5% over 2 weeks)',
    ]);
    const tcg = reasons(rank([cand({ store: 'TCGplayer', price: 12, signal: 'new', expected: -0.065, expectedFrom: 'signal', contents: 0 })], NO_FILTERS, ship)[0]);
    expect(tcg).toEqual([
      "0% under TCGplayer's market price ($12.00), with estimated shipping",
      'New set: usually ~7% cheaper 3 months on', // 6.5% rounds up
      'Usually about $11.22 in 3 months, under this price: waiting may pay',
    ]);
    expect(reasons(rank([cand({ store: 'TCGplayer', price: 12, signal: 'rising', expected: 0.077, expectedFrom: 'signal' })], NO_FILTERS, ship)[0]))
      .toContain('↑ Rising: Collector products like this were up ~8% 3 months later');
  });

  it('words the lifecycle stage, a missing outlook, the 6-month low and contents', () => {
    const why = (over: Partial<Candidate>) => reasons(rank([cand({ store: 'TCGplayer', price: 10, market: 10, ...over })], NO_FILTERS, ship)[0]);
    expect(why({ expected: 0.06, expectedFrom: 'stage', lifecycle: lifecycle() }))
      .toContain('Month 14, past the usual bottom: products at this stage moved +6% over the next 3 months (up 72% of the time)');
    expect(why({ expected: -0.04, expectedFrom: 'stage', lifecycle: lifecycle({ month: 2, stage: 'falling', ahead: { change: -0.04, up: 0.36, n: 200 } }) }))
      .toContain('Month 2, before the usual bottom: products at this stage moved −4% over the next 3 months (up 36% of the time)');
    expect(why({ expectedFrom: 'stage' })).toContain('No price outlook: not enough history for products like this');
    expect(why({})).toContain('No price outlook: not enough history for products like this');
    expect(why({ aboveRecentLow: 0.004 })).toContain('At its lowest of the last 6 months');
    expect(why({ evChange: -0.05 })).toContain('Sellable cards inside: $12.00 (↓5% over 2 weeks)');
    expect(why({ evChange: 0.009 })).toContain('Sellable cards inside: $12.00');
    expect(why({ contents: 0 }).some(w => w.startsWith('Sellable'))).toBe(false);
    // At market, no outlook, no low, no contents: the verdict and the missing outlook.
    expect(why({ contents: 0 })).toEqual(["0% under TCGplayer's market price ($10.00), with estimated shipping", 'No price outlook: not enough history for products like this']);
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
    expect([r.delivered, r.confirmed]).toEqual([10.23, true]);
    expect(reasons(r).some(w => w.includes('under TCGplayer'))).toBe(false); // 6% over, delivered
    const [est] = rank([cand({ price: 9, market: 12 })], NO_FILTERS, ship);
    expect([est.delivered, est.confirmed]).toEqual([11, false]);
    expect(reasons(est)).toContain("8% under TCGplayer's market price ($12.00), with estimated shipping"); // $9 + $2 shipping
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
