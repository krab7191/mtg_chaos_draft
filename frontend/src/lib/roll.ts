// The draft roller's odds: which pack each slot gets, weighted by how many
// are left and how cheap they are (cheaper and plentiful packs come up more).

/** The admin's price limits; 0 means no limit. */
export interface PriceLimits {
  priceFloor: number;
  priceCap: number;
  quantityCap: number;
}

/** A pack as the roller sees it. */
export interface RollPack {
  /** Slots it can still fill. */
  qty: number;
  /** Price per slot; null when unknown. */
  price: number | null;
  /** The admin's boost: +0.5 = 50% likelier, −1 = never. */
  boost: number;
}

/** A price held between the admin's floor and cap. */
export function clampPrice(price: number, limits: PriceLimits): number {
  let p = price;
  if (limits.priceFloor > 0 && p < limits.priceFloor) p = limits.priceFloor;
  if (limits.priceCap > 0 && p > limits.priceCap) p = limits.priceCap; // a cap under the floor wins
  return p;
}

/**
 * Each pack's weight: slots left (up to the quantity cap) over its clamped
 * price, times its boost. An unpriced pack counts at the average price of
 * the priced ones (or $1 when none is priced).
 */
export function chanceWeights(packs: RollPack[], limits: PriceLimits): number[] {
  const prices = packs.map(p => (p.price != null && p.price > 0 ? clampPrice(p.price, limits) : null));
  const known = prices.filter((p): p is number => p != null);
  const avg = known.length ? known.reduce((a, b) => a + b, 0) / known.length : 1;
  return packs.map((p, i) => {
    const qty = limits.quantityCap > 0 ? Math.min(p.qty, limits.quantityCap) : p.qty;
    return (qty / (prices[i] ?? avg)) * Math.max(0, 1 + p.boost);
  });
}

/** The index a random number in [0, 1) lands on, by weight. */
export function weightedIndex(weights: number[], rand: number): number {
  let r = rand * weights.reduce((a, b) => a + b, 0);
  for (let i = 0; i < weights.length; i++) {
    r -= weights[i];
    if (r <= 0) return i;
  }
  return weights.length - 1; // float rounding left a sliver past the end
}

/** Each weight as a percent of the total (all 0 when nothing can be drawn). */
export function oddsPct(weights: number[]): number[] {
  const total = weights.reduce((a, b) => a + b, 0);
  return weights.map(w => (total > 0 ? (w / total) * 100 : 0));
}

// ── Draft settings kept in the browser ─────────────────────────

export const PACKS_PER_PLAYER = 3;
export const MIN_POD_SIZE = 2;
export const MAX_POD_SIZE = 16;
export const DEFAULT_POD_SIZE = 4;

/** A saved pod size, or the default when missing or out of range. */
export function parsePodSize(raw: string | null): number {
  const n = Number(raw);
  return Number.isInteger(n) && n >= MIN_POD_SIZE && n <= MAX_POD_SIZE ? n : DEFAULT_POD_SIZE;
}

/** Saved draft picks; none when missing or unreadable. Restored picks can't still be fetching a price. */
export function parseHistory<T extends object>(raw: string | null): (T & { pricing: false })[] {
  try {
    // Stryker disable next-line StringLiteral: JSON.parse('') throws, also giving []
    const list: unknown = JSON.parse(raw ?? '[]');
    return Array.isArray(list) ? list.map(e => ({ ...e, pricing: false as const })) : [];
  } catch {
    return [];
  }
}

export interface Prefs {
  unchecked?: string[];
  sortKey?: string;
  sortDir?: string;
  hideDeselected?: boolean;
  recordDraft?: boolean;
  draftSaved?: boolean;
}

/** The pack selector's saved choices, settled: defaults for anything missing or odd. */
export function statePrefs(raw: string | null, historyLength: number) {
  let p: Prefs = {};
  try {
    // Stryker disable next-line StringLiteral: JSON.parse('') throws, also giving the defaults
    const parsed: unknown = JSON.parse(raw ?? '{}');
    if (parsed != null) p = parsed as Prefs; // a number or string has none of the fields: defaults
  } catch { /* unreadable: defaults */ }
  return {
    // Remember what was UNchecked, so packs added later start selected.
    unchecked: new Set(Array.isArray(p.unchecked) ? p.unchecked.map(String) : []),
    sortKey: (p.sortKey === 'price' || p.sortKey === 'qty' ? p.sortKey : 'name') as 'name' | 'qty' | 'price',
    sortDir: (p.sortDir === 'desc' ? 'desc' : 'asc') as 'asc' | 'desc',
    recordDraft: p.recordDraft !== false,
    hideDeselected: p.hideDeselected !== false,
    // A saved draft only counts while its picks are still shown.
    draftSaved: p.draftSaved === true && historyLength > 0,
  };
}

/** Packs that fill one draft slot: small packs go in twos or threes. */
export function packsPerSlot(cardsPerPack: number): number {
  if (cardsPerPack <= 5) return 3;
  if (cardsPerPack <= 8) return 2;
  return 1;
}

/** A typed limit: a positive number, else 0 (no limit). */
export function positiveOrZero(value: string): number {
  const n = parseFloat(value);
  return n > 0 ? n : 0; // NaN fails the test too
}
