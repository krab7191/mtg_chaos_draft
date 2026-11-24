import { describe, it, expect } from 'vitest';
import { clampPrice, chanceWeights, weightedIndex, oddsPct, parsePodSize, parseHistory, statePrefs, packsPerSlot, positiveOrZero, type PriceLimits } from './roll';

const none: PriceLimits = { priceFloor: 0, priceCap: 0, quantityCap: 0 };

describe('the draft roller', () => {
  it('holds prices between the floor and the cap, both included', () => {
    const limits = { ...none, priceFloor: 3, priceCap: 20 };
    expect([1, 3, 10, 20, 50].map(p => clampPrice(p, limits))).toEqual([3, 3, 10, 20, 20]);
    expect([1, 50].map(p => clampPrice(p, none))).toEqual([1, 50]); // 0: no limit
    expect([1, 10].map(p => clampPrice(p, { ...none, priceFloor: 6, priceCap: 5 }))).toEqual([5, 5]); // a cap under the floor wins
  });

  it('weighs slots left over price, times the boost', () => {
    expect(chanceWeights([
      { qty: 6, price: 3, boost: 0 },
      { qty: 6, price: 6, boost: 0.5 },
      { qty: 4, price: 2, boost: -1 },   // never
      { qty: 4, price: 2, boost: -2 },   // never, not negative
      { qty: 0, price: 2, boost: 0 },    // none left
    ], none)).toEqual([2, 1.5, 0, 0, 0]);
  });

  it('caps the slots counted and the price, and lifts cheap packs to the floor', () => {
    const limits = { priceFloor: 4, priceCap: 10, quantityCap: 5 };
    expect(chanceWeights([
      { qty: 20, price: 40, boost: 0 }, // 5 / 10
      { qty: 2, price: 1, boost: 0 },   // 2 / 4
    ], limits)).toEqual([0.5, 0.5]);
  });

  it('counts an unpriced pack at the average clamped price, or $1 with none priced', () => {
    expect(chanceWeights([
      { qty: 6, price: 2, boost: 0 },
      { qty: 6, price: 4, boost: 0 },
      { qty: 6, price: null, boost: 0 }, // average 3
      { qty: 6, price: 0, boost: 0 },    // $0 is unknown too
    ], none)).toEqual([3, 1.5, 2, 2]);
    expect(chanceWeights([{ qty: 6, price: 30, boost: 0 }, { qty: 6, price: null, boost: 0 }], { ...none, priceCap: 10 }))
      .toEqual([0.6, 0.6]); // the average is of capped prices
    expect(chanceWeights([{ qty: 3, price: null, boost: 0 }], none)).toEqual([3]);
  });

  it('lands a random number on each pack in proportion to its weight', () => {
    const w = [1, 3, 0, 4];
    expect([0, 0.125, 0.126, 0.5, 0.501, 0.99].map(r => weightedIndex(w, r))).toEqual([0, 0, 1, 1, 3, 3]);
    // Float rounding can leave a sliver past the last weight: still the last pack.
    expect(weightedIndex([0.1, 0.2], 1)).toBe(1);
  });

  it('gives each pack its percent chance', () => {
    expect(oddsPct([1, 3, 0])).toEqual([25, 75, 0]);
    expect(oddsPct([0, 0])).toEqual([0, 0]);
  });
});

describe('draft settings saved in the browser', () => {
  it('takes a pod size from 2 to 16, else 4', () => {
    expect(['2', '16', '7', '1', '17', '3.5', 'x', '', null].map(parsePodSize)).toEqual([2, 16, 7, 4, 4, 4, 4, 4, 4]);
  });

  it('restores picks as no longer fetching a price, and nothing from junk', () => {
    expect(parseHistory<{ key: string }>(JSON.stringify([{ key: 'a', pricing: true }]))).toEqual([{ key: 'a', pricing: false }]);
    expect([null, '{nope', '{"a":1}'].map(r => parseHistory(r))).toEqual([[], [], []]);
  });

  it('settles saved choices, with defaults for anything missing or odd', () => {
    expect(statePrefs(null, 0)).toEqual({
      unchecked: new Set(), sortKey: 'name', sortDir: 'asc', recordDraft: true, hideDeselected: true, draftSaved: false,
    });
    for (const junk of ['{nope', '5', 'null', '"x"']) expect(statePrefs(junk, 3).sortKey).toBe('name');
    const saved = JSON.stringify({ unchecked: [1, '2'], sortKey: 'qty', sortDir: 'desc', recordDraft: false, hideDeselected: false, draftSaved: true });
    expect(statePrefs(saved, 3)).toEqual({
      unchecked: new Set(['1', '2']), sortKey: 'qty', sortDir: 'desc', recordDraft: false, hideDeselected: false, draftSaved: true,
    });
    expect(statePrefs(JSON.stringify({ sortKey: 'price' }), 0).sortKey).toBe('price');
    expect(statePrefs(JSON.stringify({ sortKey: 'bogus', sortDir: 'up', unchecked: 'x' }), 0))
      .toMatchObject({ sortKey: 'name', sortDir: 'asc', unchecked: new Set() });
    // "Saved" only counts while the picks are still there.
    expect(statePrefs(JSON.stringify({ draftSaved: true }), 0).draftSaved).toBe(false);
  });

  it('puts small packs in twos or threes per slot', () => {
    expect([3, 5, 6, 8, 9, 15].map(packsPerSlot)).toEqual([3, 3, 2, 2, 1, 1]);
  });
});

describe('typed limits', () => {
  it('takes positive numbers, anything else as no limit', () => {
    expect(['2.5', '0', '-3', 'x', '', '7'].map(positiveOrZero)).toEqual([2.5, 0, 0, 0, 0, 7]);
  });
});
