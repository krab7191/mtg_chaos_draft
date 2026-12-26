import { describe, it, expect } from 'vitest';
import { SIGNALS, vsUsualText, priceAlertFrom, ruleKindName, backtestRows, watchAllMessage, perPack, money, pct, age, evText, contentsTone, valueTone, filterRows, windowFor, yearsLabel, mutedStock, alertText, alertsFor, watchFeedback, stockNote, describeRule, isBox, backtestFindings, pricesAsOf, staleNote, BUY_SIGNALS, lifecycleText, lateStart, fewSalesText, type RowLifecycle, priceTone, priceToneText, provenFor, unprovenSignal, signalTable, type FloorRule, type SignalRecord, type TrendRow, type Trend } from './trends';

const trend = (over: Partial<Trend> = {}): Trend => ({
  current: 120, low: 100, lowDay: '2026-03-01', aboveLow: 0.2, change30: -0.02, releasePrice: 150,
  dropFromRelease: 0.2, band: 0.05, signal: 'stable', spark: [150, 120], sparkStart: '2026-01-01',
  historyDays: 300, released: '2026-01-01', ...over,
});
const row = (over: Partial<TrendRow> = {}): TrendRow => ({
  mtgstocksId: 1, name: 'Play Booster Display', setName: 'Set', setCode: 'S', releasedAt: '2026-01-01',
  productType: 'Play Booster Box', marketPrice: 118, packsPerBox: 36, trend: trend(), watch: null, alerts: [], ...over,
});

describe('trends helpers', () => {
  it('splits a box price per pack and passes a pack price through', () => {
    expect(perPack(row())).toBeCloseTo(120 / 36);
    expect(perPack(row({ packsPerBox: undefined, trend: null, marketPrice: 4 }))).toBe(4);
    expect(perPack(row({ trend: null, marketPrice: null }))).toBeNull();
    expect(isBox(row({ packsPerBox: 0 }))).toBe(false);
    // A box whose pack count isn't verified yet: still a box, no per-pack price.
    expect(isBox(row({ box: true, packsPerBox: undefined }))).toBe(true);
    expect(perPack(row({ box: true, packsPerBox: undefined }))).toBeNull();
  });

  it('formats money and signed percentages', () => {
    expect(money(4.5)).toBe('$4.50');
    expect(money(null)).toBe('—');
    expect(pct(0.123)).toBe('+12%');
    expect(pct(-0.08)).toBe('−8%');
    expect(pct(0.0001)).toBe('0%');
    expect(pct(null)).toBe('—');
    expect(pct(Infinity)).toBe('—');
    expect(pct(0.1234, 1)).toBe('+12.3%');
  });

  it('describes how long ago a date was', () => {
    const today = new Date('2026-11-18T00:00:00Z');
    expect(age('2026-11-01', today)).toBe('17 d');
    expect(age('2026-05-18', today)).toBe('6 mo');
    expect(age('2024-05-18', today)).toBe('2.5 yr');
    expect(age('2026-12-09', today)).toBe('in 3 wk');
  });

  it('filters by kind and by watched or floor', () => {
    const rows = [
      row({ mtgstocksId: 1 }),
      row({ mtgstocksId: 2, packsPerBox: undefined, productType: 'Play Booster' }),
      row({ mtgstocksId: 3, watch: { mtgstocksId: 3, priceAlert: null } }),
      row({ mtgstocksId: 4, trend: trend({ signal: 'floor' }) }),
      row({ mtgstocksId: 5, trend: null }),
    ];
    const ids = (r: TrendRow[]) => r.map(x => x.mtgstocksId);
    expect(ids(filterRows(rows, 'box', 'all'))).toEqual([1, 3, 4, 5]);
    expect(ids(filterRows(rows, 'pack', 'all'))).toEqual([2]);
    expect(ids(filterRows(rows, 'box', 'watched'))).toEqual([3]);
    expect(ids(filterRows(rows, 'box', 'floor'))).toEqual([4]);
    // "Needs a look": every alerting row, boxes and packs alike.
    rows[1].alerts = ['new_low'];
    rows[3].alerts = ['floor'];
    expect(ids(filterRows(rows, 'box', 'alerting'))).toEqual([2, 4]);
    expect(ids(filterRows(rows, 'pack', 'alerting'))).toEqual([2, 4]);
  });

  it('says when plenty of stock is what mutes an alert', () => {
    const watch = { mtgstocksId: 1, priceAlert: null };
    const floor = trend({ signal: 'floor' });
    expect(mutedStock(row({ trend: floor, watch, stock: 36 }), BUY_SIGNALS)).toBe(36);
    expect(mutedStock(row({ trend: floor, watch, stock: 19 }), BUY_SIGNALS)).toBeNull(); // alerts normally
    expect(mutedStock(row({ trend: floor, watch: null, stock: 36 }), BUY_SIGNALS)).toBeNull(); // not watched
    expect(mutedStock(row({ trend: trend({ signal: 'rising' }), watch, stock: 36 }))).toBeNull(); // nothing to mute
  });

  it('explains alerts in words', () => {
    const r = row({ trend: trend({ current: 90, dropFromRelease: 0.4 }), watch: { mtgstocksId: 1, priceAlert: 95.5 } });
    expect(alertText(r, 'floor')).toBe('possible floor at $90.00, −40% since release');
    expect(alertText(r, 'drop')).toBe('$90.00, at or under your $95.50 alert');
    expect(alertText(row({ trend: trend({ current: 90, dropFromRelease: 0.4 }), watch: null }), 'drop')).toBe('$90.00, −40% since release');
  });

  it('works out alerts like the API does', () => {
    const w = { mtgstocksId: 1, priceAlert: 80 };
    expect(alertsFor(trend({ signal: 'floor', current: 75 }), w, 0, null, BUY_SIGNALS)).toEqual(['floor', 'drop']);
    expect(alertsFor(trend({ current: 90 }), w)).toEqual([]);
    expect(alertsFor(trend({ signal: 'floor' }), null)).toEqual([]);
    expect(alertsFor(null, w)).toEqual([]);
    // 20+ packs in the collection mute alerts; 19 don't.
    expect(alertsFor(trend({ signal: 'floor' }), w, 19, null, BUY_SIGNALS)).toEqual(['floor']);
    expect(alertsFor(trend({ signal: 'floor' }), w, 20, null, BUY_SIGNALS)).toEqual([]);
    // A store deal alerts too, even with no price history.
    const deal = { store: 'Collector Store', url: 'https://x', price: 40, delivered: 40, marketPrice: 56, discount: 0.29 };
    expect(alertsFor(null, w, 0, deal)).toEqual(['deal']);
    expect(alertsFor(null, null, 0, deal)).toEqual([]);
    expect(alertText(row({ deal }), 'deal')).toBe('$40.00 + shipping & tax at Collector Store, 29% under market');
    expect(alertText(row({ deal: { ...deal, language: 'ja' } }), 'deal')).toBe('$40.00 + shipping & tax at Collector Store (Japanese), 29% under market');
    // An older pack well under its usual price.
    const dip = trend({ current: 4, usual: 5, vsUsual: -0.2, dip: true });
    expect(alertsFor(dip, { mtgstocksId: 1, priceAlert: null }, 0, null, BUY_SIGNALS)).toEqual(['dip']);
    expect(alertText(row({ trend: dip }), 'dip')).toBe('$4.00, 20% under its usual $5.00');
  });

  it('gives watch feedback with or without history', () => {
    expect(watchFeedback(row({ trend: null })).msg).toContain('(no price history yet)');
    expect(watchFeedback(row({ trend: trend({ signal: 'rising' }) }))).toEqual({
      msg: 'Watching Set Play Booster Box. No alert right now (rising).', alerting: false,
    });
    expect(watchFeedback(row({ stock: 36, alerts: [] }))).toEqual({
      msg: 'Watching Set Play Booster Box. Alerts are muted: you have 36 packs.', alerting: false,
    });
  });

  it('describes the value of a pack\'s contents', () => {
    expect(evText(row({}))).toBeNull();
    expect(evText(row({ ev: { value: 43.2, day: '2026-11-19' } }))).toEqual({ value: '$43.20', change: null });
    expect(evText(row({ ev: { value: 43.2, change: 0.061, day: '2026-11-19' } }))!.change).toBe('↑6%');
    expect(evText(row({ ev: { value: 43.2, change: -0.12, day: '2026-11-19' } }))!.change).toBe('↓12%');
    expect(evText(row({ ev: { value: 43.2, change: 0.001, day: '2026-11-19' } }))!.change).toBe('→ flat');
    // Coloured against the row's price.
    expect(contentsTone(row({ trend: trend({ current: 40 }), ev: { value: 43.2, day: 'd' } }))).toBe('good');
    expect(contentsTone(row({ trend: trend({ current: 43 }), ev: { value: 43.2, day: 'd' } }))).toBe('even');
    expect(contentsTone(row({ trend: trend({ current: 50 }), ev: { value: 43.2, day: 'd' } }))).toBe('even');
    // Only a price under the contents is called out; over is the usual.
    expect([0.5, 0.9, 0.985, 1, 1.5, 3].map(r => valueTone(r * 10, 10)))
      .toEqual(['great', 'good', 'good', 'even', 'even', 'even']);
    expect(valueTone(10, 0)).toBeNull();
    expect(contentsTone(row({ trend: null, marketPrice: null, ev: { value: 1, day: 'd' } }))).toBeNull();
    expect(contentsTone(row({}))).toBeNull();
    expect(contentsTone(row({ trend: trend({ current: 40 }), ev: { value: 43.2, day: 'd' }, priceDoubt: 'x' }))).toBeNull();
  });

  it('opens the trends window wide enough for the oldest watched pack', () => {
    const today = new Date('2026-11-19');
    const watch = { mtgstocksId: 1, priceAlert: null };
    expect(windowFor([row({ releasedAt: '2026-01-01', watch })], today)).toBe(1);
    expect(windowFor([row({ releasedAt: '2023-06-01', watch })], today)).toBe(5);
    expect(windowFor([row({ releasedAt: '2007-02-02', watch }), row({ releasedAt: '2026-01-01', watch })], today)).toBe(30);
    expect(windowFor([row({ releasedAt: '2001-01-01', watch: null })], today)).toBe(0); // unwatched: no effect
    expect([1, 2, 30].map(yearsLabel)).toEqual(['year', '2 years', 'all years']);
  });

  it('notes low stock only', () => {
    expect(stockNote(row({ stock: 0 }))).toBe('you own none');
    expect(stockNote(row({ stock: undefined }))).toBe('you own none');
    expect(stockNote(row({ stock: 6 }))).toBe('you own 6');
    expect(stockNote(row({ stock: 10 }))).toBeNull();
  });

  it('describes a floor rule, leaving out a zero drop', () => {
    expect(describeRule({ minAge: 150, drop: 0.1, window: 14, band: 0.12, near: 0.1 }))
      .toBe('released at least 150 days ago, at least 10% below its release price, moving within a 12% range for the last 14 days, within 10% of its lowest price since release');
    expect(describeRule({ minAge: 150, drop: 0, window: 14, band: 0.08, near: 0.2 })).not.toContain('below its release price');
  });

  it('describes the recent-low requirement', () => {
    expect(describeRule({ minAge: 180, drop: 0.2, window: 14, band: 0.2, near: 0.05, recent: 60 }))
      .toContain('within 5% of its lowest price since release, with that low reached in the last 60 days');
  });

  it('raises and explains a new-low alert', () => {
    const t = trend({ newLow: true, prevLow: 112.5, current: 108 });
    expect(alertsFor(t, { mtgstocksId: 1, priceAlert: null }, 0, null, BUY_SIGNALS)).toEqual(['new_low']);
    expect(alertText(row({ trend: t }), 'new_low')).toBe('new low at $108.00, below its previous low of $112.50');
  });

  it('labels every signal with a word, an icon and a hint', () => {
    expect(SIGNALS).toEqual({
      floor:    { label: 'Possible floor', icon: '◆', hint: 'Fell a lot since release, then held steady near its low' },
      climbing: { label: 'Climbing', icon: '↗', hint: 'Up 25%+ over the past year and not falling: waiting has rarely paid off' },
      falling:  { label: 'Falling', icon: '↓', hint: 'Down 5%+ over the last 30 days' },
      rising:   { label: 'Rising', icon: '↑', hint: 'Up 5%+ over the last 30 days' },
      stable:   { label: 'Stable', icon: '–', hint: 'Not moving much' },
      new:      { label: 'New', icon: '★', hint: 'Just released: hype prices' },
      preorder: { label: 'Preorder', icon: '…', hint: 'Not released yet' },
    });
  });

  it('switches age units exactly at 0 days, 60 days and 2 years', () => {
    const today = new Date('2026-11-18T00:00:00Z');
    const ago = (days: number) => new Date(today.getTime() - days * 86_400_000).toISOString();
    expect(age(ago(0), today)).toBe('0 d');
    expect(age(ago(59), today)).toBe('59 d');
    expect(age(ago(60), today)).toBe('2 mo');
    expect(age(ago(729), today)).toBe('24 mo');
    expect(age(ago(730), today)).toBe('2.0 yr');
  });

  it('sizes the window exactly: a pack one year old fits the 1-year window', () => {
    const released = new Date('2025-01-01T00:00:00Z');
    const watch = { mtgstocksId: 1, priceAlert: null };
    const oneYear = new Date(released.getTime() + 365.25 * 86_400_000);
    expect(windowFor([row({ releasedAt: released.toISOString(), watch })], oneYear)).toBe(1);
    // Older than the widest window still gets the widest.
    expect(windowFor([row({ releasedAt: '1960-01-01', watch })], oneYear)).toBe(30);
  });

  it('alerts at exactly the watch\'s price, not a cent over', () => {
    const w = { mtgstocksId: 1, priceAlert: 99.5 };
    expect([99.49, 99.5, 99.51].map(current => alertsFor(trend({ current }), w))).toEqual([['drop'], ['drop'], []]);
  });

  it('words a deal only for a deal alert with a deal', () => {
    const deal = { store: 'S', url: 'u', price: 40, delivered: 40, marketPrice: 56, discount: 0.29 };
    const r = row({ trend: trend({ current: 90, dropFromRelease: 0.4 }), deal });
    expect(alertText(r, 'floor')).toBe('possible floor at $90.00, −40% since release');
    expect(alertText(row({ trend: trend({ current: 90, dropFromRelease: 0.4 }) }), 'deal')).toContain('since release');
  });

  it('mutes from exactly 20 packs, deals included', () => {
    const watch = { mtgstocksId: 1, priceAlert: null };
    const deal = { store: 'S', url: 'u', price: 40, delivered: 40, marketPrice: 56, discount: 0.29 };
    expect(mutedStock(row({ trend: trend({ signal: 'floor' }), watch, stock: 20 }), BUY_SIGNALS)).toBe(20);
    expect(mutedStock(row({ trend: trend(), watch, stock: 30, deal }))).toBe(30); // only a deal to mute
    expect(watchFeedback(row({ stock: 20, alerts: [] })).msg).toBe('Watching Set Play Booster Box. Alerts are muted: you have 20 packs.');
  });

  it('puts each value tone\'s limit on the right side', () => {
    expect([79.9, 80, 98.9, 99].map(p => valueTone(p, 100))).toEqual(['great', 'good', 'good', 'even']);
    expect(valueTone(10, -5)).toBeNull();
    expect(valueTone(10, null)).toBeNull();
  });
});

describe('trends page helpers', () => {
  it('reads a price alert typed in dollars, to the cent', () => {
    expect(['', '  ', '340', ' 99.50 ', '99.999', '0.01', '1000000', '0', '0.004', '1000000.01', '-5', 'x'].map(priceAlertFrom))
      .toEqual([null, null, 340, 99.5, 100, 0.01, 1_000_000, undefined, undefined, undefined, undefined, undefined]);
  });

  it('names rule kinds and lays out backtest results', () => {
    expect([ruleKindName('collector'), ruleKindName('regular')]).toEqual(['Collector packs & boxes', 'Regular packs & boxes']);
    expect(backtestRows({ products: 40, coverage: 0.5, hit5: 0.31, hit10: 0.5, median: 0.1, mean: 0.124, falseRate: 0.2 })).toEqual([
      ['Alerts within 5% of the eventual low', '31%'],
      ['Alerts within 10% of the eventual low', '50%'],
      ['Bought above the eventual low (median)', '10%'],
      ['Bought above the eventual low (average)', '12%'],
      ['Fired on', '50% of products'],
      ['Price fell another 10%+ afterwards', '20%'],
    ]);
    expect(backtestRows({ products: 1, coverage: 0, median: 0, mean: 0, falseRate: 0 }).slice(0, 2).map(r => r[1])).toEqual(['0%', '0%']);
  });

  it('words the watch-all toast', () => {
    expect(watchAllMessage(true, 5, 2)).toEqual({ msg: 'Watching 5 · 2 already alerting (see the top of the page)', type: 'success' });
    expect(watchAllMessage(true, 5, 0)).toEqual({ msg: 'Watching 5 · none alerting right now', type: 'info' });
    expect(watchAllMessage(false, 3, 1)).toEqual({ msg: 'Stopped watching 3', type: 'info' });
  });

  it('says how a price compares with its usual one', () => {
    expect([-0.18, 0.05, 0.004, -0.004, null, undefined].map(vsUsualText))
      .toEqual(['18% under usual', '5% over usual', 'at usual', 'at usual', null, null]);
  });

  it("words a deal at a store with confirmed costs as delivered", () => {
    const deal = { store: 'Card Kingdom', url: 'u', price: 4, delivered: 7.47, costsIncluded: true, marketPrice: 9.64, discount: 0.225 };
    expect(alertText(row({ deal }), 'deal')).toBe('$7.47 delivered at Card Kingdom ($4.00 + shipping & tax), 23% under market');
    expect(alertText(row({ deal: { ...deal, language: 'ja' } }), 'deal')).toBe('$7.47 delivered at Card Kingdom (Japanese) ($4.00 + shipping & tax), 23% under market');
  });

  it('words backtest findings, regular first, against waiting', () => {
    const m = (hit5: number, median: number) => ({ products: 0, coverage: 0.5, median, mean: median, falseRate: 0, hit5 });
    const lines = backtestFindings({ ranAt: 'x', kinds: {
      collector: { products: 75, current: {} as FloorRule, currentMetrics: m(0.24, 0.14), tunedMetrics: m(0.11, 0.21),
        baselineMetrics: m(0.12, 0.18), baselineDay: 90, proposed: false },
      regular: { products: 104, current: {} as FloorRule, currentMetrics: m(0.51, 0.045), tunedMetrics: m(0.35, 0.089),
        baselineMetrics: m(0.12, 0.165), baselineDay: 90, proposed: true },
    } });
    expect(lines).toEqual([
      "Regular packs & boxes (104 products): on release years it wasn't tuned on, 35% of floor alerts landed within 5% of the eventual low (median 9% above it); buying 90 days after release: 12% (median 17% above). The current rule scores 51%, but it was picked on much of this same history, so that's optimistic. A new rule was proposed.",
      "Collector packs & boxes (75 products): on release years it wasn't tuned on, 11% of floor alerts landed within 5% of the eventual low (median 21% above it); buying 90 days after release: 12% (median 18% above). Floor alerts did no better than waiting. The current rule scores 24%, but it was picked on much of this same history, so that's optimistic. Kept the current rule.",
    ]);
    // Too few products; an older run without the baseline; a tie with waiting counts as no better.
    expect(backtestFindings({ ranAt: 'x', kinds: {
      collector: { products: 3, current: {} as FloorRule, currentMetrics: m(0, 0), tunedMetrics: m(0, 0), proposed: false, note: 'only 3 products with enough history; need 30' },
      regular: { products: 40, current: {} as FloorRule, currentMetrics: m(0.3, 0.1), tunedMetrics: { products: 40, coverage: 0.5, median: 0.1, mean: 0.1, falseRate: 0 }, proposed: false },
    } })).toEqual([
      "Regular packs & boxes (40 products): on release years it wasn't tuned on, 0% of floor alerts landed within 5% of the eventual low (median 10% above it). The current rule scores 30%, but it was picked on much of this same history, so that's optimistic. Kept the current rule.",
      'Collector packs & boxes: not tested (only 3 products with enough history; need 30).',
    ]);
    expect(backtestFindings({ ranAt: 'x', kinds: { regular: { products: 9, current: {} as FloorRule,
      currentMetrics: m(0.2, 0), tunedMetrics: m(0.1, 0), baselineMetrics: m(0.1, 0), baselineDay: 90, proposed: false } } })[0])
      .toContain('Floor alerts did no better than waiting.');
  });

  it('dates the prices and flags a row whose price stopped updating', () => {
    const at = (lastDay?: string) => row({ trend: trend({ lastDay }) });
    expect(pricesAsOf([at('2026-12-01T00:00:00Z'), at('2026-12-06T00:00:00Z'), at(undefined), row({ trend: null })])).toBe('2026-12-06');
    expect(pricesAsOf([row({ trend: null })])).toBeNull();
    expect(staleNote(at('2026-12-03T00:00:00Z'), '2026-12-06')).toBe('price from 2026-12-03');
    expect(staleNote(at('2026-12-04T00:00:00Z'), '2026-12-06')).toBeNull(); // 2 days behind: fine
    expect(staleNote(at(undefined), '2026-12-06')).toBeNull();
    expect(staleNote(at('2026-12-03'), null)).toBeNull();
  });

  it('alerts only on proven buy signals, per kind, and fades the rest', () => {
    const w = { mtgstocksId: 1, priceAlert: null };
    const proven = { regular: ['climbing'], collector: ['climbing', 'rising'] };
    const collector = row({ productType: 'Collector Booster', trend: trend({ signal: 'rising' }) });
    const regular = row({ productType: 'Play Booster', trend: trend({ signal: 'rising' }) });
    expect(provenFor(collector, proven)).toEqual(['climbing', 'rising']);
    expect(provenFor(regular, proven)).toEqual(['climbing']);
    expect(provenFor(regular, undefined)).toEqual([]);
    expect(alertsFor(collector.trend, w, 0, null, provenFor(collector, proven))).toEqual(['rising']);
    expect(alertsFor(regular.trend, w, 0, null, provenFor(regular, proven))).toEqual([]);
    expect(alertsFor(trend({ signal: 'climbing' }), w, 0, null, ['climbing'])).toEqual(['climbing']);
    expect(alertsFor(trend({ signal: 'floor', dip: true, newLow: true }), w, 0, null, ['climbing'])).toEqual([]);
    expect(alertsFor(trend({ signal: 'stable' }), w, 0, null, BUY_SIGNALS)).toEqual([]); // not a buy signal
    // Faded: a buy signal without a proven edge; descriptive signals never are.
    expect(unprovenSignal(row({ trend: trend({ signal: 'floor' }) }), ['climbing'])).toBe(true);
    expect(unprovenSignal(row({ trend: trend({ signal: 'climbing' }) }), ['climbing'])).toBe(false);
    expect(unprovenSignal(row({ trend: trend({ signal: 'stable' }) }), [])).toBe(false);
    expect(unprovenSignal(row({ trend: null }), [])).toBe(false);
    expect(alertText(row({ trend: trend({ current: 50, change365: 0.3 }) }), 'climbing')).toBe('$50.00, +30% in a year and not falling: waiting rarely pays');
    expect(alertText(row({ trend: trend({ current: 50, change365: undefined }) }), 'climbing')).toBe('$50.00, not falling: waiting rarely pays');
    expect(alertText(row({ trend: trend({ current: 50, change30: 0.07 }) }), 'rising')).toBe('$50.00, +7% over 30 days: waiting rarely pays');
    expect(alertText(row({ trend: trend({ current: 50, change30: null }) }), 'rising')).toBe('$50.00, rising: waiting rarely pays');
    expect(SIGNALS.rising.hint).not.toMatch(/climbing/i);
  });

  it('lays out signal track records with a verdict, in a fixed order', () => {
    const rec = (over: Partial<SignalRecord>): SignalRecord =>
      ({ onsets: 30, products: 12, hit5: 0.5, typicalHit5: 0.5, saved: 0.08, typicalSaved: 0.08, buy: true, proven: false, ...over });
    const rows = signalTable({
      new: rec({ buy: false, hit5: 0.02, typicalHit5: 0.12 }),
      stable: rec({ buy: false }),
      floor: rec({}),
      climbing: rec({ proven: true }),
      mystery: rec({}),
    });
    expect(rows.map(r => [r.name, r.verdict])).toEqual([
      ['↗ Climbing', 'Proven: alerts'],
      ['◆ Possible floor', 'No proven edge: no alerts'],
      ['– Stable', 'Describes the price, not a buy signal'],
      ['★ New', 'Buying then was worse than usual'],
    ]);
    expect(signalTable(undefined)).toEqual([]);
  });

  it('colours a price by how far it is over its 6-month low, each band inclusive', () => {
    const at = (over: number) => priceTone(trend({ aboveRecentLow: over, recentLow: 10 }));
    expect([0, 0.03, 0.031, 0.1, 0.11, 0.2, 0.21, 0.35, 0.36, 0.6, 0.61, 2].map(at)).toEqual(
      ['great', 'great', 'good', 'good', 'even', 'even', 'high', 'high', 'higher', 'higher', 'highest', 'highest']);
    expect(priceTone(null)).toBeNull();
    expect(priceTone(trend({ aboveRecentLow: undefined }))).toBeNull();
    expect(priceTone(trend({ aboveRecentLow: 1, signal: 'new' }))).toBeNull();
    expect(priceTone(trend({ aboveRecentLow: 1, signal: 'preorder' }))).toBeNull();
    expect(priceToneText(trend({ aboveRecentLow: 0.004, recentLow: 10 }))).toBe('At its lowest of the last 6 months (7-day median)');
    expect(priceToneText(trend({ aboveRecentLow: 0.42, recentLow: 10 }))).toBe('42% above its lowest of the last 6 months ($10.00, 7-day median)');
    expect(priceToneText(trend({}))).toBe('At its lowest of the last 6 months (7-day median)');
  });

  it('words an old product by its age in years and the record of products that old', () => {
    const old: RowLifecycle = { month: 374, stage: 'past', bottomFrom: 3, bottomTo: 16, fromYear: 2021, toYear: 2026,
      ahead: { change: 0, up: 0.48, n: 96 }, ageBand: { fromMonths: 240, up: 0.48, products: 96 } };
    const t = lifecycleText(old, '1995-06-03');
    expect(t.label).toBe('31 years · usually flat next 3 mo');
    expect(t.sub).toBeNull();
    expect(t.title).toBe('31 years since release. Products 20+ years old moved +0.0% over the next 3 months (median of 96 products, ' +
      "prices 2021–2026), rising 48% of the time. Old sets move slowly: the release-curve records of newer sets don't apply. " +
      'Typical moves, not a forecast.');
    const seven = lifecycleText({ ...old, month: 86, ahead: { change: 0.014, up: 0.58, n: 124 }, ageBand: { fromMonths: 60, toMonths: 120, up: 0.58, products: 124 } }, undefined);
    expect(seven.label).toBe('7 years · usually +1% next 3 mo');
    // +0.5% is flat, not a rounded-up +1%.
    expect(lifecycleText({ ...old, month: 160, ahead: { change: 0.005, up: 0.53, n: 114 }, ageBand: { fromMonths: 120, toMonths: 240, up: 0.53, products: 114 } }, undefined).label)
      .toBe('13 years · usually flat next 3 mo');
    expect(seven.title).toContain('Products 5–10 years old moved +1.4%');
    // An old collector product without a record: just its age.
    expect(lifecycleText({ ...old, month: 86, ahead: undefined, ageBand: undefined }, undefined).label).toBe('7 years');
    expect(lifecycleText({ ...old, month: 30, ahead: { change: -0.02, up: 0.4, n: 9 }, ageBand: undefined }, undefined).label).toBe('2 years · usually −2% next 3 mo');
    expect(lifecycleText({ ...old, month: 23, ahead: undefined, ageBand: undefined }, undefined).label).toBe('Month 23');
  });

  it('words a lifecycle: stage, price against the usual at that age, and where the curve comes from', () => {
    const l = (over: Partial<RowLifecycle> = {}): RowLifecycle => ({
      month: 5, stage: 'bottom', typical: { median: 0.86, lo: 0.72, hi: 0.95, n: 98 }, ratio: 0.7,
      bottomFrom: 3, bottomTo: 16, fromYear: 2021, toYear: 2026, ahead: { change: 0.013, up: 0.56, n: 1164 }, ...over,
    });
    const cheap = lifecycleText(l(), '2025-02-14');
    expect(cheap.label).toBe('Month 5 · usually +1% next 3 mo');
    expect(cheap.sub).toBe('0.70× release · usual 0.86×');
    expect(cheap.title).toBe('Month 5 since release. Products like this have usually hit their lowest price between months 3 and 16 ' +
      'after release (the middle half of them): this one is in that window. Over the next 3 months, products at this stage moved +1.3% (median), rising 56% of the time. ' +
      'At this age they usually sell at 0.72×–0.95× their release price (median 0.86×). ' +
      'This one is at 0.70×. Cheaper than most at this age; in the past such products went on to rise less, not more. ' +
      'From 2021–2026 releases other than 2025. Typical moves, not a forecast: sets vary a lot.');
    const pricey = lifecycleText(l({ ratio: 1.2, stage: 'past' }), '2025-02-14');
    expect(pricey.label).toBe('Month 5 · usually +1% next 3 mo');
    expect(pricey.title).toContain('this one is past that window.');
    expect(pricey.title).toContain('Pricier than most at this age; in the past such products kept rising more.');
    const falling = lifecycleText(l({ ratio: 0.9, stage: 'falling', ahead: { change: -0.04, up: 0.36, n: 238 } }), '2025-02-14');
    expect(falling.label).toBe('Month 5 · usually −4% next 3 mo');
    expect(falling.title).toContain("this one hasn't reached that window yet.");
    expect(falling.title).toContain('moved −4.0% (median), rising 36% of the time.');
    expect(falling.title).not.toContain('than most');
    // The middle half's edges count as usual.
    expect(lifecycleText(l({ ratio: 0.72 }), undefined).title).not.toContain('than most');
    expect(lifecycleText(l({ ratio: 0.95 }), undefined).title).not.toContain('than most');
    expect(lifecycleText(l({ ahead: undefined }), undefined).title).not.toContain('next 3 months');
    expect(lifecycleText(l({ ahead: undefined }), undefined).label).toBe('Month 5');
    const noRatio = lifecycleText(l({ ratio: undefined }), '2019-01-19');
    expect(noRatio.sub).toBe('usual 0.86× release');
    expect(noRatio.title).toContain("doesn't start at release");
    expect(noRatio.title).toContain('From 2021–2026 releases. ');
    const old = lifecycleText(l({ typical: undefined, ratio: undefined }), undefined);
    expect(old.sub).toBeNull();
    expect(old.title).not.toContain('At this age');
  });

  it('says when "since release" only runs from a later start of our price history', () => {
    const t = (releasePriceDay?: string) => trend({ releasePriceDay });
    expect(lateStart(t('2021-06-08T00:00:00Z'), '2019-01-19')).toEqual({
      since: 'since Jun 2021',
      title: 'Our price history starts 2021-06-08, 29 months after release: this is the change since then, not since release.',
    });
    expect(lateStart(t('2026-08-20'), '2026-07-30')?.title).toContain(', 3 weeks after release');
    expect(lateStart(t('2026-09-28'), '2026-07-30')?.title).toContain(', 9 weeks after release'); // 60 days
    expect(lateStart(t('2026-09-29'), '2026-07-30')?.title).toContain(', 2 months after release'); // 61 days
    expect(lateStart(t('2026-08-12'), '2026-07-30')).toBeNull(); // within 2 weeks: from release
    expect(lateStart(t('2026-08-13'), '2026-07-30')).toBeNull(); // exactly 2 weeks
    expect(lateStart(t('2026-08-14'), '2026-07-30')?.since).toBe('since Aug 2026');
    expect(lateStart(t(undefined), '2026-07-30')).toBeNull();
    expect(lateStart(t('2026-08-20'), undefined)).toBeNull();
  });
});

describe('few sales', () => {
  it('notes a product whose market price rarely changes', () => {
    expect([undefined, 3, 12].map(fewSalesText)).toEqual(['', '', '']);
    expect(fewSalesText(0)).toBe("Few sales: its market price hasn't changed in 90 days, so it's an old sale and a rough guide");
    expect(fewSalesText(1)).toBe("Few sales: its market price changed only once in 90 days, so it's a rough guide");
    expect(fewSalesText(2)).toBe("Few sales: its market price changed only twice in 90 days, so it's a rough guide");
  });
});
