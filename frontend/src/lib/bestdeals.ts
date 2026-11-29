// Best deals: rank every buyable pack by what you get for your money, with
// shipping, and whether waiting would likely make it cheaper.
//
//   score = contents ÷ (price + shipping per pack) × timing
//
// timing (from the API) is 1 + the median 3-month price change for packs with
// the same signal on real histories.

import { applyFilters, type OfferFilters, type StoreOffer, type StoreCosts } from './deals';
import type { Signal } from './trends';

export interface Candidate {
  mtgstocksId: number;
  setName: string;
  productType: string;
  releasedAt: string;
  store: string;
  url: string;
  title: string;
  language: string;
  price: number;
  /** With the store's confirmed shipping and tax, when known (else the page estimates shipping). */
  delivered?: number;
  market: number;
  contents: number;
  signal: Signal | '';
  timing: number;
  evChange?: number;
}

export interface BestDealsResponse {
  candidates: Candidate[];
  /** Default shipping per order, by store. */
  shipping: Record<string, number>;
  /** Stores whose shipping and tax are confirmed: their candidates carry `delivered`. */
  confirmed?: Record<string, StoreCosts>;
  asOf: string;
}

export interface ShippingSettings {
  /** Cost per order, by store. */
  perOrder: Record<string, number>;
  /** Packs usually bought per order (shipping is shared across them). */
  packsPerOrder: number;
}

export interface Ranked extends Candidate {
  /** Confirmed delivered price, or the price plus this pack's estimated share of shipping. */
  delivered: number;
  /** delivered is confirmed (shipping and tax from the store's checkout). */
  confirmed: boolean;
  /** Dollars of cards per dollar delivered. */
  perDollar: number;
  score: number;
}

/** Shipping per order for a store without a setting: cautious, so an unknown
 *  store never wins on free shipping it doesn't have ($8+ is common for small shops). */
export const UNKNOWN_SHIPPING = 8;

/** Scores candidates that pass the filters, best first. */
export function rank(candidates: Candidate[], filters: OfferFilters, ship: ShippingSettings): Ranked[] {
  // Reuse the store-listing filters (language, max price); "above market" is
  // about listings, not picks: a discount of 1 always passes it.
  const asOffers = candidates.map(c => ({ ...c, delivered: c.delivered ?? c.price, discount: 1, available: true }) as unknown as StoreOffer);
  const keep = new Set(applyFilters(asOffers, filters));
  const perPack = (store: string) => (ship.perOrder[store] ?? UNKNOWN_SHIPPING) / Math.max(1, ship.packsPerOrder);
  return candidates
    .filter((_, i) => keep.has(asOffers[i]))
    .map(c => {
      const confirmed = c.delivered != null;
      const delivered = c.delivered ?? c.price + perPack(c.store);
      const perDollar = c.contents / delivered;
      return { ...c, delivered, confirmed, perDollar, score: perDollar * c.timing };
    })
    .sort((a, b) => b.score - a.score);
}

/** A live CardTrader listing (from /api/best-deals/live). */
export interface LiveOffer {
  mtgstocksId: number; store: string; url: string; title: string; language: string; price: number;
  delivered?: number; costsIncluded?: boolean;
}

/** Stores whose listings are checked live (the rest are links or market prices). */
export const LIVE_STORES = ['CardTrader', 'Card Kingdom'];

/** Swaps the live stores' candidates of the checked packs for their live listings. */
export function withLive(candidates: Candidate[], checked: number[], live: LiveOffer[]): Candidate[] {
  const done = new Set(checked);
  // Any candidate of a pack will do: the fields that differ are replaced below.
  const base = new Map(candidates.map(c => [c.mtgstocksId, c]));
  const kept = candidates.filter(c => !(LIVE_STORES.includes(c.store) && done.has(c.mtgstocksId)));
  const fresh = live.flatMap(o => {
    const b = base.get(o.mtgstocksId);
    return b ? [{
      ...b, store: o.store, url: o.url, title: o.title, language: o.language || 'en', price: o.price,
      delivered: o.costsIncluded ? o.delivered : undefined,
    }] : [];
  });
  return [...kept, ...fresh];
}

/** Packs among the best `n`, with a live store's listing, not checked live
 *  recently (fresh says whether a pack's last check still counts). */
export function toCheck(ranked: Ranked[], fresh: (id: number) => boolean, n = 10): number[] {
  const ids: number[] = [];
  for (const r of topPicks(ranked, n)) {
    const live = ranked.some(x => x.mtgstocksId === r.mtgstocksId && LIVE_STORES.includes(x.store));
    if (live && !fresh(r.mtgstocksId)) ids.push(r.mtgstocksId);
  }
  return ids;
}

/** The best `n` from different sets. */
export function topPicks(ranked: Ranked[], n = 3): Ranked[] {
  const sets = new Set<string>();
  const out: Ranked[] = [];
  for (const r of ranked) {
    if (sets.has(r.setName)) continue;
    sets.add(r.setName);
    out.push(r);
    if (out.length === n) break;
  }
  return out;
}

// The epsilon keeps float noise (1.045 − 1 = 0.04499…) from rounding down.
const pctText = (f: number) => `${Math.round(Math.abs(f) * 100 + 1e-9)}%`;

/** Why a pick is there, in plain words. */
export function reasons(r: Ranked): string[] {
  const out = [`$${r.perDollar.toFixed(2)} of cards per $1: contents $${r.contents.toFixed(2)} for $${r.delivered.toFixed(2)} delivered`];
  // Against the market price: the confirmed delivered price where known.
  const under = 1 - (r.confirmed ? r.delivered : r.price) / r.market;
  // (TCGplayer's own candidate is at market: 0% under.)
  // Stryker disable next-line EqualityOperator: no float price lands exactly 1% under
  if (under >= 0.01) out.push(`${pctText(under)} under TCGplayer's market price ($${r.market.toFixed(2)})`);
  const move = r.timing - 1;
  if (r.signal === 'climbing') out.push(`↗ Climbing: packs like this were up ~${pctText(move)} 3 months later, so waiting rarely pays`);
  else if (r.signal === 'new') out.push(`New set: usually ~${pctText(move)} cheaper 3 months on, so it gets marked down a little`);
  else if (r.signal === 'floor') out.push('◆ Possible floor: near its low');
  else if (r.signal) out.push(`Price ${r.signal}: typical 3-month change for that is ${move >= 0 ? '+' : '−'}${pctText(move)}`);
  const ev = r.evChange ?? 0;
  if (Math.abs(ev) >= 0.01) {
    // Stryker disable next-line EqualityOperator: ev is never 0 here
    out.push(`Contents ${ev > 0 ? '↑' : '↓'}${pctText(ev)} over 2 weeks`);
  }
  return out;
}

/** Shipping settings: the server's defaults per store, with what this browser
 *  saved on top (unreadable or missing: defaults, 3 packs an order). */
// Stryker disable next-line ArrayDeclaration: only a store named "Stryker was here" would notice
export function shippingSettings(defaults: Record<string, number>, savedRaw: string | null, confirmed: string[] = []): ShippingSettings {
  let saved: Partial<ShippingSettings> = {};
  // Stryker disable next-line StringLiteral: JSON.parse('') throws, also giving the defaults
  try { saved = JSON.parse(savedRaw ?? '{}') ?? {}; } catch { /* unreadable: defaults */ }
  const perOrder = { ...defaults, ...(saved.perOrder ?? {}) };
  for (const store of confirmed) delete perOrder[store]; // confirmed costs aren't estimates to edit
  return { perOrder, packsPerOrder: saved.packsPerOrder ?? 3 };
}

/** A typed shipping cost: $0 or more, else $0. */
export function shippingCost(value: string): number {
  const v = parseFloat(value);
  // Stryker disable next-line EqualityOperator: 0 gives 0 either way
  return Number.isFinite(v) && v >= 0 ? v : 0;
}

/** A typed packs-per-order: a whole number of 1 or more, else 1. */
export function packsPerOrder(value: string): number {
  const v = parseInt(value, 10);
  // Stryker disable next-line EqualityOperator: 1 gives 1 either way
  return Number.isFinite(v) && v >= 1 ? v : 1;
}
