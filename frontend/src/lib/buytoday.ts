// "Buy today?": booster boxes in the months after release when boxes like them
// have cost least, bought under market. Tested on 79 boxes (docs/RTM.md,
// Findings): no price pattern beat simply buying at 3 months, so only the age
// and the store's price count here.

import { isDeal, type Ranked } from './bestdeals';

/** The cheap period, in days since release: 2 to 4 months. */
export const WINDOW_FROM = 60;
export const WINDOW_TO = 120;

const TCG = 'TCGplayer';
const DAY_MS = 86_400_000;

/** Whole days from a release date to another date (both YYYY-MM-DD). */
export const daysSince = (released: string, asOf: string) => Math.round((Date.parse(asOf) - Date.parse(released)) / DAY_MS);

/** The day a box released then enters its cheap period (YYYY-MM-DD). */
export const windowStart = (released: string) => new Date(Date.parse(released) + WINDOW_FROM * DAY_MS).toISOString().slice(0, 10);

/** A box in its cheap period that no store sells under market. */
export interface Target {
  /** The box, with its market price: the most to pay. */
  box: Ranked;
  /** The best store listing, if a store has it. */
  store?: Ranked;
  /** Its TCGplayer page ('' when unknown). */
  tcgUrl: string;
}

export interface BuyToday {
  /** In the period and under market, best first. */
  buy: Ranked[];
  /** In the period, but no store is under market. */
  targets: Target[];
  /** Released, not in the period yet: soonest first. */
  upcoming: Ranked[];
}

/** Sorts ranked listings (best first) into today's answer: one entry per box. */
export function buyToday(ranked: Ranked[], asOf: string): BuyToday {
  const seen = new Set<number>();
  const out: BuyToday = { buy: [], targets: [], upcoming: [] };
  for (const r of ranked) {
    if (!r.packsPerBox || seen.has(r.mtgstocksId)) continue;
    seen.add(r.mtgstocksId);
    const age = daysSince(r.releasedAt, asOf);
    if (age < WINDOW_FROM) out.upcoming.push(r);
    else if (age <= WINDOW_TO) {
      const listings = ranked.filter(x => x.mtgstocksId === r.mtgstocksId);
      if (isDeal(r)) out.buy.push(r);
      else out.targets.push({ box: r, store: listings.find(x => x.store !== TCG), tcgUrl: listings.find(x => x.store === TCG)?.url ?? '' });
    }
  }
  out.upcoming.sort((a, b) => a.releasedAt.localeCompare(b.releasedAt));
  return out;
}
