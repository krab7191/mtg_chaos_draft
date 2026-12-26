// Best deals: store listings ranked by how far under TCGplayer's market price
// they are today, delivered (with shipping and, where confirmed, tax):
//
//   score = 1 − (price + shipping) ÷ market
//
// Only listings under market are deals; TCGplayer at its market price is the
// yardstick, never a pick. The expected 3-month change (from the API: the
// record of a proven signal, the lifecycle stage, or products that old) is
// context, and warns when the product usually falls below the price paid.

import { applyFilters, catalogAge, type OfferFilters, type StoreOffer, type StoreCosts } from './deals';
import { STAGE_LABEL, ageText, ageBandText, fewSalesText, type Signal, type RowLifecycle, type AgeBand } from './trends';

export interface Candidate {
  mtgstocksId: number;
  setName: string;
  productType: string;
  releasedAt: string;
  /** A booster box's verified pack count; absent for a pack. */
  packsPerBox?: number;
  store: string;
  url: string;
  title: string;
  language: string;
  price: number;
  /** With the store's confirmed shipping and tax, when known (else the page estimates shipping). */
  delivered?: number;
  market: number;
  /** Sellable cards inside the whole product (0 without pull-rate data): shown, not scored. */
  contents: number;
  signal: Signal | '';
  /** Expected price change over 3 months, and what it's based on. */
  expected: number;
  expectedFrom: 'signal' | 'stage' | 'age' | '';
  lifecycle?: RowLifecycle;
  /** The age record behind an 'age' expected change. */
  ageBand?: AgeBand;
  /** How far the market price is over its 6-month low. */
  aboveRecentLow?: number;
  /** Price changes over the last 90 days (few: few sales). */
  priceChanges?: number;
  evChange?: number;
  /** Packs of its set and pack type in the collection. */
  stock?: number;
}

export interface BestDealsResponse {
  candidates: Candidate[];
  /** Default shipping per order, by store. */
  shipping: Record<string, number>;
  /** Stores whose shipping and tax are confirmed: their candidates carry `delivered`. */
  confirmed?: Record<string, StoreCosts>;
  asOf: string;
  /** When each store's listings were last read. */
  readAt?: Record<string, string>;
}

/** Listings this old are left out (mirrors the API's maxOfferAge). */
const STALE_LISTINGS_MS = 48 * 3_600_000;

/** Which stores' listings are too old to show, in words; '' when none are. */
export function staleStoresText(readAt: Record<string, string> | undefined, now = new Date()): string {
  const old = Object.entries(readAt ?? {}).filter(([, at]) => now.getTime() - new Date(at).getTime() > STALE_LISTINGS_MS);
  return old.map(([store, at]) => `${store}'s prices were last read ${catalogAge(at, now)}`).join('; ');
}

export interface ShippingSettings {
  /** Cost per order, by store. */
  perOrder: Record<string, number>;
  /** Packs usually bought per order (shipping is shared across them; a box ships on its own). */
  packsPerOrder: number;
}

export interface Ranked extends Candidate {
  /** Confirmed delivered price, or the price plus its estimated shipping: a pack's share
   *  of an order, or a whole order for a box. */
  delivered: number;
  /** delivered is confirmed (shipping and tax from the store's checkout). */
  confirmed: boolean;
  /** The likely market price in 3 months. */
  later: number;
  /** How far under today's market price this is, delivered (negative: over). */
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
  const shipping = (c: Candidate) => (ship.perOrder[c.store] ?? UNKNOWN_SHIPPING) / (c.packsPerBox ? 1 : Math.max(1, ship.packsPerOrder));
  return candidates
    .filter((_, i) => keep.has(asOffers[i]))
    .map(c => {
      const confirmed = c.delivered != null;
      const delivered = c.delivered ?? c.price + shipping(c);
      const later = c.market * (1 + c.expected);
      return { ...c, delivered, confirmed, later, score: 1 - delivered / c.market };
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

const signed = (f: number) => `${f < 0 ? '−' : '+'}${pctText(f)}`;

/** A move to one decimal under 1% (+0.5%, not a rounded-up +1%); 0 is 0%. */
const smallMove = (f: number) => f === 0 ? '0%' : Math.abs(f) < 0.01 ? `${f < 0 ? '−' : '+'}${(Math.abs(f) * 100).toFixed(1)}%` : signed(f);

/** A box's delivered price per pack ("$3.53/pack · 30 packs"); '' for a pack. */
export function perPackText(r: Ranked): string {
  return r.packsPerBox ? `$${(r.delivered / r.packsPerBox).toFixed(2)}/pack · ${r.packsPerBox} packs` : '';
}

/** Under market: a deal (TCGplayer's own price is the yardstick, not a deal). */
export const isDeal = (r: Ranked) => r.score > 0 && r.store !== 'TCGplayer';

/** The headline: delivered price against today's market price. */
export function verdict(r: Ranked): string {
  const what = `TCGplayer's market price ($${r.market.toFixed(2)})${r.confirmed ? '' : ', with estimated shipping'}`;
  // Stryker disable next-line EqualityOperator: a score of exactly 0 reads the same either way
  return r.score >= 0 ? `${pctText(r.score)} under ${what}` : `${pctText(r.delivered / r.market - 1)} over ${what}`;
}

/** Why a pick is there, in plain words. */
export function reasons(r: Ranked): string[] {
  const out = [verdict(r)];
  if (fewSalesText(r.priceChanges)) out.push(fewSalesText(r.priceChanges));
  const move = r.expected;
  const l = r.lifecycle;
  if (r.expectedFrom === 'signal' && r.signal === 'climbing') out.push(`↗ Climbing: products like this were up ~${pctText(move)} 3 months later, so waiting rarely pays`);
  else if (r.expectedFrom === 'signal' && r.signal === 'rising') out.push(`↑ Rising: Collector products like this were up ~${pctText(move)} 3 months later`);
  else if (r.expectedFrom === 'signal' && r.signal === 'new') out.push(`New set: usually ~${pctText(move)} cheaper 3 months on`);
  else if (r.expectedFrom === 'age' && r.ageBand) {
    out.push(r.ageBand.climbing
      ? `↗ Climbing: climbing products ${ageBandText(r.ageBand)} were up ~${pctText(move)} 3 months later`
      : `Products ${ageBandText(r.ageBand)} moved ${smallMove(move)} over the next 3 months (up ${Math.round(r.ageBand.up * 100)}% of the time)`);
  } else if (r.expectedFrom === 'stage' && l?.ahead) {
    out.push(`${ageText(l.month)}, ${STAGE_LABEL[l.stage]}: products at this stage moved ${signed(l.ahead.change)} over the next 3 months ` +
      `(up ${Math.round(l.ahead.up * 100)}% of the time)`);
  } else out.push('No price outlook: not enough history for products like this');
  // The usual move would take the market under what this costs: say so.
  if (r.later < r.delivered && move < 0) out.push(`Usually about $${r.later.toFixed(2)} in 3 months, under this price: waiting may pay`);
  const above = r.aboveRecentLow;
  if (above != null) out.push(above < 0.01 ? 'At its lowest of the last 6 months' : `${pctText(above)} over its lowest of the last 6 months`);
  // Stryker disable next-line EqualityOperator: contents are never exactly 0 when set
  if (r.contents > 0) {
    const ev = r.evChange ?? 0;
    // Stryker disable next-line EqualityOperator: ev is never 0 here
    out.push(`Sellable cards inside: $${r.contents.toFixed(2)}${Math.abs(ev) >= 0.01 ? ` (${ev > 0 ? '↑' : '↓'}${pctText(ev)} over 2 weeks)` : ''}`);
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
