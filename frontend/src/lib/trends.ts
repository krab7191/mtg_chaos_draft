// Types and helpers for the price trends page.
import { languageLabel } from './deals';

export type Signal = 'preorder' | 'new' | 'floor' | 'climbing' | 'falling' | 'rising' | 'stable';

export interface Trend {
  current: number;
  low: number;
  lowDay: string;
  aboveLow: number;
  /** Lowest 7-day median of about the last 6 months, and how far the price is above it. */
  recentLow?: number;
  aboveRecentLow?: number;
  change30: number | null;
  /** Change over the past year (absent without a year of history). */
  change365?: number;
  releasePrice: number;
  /** First price day the release price comes from (later than release when our history starts late). */
  releasePriceDay?: string;
  dropFromRelease: number;
  band: number | null;
  /** The 7-day median price broke below its previous low (prevLow). */
  newLow?: boolean;
  prevLow?: number;
  signal: Signal;
  spark: number[];
  sparkStart: string;
  historyDays: number;
  /** Day-to-day price changes over the last 90 days: TCGplayer's market price moves with sales. */
  priceChanges?: number;
  /** Day of the latest price (ISO). */
  lastDay?: string;
  released: string | null;
  /** Older packs: the usual price (6-month median), how far the last week is
   *  from it, and whether that's a dip (well under usual). */
  usual?: number;
  vsUsual?: number;
  dip?: boolean;
}

/** priceAlert: alert when the product costs this or less, in dollars. */
export interface Watch { mtgstocksId: number; priceAlert: number | null }

export type AlertReason = 'floor' | 'climbing' | 'rising' | 'drop' | 'new_low' | 'deal' | 'dip';

/** The best store listing well under market (see lib/deals). */
export interface RowDeal {
  store: string; url: string; price: number; marketPrice: number; discount: number; language?: string;
  /** With confirmed shipping and tax (costsIncluded), else the listed price. */
  delivered: number; costsIncluded?: boolean;
}

export interface TrendRow {
  mtgstocksId: number;
  name: string;
  setName: string;
  setCode: string;
  releasedAt: string;
  productType: string;
  marketPrice: number | null;
  /** Why the price looks wrong (box and pack prices disagree); no alerts or colours then. */
  priceDoubt?: string;
  /** A booster box; packsPerBox is its verified pack count, absent until verified. */
  box?: boolean;
  packsPerBox?: number;
  trend: Trend | null;
  watch: Watch | null;
  alerts: AlertReason[];
  deal?: RowDeal;
  /** Value of a pack's contents (pull rates x card prices) and its 2-week change. */
  ev?: { value: number; change?: number; day: string };
  /** Packs of this set and kind in the collection (loose packs for a box row). */
  stock?: number;
  /** Where it is in the usual life of a set's price (see api lifecycle.go). */
  lifecycle?: RowLifecycle;
}

export interface FloorRule {
  minAge: number; drop: number; window: number; band: number; near: number;
  /** If > 0, the low must have happened within this many days. */
  recent?: number;
}

export interface Thresholds {
  newSetDays: number;
  trendWindow: number;
  trendMove: number;
  /** "regular" and "collector" floor rules. */
  floorRules: Record<string, FloorRule>;
}

/** One floor rule in words. */
export function describeRule(r: FloorRule): string {
  const pctOf = (f: number) => `${Math.round(f * 100)}%`;
  return [
    `released at least ${r.minAge} days ago`,
    ...(r.drop > 0 ? [`at least ${pctOf(r.drop)} below its release price`] : []),
    `moving within a ${pctOf(r.band)} range for the last ${r.window} days`,
    `within ${pctOf(r.near)} of its lowest price since release`,
    ...(r.recent ? [`with that low reached in the last ${r.recent} days`] : []),
  ].join(', ');
}

export interface BTMetrics {
  products: number; coverage: number; median: number; mean: number; falseRate: number;
  /** Shares of alerts within 5% / 10% of the eventual low. */
  hit5?: number; hit10?: number;
}

export interface RuleProposal {
  id: number;
  kind: 'regular' | 'collector' | string;
  rule: FloorRule;
  current: FloorRule;
  metrics: { current: BTMetrics; proposed: BTMetrics; products: number } | null;
  createdAt: string;
}

/** One product kind's backtest result (see api backtest.go). */
export interface BacktestKind {
  products: number;
  current: FloorRule;
  /** The current rule over every release year: optimistic, it was picked on much of this history. */
  currentMetrics: BTMetrics;
  /** Re-tuning scored on release years it didn't see: the honest estimate. */
  tunedMetrics: BTMetrics;
  /** Buying baselineDay days after release (absent from older runs). */
  baselineMetrics?: BTMetrics;
  baselineDay?: number;
  proposed: boolean;
  /** Why it wasn't tested (too few products). */
  note?: string;
}

export interface BacktestSummary {
  ranAt: string; kinds: Record<string, BacktestKind>;
  /** By kind: every signal's track record. */
  signals?: Record<string, Record<string, SignalRecord>>;
}

/** A backtest's findings in words, regular first: what floor alerts did on
 *  sets they weren't tuned on, against simply waiting. */
export function backtestFindings(s: BacktestSummary): string[] {
  return Object.entries(s.kinds)
    .sort(([a], [b]) => a.localeCompare(b)).reverse() // regular, then collector
    .map(([kind, k]) => {
      const name = ruleKindName(kind);
      if (k.note) return `${name}: not tested (${k.note}).`;
      const t = k.tunedMetrics, b = k.baselineMetrics;
      const parts = [
        `${name} (${k.products} products): on release years it wasn't tuned on, ${pct0(t.hit5 ?? 0)} of floor alerts ` +
          `landed within 5% of the eventual low (median ${pct0(t.median)} above it)`,
      ];
      if (b && k.baselineDay) {
        parts[0] += `; buying ${k.baselineDay} days after release: ${pct0(b.hit5 ?? 0)} (median ${pct0(b.median)} above)`;
        if ((t.hit5 ?? 0) <= (b.hit5 ?? 0)) parts.push('Floor alerts did no better than waiting.');
      }
      parts[0] += '.';
      parts.push(`The current rule scores ${pct0(k.currentMetrics.hit5 ?? 0)}, but it was picked on much of this same history, so that's optimistic.`);
      parts.push(k.proposed ? 'A new rule was proposed.' : 'Kept the current rule.');
      return parts.join(' ');
    });
}

/** How buying when a signal appeared went, against a typical day for products that age (see api signals.go). */
export interface SignalRecord {
  onsets: number; products: number;
  /** Share of appearances within 5% of the next 6 months' lowest price, and the same on a typical day. */
  hit5: number; typicalHit5: number;
  /** How much cheaper it got within 6 months on average, and the same on a typical day. */
  saved: number; typicalSaved: number;
  buy: boolean; proven: boolean;
}

/** Signal names for people, in table order. */
export const SIGNAL_RECORD_NAMES: [string, string][] = [
  ['climbing', '↗ Climbing'], ['rising', '↑ Rising'], ['floor', '◆ Possible floor'], ['dip', '▽ Below usual'],
  ['new_low', '▼ New low'], ['stable', '– Stable'], ['falling', '↓ Falling'], ['new', '★ New'],
];

/** A kind's signal records as table rows: name, record, verdict. */
export function signalTable(records: Record<string, SignalRecord> | undefined): { name: string; r: SignalRecord; verdict: string }[] {
  if (!records) return [];
  return SIGNAL_RECORD_NAMES.filter(([k]) => records[k]).map(([k, name]) => {
    const r = records[k];
    const verdict = r.buy
      ? (r.proven ? 'Proven: alerts' : 'No proven edge: no alerts')
      : (r.hit5 < r.typicalHit5 ? 'Buying then was worse than usual' : 'Describes the price, not a buy signal');
    return { name, r, verdict };
  });
}

export interface TrendsResponse {
  products: TrendRow[];
  /** By kind (regular, collector): the buy signals that proved themselves and may alert. */
  proven?: Record<string, string[]>;
  /** Floor rules the quarterly backtest suggests, awaiting a decision. */
  proposals?: RuleProposal[];
  lastBacktest?: string | null;
  lastBacktestSummary?: BacktestSummary | null;
  /** Phone alerts (ntfy) are set up on the server. */
  notifications: boolean;
  backfilled: number;
  tracked: number;
  thresholds: Thresholds;
}

export interface PricePoint { day: string; price: number }

/** Signal labels and icons: a signal is never shown by color alone. */
export const SIGNALS: Record<Signal, { label: string; icon: string; hint: string }> = {
  floor:    { label: 'Possible floor', icon: '◆', hint: 'Fell a lot since release, then held steady near its low' },
  climbing: { label: 'Climbing',       icon: '↗', hint: "Up 25%+ over the past year and not falling: waiting has rarely paid off" },
  falling:  { label: 'Falling',        icon: '↓', hint: 'Down 5%+ over the last 30 days' },
  rising:   { label: 'Rising',         icon: '↑', hint: 'Up 5%+ over the last 30 days' },
  stable:   { label: 'Stable',         icon: '–', hint: 'Not moving much' },
  new:      { label: 'New',            icon: '★', hint: 'Just released: hype prices' },
  preorder: { label: 'Preorder',       icon: '…', hint: 'Not released yet' },
};

export const isBox = (r: TrendRow) => r.box === true || (r.packsPerBox ?? 0) > 0;

/** Price per pack: a box's price split over its verified pack count, or the
 *  pack's price; null for a box whose count isn't verified (never guessed). */
export function perPack(r: TrendRow): number | null {
  const price = r.trend?.current ?? r.marketPrice;
  if (price == null) return null;
  if (!isBox(r)) return price;
  return r.packsPerBox ? price / r.packsPerBox : null;
}

export const money = (n: number | null | undefined) => (n == null ? '—' : `$${n.toFixed(2)}`);

/** Signed percent, e.g. +12% or −8%; '—' when unknown. */
export function pct(f: number | null | undefined, digits = 0): string {
  // Stryker disable next-line ConditionalExpression,LogicalOperator: Number.isFinite(null) is false too
  if (f == null || !Number.isFinite(f)) return '—';
  const v = (f * 100).toFixed(digits);
  if (Number(v) === 0) return '0%';
  // Stryker disable next-line EqualityOperator: f is never 0 here (returned '0%' above)
  return `${f > 0 ? '+' : '−'}${v.replace('-', '')}%`;
}

/** The newest price day among rows (YYYY-MM-DD), or null. */
export function pricesAsOf(rows: TrendRow[]): string | null {
  let newest: string | null = null;
  for (const r of rows) {
    const d = r.trend?.lastDay?.slice(0, 10);
    if (d && (newest == null || d > newest)) newest = d;
  }
  return newest;
}

/** A row's price is this many days behind the newest before it's flagged. */
export const STALE_DAYS = 3;

/** "price from 2026-11-02" when a row's latest price lags the newest by
 *  STALE_DAYS or more (its price stopped updating); null otherwise. */
export function staleNote(r: TrendRow, newest: string | null): string | null {
  const d = r.trend?.lastDay?.slice(0, 10);
  if (!d || !newest) return null;
  const behind = (Date.parse(newest) - Date.parse(d)) / 86_400_000;
  return behind >= STALE_DAYS ? `price from ${d}` : null;
}

/** "3 mo", "1.5 yr" — how long ago a date was. */
export function age(iso: string, today = new Date()): string {
  const days = Math.round((today.getTime() - new Date(iso).getTime()) / 86_400_000);
  if (days < 0) return `in ${Math.ceil(-days / 7)} wk`;
  if (days < 60) return `${days} d`;
  if (days < 730) return `${Math.round(days / 30.4)} mo`;
  return `${(days / 365.25).toFixed(1)} yr`;
}

/** "Released in the last …" choices; 30 means every set. */
export const YEAR_OPTIONS = [1, 2, 5, 10, 30];
export const yearsLabel = (y: number) => (y === 1 ? 'year' : y >= 30 ? 'all years' : `${y} years`);

/** The smallest window that covers every watched product in rows. */
export function windowFor(rows: TrendRow[], today = new Date()): number {
  let oldest = Infinity;
  for (const r of rows) {
    if (r.watch && r.releasedAt) oldest = Math.min(oldest, new Date(r.releasedAt).getTime());
  }
  if (!Number.isFinite(oldest)) return 0;
  const ageYears = (today.getTime() - oldest) / (365.25 * 86_400_000);
  return YEAR_OPTIONS.find(y => y >= ageYears) ?? YEAR_OPTIONS[YEAR_OPTIONS.length - 1];
}

export type KindFilter = 'pack' | 'box';
export type ShowFilter = 'all' | 'alerting' | 'floor' | 'watched';

/** Rows to show. "Needs a look" (alerting) lists every alerting product,
 *  boxes and packs alike, like the alert box; the others keep to one kind. */
export function filterRows(rows: TrendRow[], kind: KindFilter, show: ShowFilter): TrendRow[] {
  if (show === 'alerting') return rows.filter(r => r.alerts.length > 0);
  return rows.filter(r =>
    (kind === 'box') === isBox(r) &&
    (show === 'all' || (show === 'watched' ? r.watch != null : r.trend?.signal === 'floor')),
  );
}

/** Explains an alert in plain words. */
export function alertText(r: TrendRow, reason: AlertReason): string {
  if (reason === 'deal' && r.deal) {
    const lang = languageLabel(r.deal.language);
    const d = r.deal;
    const price = d.costsIncluded
      ? `${money(d.delivered)} delivered at ${d.store}${lang ? ` (${lang})` : ''} (${money(d.price)} + shipping & tax)`
      : `${money(d.price)} + shipping & tax at ${d.store}${lang ? ` (${lang})` : ''}`;
    return `${price}, ${Math.round(d.discount * 100)}% under market`;
  }
  const t = r.trend!;
  if (reason === 'floor') return `possible floor at ${money(t.current)}, ${pct(-t.dropFromRelease)} since release`;
  if (reason === 'climbing') return `${money(t.current)}, ${t.change365 != null ? `${pct(t.change365)} in a year and ` : ''}not falling: waiting rarely pays`;
  if (reason === 'rising') return `${money(t.current)}, ${t.change30 != null ? `${pct(t.change30)} over 30 days: ` : 'rising: '}waiting rarely pays`;
  if (reason === 'dip') return `${money(t.current)}, ${Math.round(-(t.vsUsual ?? 0) * 100)}% under its usual ${money(t.usual)}`;
  if (reason === 'new_low') return `new low at ${money(t.current)}, below its previous low of ${money(t.prevLow)}`;
  if (reason === 'drop' && r.watch?.priceAlert != null) return `${money(t.current)}, at or under your ${money(r.watch.priceAlert)} alert`;
  return `${money(t.current)}, ${pct(-t.dropFromRelease)} since release`;
}

/** With this many packs in the collection, alerts are muted (mirrors the API). */
export const MUTE_AT_STOCK = 20;

/** Buy signals and alerts, each raising an alert only once the backtest
 *  proved it (buying when it appeared beat a typical day for products that age). */
export const BUY_SIGNALS = ['floor', 'climbing', 'rising', 'dip', 'new_low'];

/** The proven buy signals for a row's kind (regular or Collector). */
export function provenFor(r: Pick<TrendRow, 'productType'>, proven: Record<string, string[]> | undefined): string[] {
  return proven?.[r.productType.toLowerCase().includes('collector') ? 'collector' : 'regular'] ?? [];
}

/** Why a watched product needs attention right now (mirrors the API's rule). */
export function alertsFor(t: Trend | null, w: Watch | null, stock = 0, deal: RowDeal | null = null, proven: string[] = []): AlertReason[] {
  if (!w || stock >= MUTE_AT_STOCK) return [];
  const signal = t && (t.signal === 'floor' || t.signal === 'climbing' || t.signal === 'rising') && proven.includes(t.signal) ? t.signal : null;
  return [
    ...(signal ? [signal] : []),
    ...(t && w.priceAlert != null && t.current <= w.priceAlert ? ['drop' as const] : []),
    ...(t?.newLow && proven.includes('new_low') ? ['new_low' as const] : []),
    ...(t?.dip && proven.includes('dip') ? ['dip' as const] : []),
    ...(deal ? ['deal' as const] : []),
  ];
}

/** Packs in stock when that is what silences a watched product's alerts; null otherwise. */
export function mutedStock(r: TrendRow, proven: string[] = []): number | null {
  const n = r.stock ?? 0;
  return n >= MUTE_AT_STOCK && alertsFor(r.trend, r.watch, 0, r.deal ?? null, proven).length > 0 ? n : null;
}

/** Whether a row's signal is a buy signal without a proven edge. */
export function unprovenSignal(r: TrendRow, proven: string[]): boolean {
  const s = r.trend?.signal;
  return s != null && BUY_SIGNALS.includes(s) && !proven.includes(s);
}

/** Feedback right after starting to watch: would it alert now, and why? */
export function watchFeedback(r: TrendRow): { msg: string; alerting: boolean } {
  const name = `${r.setName} ${r.productType}`;
  if (r.alerts.length > 0) {
    return { msg: `Watching ${name}: alert now, ${r.alerts.map(a => alertText(r, a)).join('; ')}`, alerting: true };
  }
  if ((r.stock ?? 0) >= MUTE_AT_STOCK) {
    return { msg: `Watching ${name}. Alerts are muted: you have ${r.stock} packs.`, alerting: false };
  }
  const now = r.trend ? SIGNALS[r.trend.signal].label.toLowerCase() : 'no price history yet';
  return { msg: `Watching ${name}. No alert right now (${now}).`, alerting: false };
}

/** "$43" and "↑6%" (2-week change, when known) for a pack's contents value. */
export function evText(r: TrendRow): { value: string; change: string | null } | null {
  if (!r.ev) return null;
  const c = r.ev.change;
  // Stryker disable next-line EqualityOperator: c is never 0 past '→ flat'
  const change = c == null ? null : Math.round(c * 100) === 0 ? '→ flat' : `${c > 0 ? '↑' : '↓'}${Math.abs(Math.round(c * 100))}%`;
  return { value: money(r.ev.value), change };
}

/** Whether a price is under what the cards inside that sell as singles are
 *  worth: great (20%+ under) · good (1–20% under) · even (anything else).
 *  Sealed packs usually cost more than their sellable cards, so being over
 *  isn't a warning, just the usual: only under is called out. */
const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];

/** When our price history starts more than 2 weeks after release, the
 *  "since release" change is only since then: say from when, and why. */
export function lateStart(t: Trend, releasedAt: string | undefined): { since: string; title: string } | null {
  if (!t.releasePriceDay || !releasedAt) return null;
  const days = (Date.parse(t.releasePriceDay.slice(0, 10)) - Date.parse(releasedAt)) / 86_400_000;
  if (!(days > 14)) return null;
  const [y, m] = t.releasePriceDay.slice(0, 7).split('-');
  const since = `since ${MONTHS[Number(m) - 1]} ${y}`;
  const gap = days < 61 ? `${Math.round(days / 7)} weeks` : `${Math.round(days / 30.44)} months`;
  return {
    since,
    title: `Our price history starts ${t.releasePriceDay.slice(0, 10)}, ${gap} after release: this is the change since then, not since release.`,
  };
}

export type ValueTone = 'great' | 'good' | 'even';

/** The usual price at one age, as a multiple of the release price: median and middle half. */
export interface LifecyclePoint { median: number; lo: number; hi: number; n: number }

export interface RowLifecycle {
  month: number;
  /** Before the months products usually bottom out, in them, or after. */
  stage: 'falling' | 'bottom' | 'past';
  typical?: LifecyclePoint;
  /** This product's price over its release price; absent when its history doesn't start at release. */
  ratio?: number;
  bottomFrom: number; bottomTo: number;
  fromYear: number; toYear: number;
  /** How products at this stage moved over the next 3 months: median change and share that rose.
   *  From 5 years old: how products that old moved (ageBand set). */
  ahead?: { change: number; up: number; n: number };
  ageBand?: AgeBand;
}

/** An age record: products from `fromMonths` to `toMonths` (absent: and older) months since release. */
export interface AgeBand { fromMonths: number; toMonths?: number; up: number; products: number; climbing?: boolean }

/** A product's age: months for the first two years, then whole years. */
export function ageText(month: number): string {
  return month < 24 ? `Month ${month}` : `${Math.floor(month / 12)} years`;
}

/** An age band in years: "5–10 years old", "20+ years old". */
export function ageBandText(b: AgeBand): string {
  return b.toMonths ? `${b.fromMonths / 12}–${b.toMonths / 12} years old` : `${b.fromMonths / 12}+ years old`;
}

export const STAGE_LABEL: Record<RowLifecycle['stage'], string> = {
  falling: 'before the usual bottom', bottom: 'usual bottom months', past: 'past the usual bottom',
};

const times = (n: number) => `${n.toFixed(2)}×`;

const STAGE_WHERE: Record<RowLifecycle['stage'], string> = {
  falling: "this one hasn't reached that window yet", bottom: 'this one is in that window', past: 'this one is past that window',
};

/** The Lifecycle cell: months since release and how products at that stage usually moved over the
 *  next 3 months (the stage's tested record; the low-price window is in the hover), how this price
 *  compares with the usual one at its age, and why.
 *  Not coloured: being cheaper than most at its age hasn't meant a bargain (those rose less after). */
export function lifecycleText(l: RowLifecycle, released: string | undefined): {
  label: string; sub: string | null; title: string;
} {
  const move = l.ahead ? Math.round(l.ahead.change * 100) : null;
  // Under 1% in 3 months is flat: rounding +0.5% up to "+1%" would overstate it.
  const flat = l.ahead != null && Math.abs(l.ahead.change) < 0.01;
  const label = ageText(l.month) + (move == null ? '' : flat ? ' · usually flat next 3 mo' : ` · usually ${move < 0 ? '−' : '+'}${Math.abs(move)}% next 3 mo`);
  if (l.ageBand && l.ahead) {
    const c = l.ahead.change;
    return { label, sub: null, title: `${ageText(l.month)} since release. Products ${ageBandText(l.ageBand)} moved ` +
      `${c < 0 ? '−' : '+'}${Math.abs(c * 100).toFixed(1)}% over the next 3 months (median of ${l.ageBand.products} products, ` +
      `prices 2021–2026), rising ${Math.round(l.ahead.up * 100)}% of the time. Old sets move slowly: the release-curve records ` +
      'of newer sets don\'t apply. Typical moves, not a forecast.' };
  }
  const year = released ? Number(released.slice(0, 4)) : null;
  const span = `${l.fromYear}–${l.toYear} releases${year != null && year >= l.fromYear && year <= l.toYear ? ` other than ${year}` : ''}`;
  let title = `${ageText(l.month)} since release. Products like this have usually hit their lowest price between months ` +
    `${l.bottomFrom} and ${l.bottomTo} after release (the middle half of them): ${STAGE_WHERE[l.stage]}.`;
  if (l.ahead) {
    const c = l.ahead.change;
    title += ` Over the next 3 months, products at this stage moved ${c < 0 ? '−' : '+'}${Math.abs(c * 100).toFixed(1)}% ` +
      `(median), rising ${Math.round(l.ahead.up * 100)}% of the time.`;
  }
  let sub: string | null = null;
  if (l.typical) {
    const t = l.typical;
    title += ` At this age they usually sell at ${times(t.lo)}–${times(t.hi)} their release price (median ${times(t.median)}).`;
    if (l.ratio != null) {
      title += ` This one is at ${times(l.ratio)}.`;
      sub = `${times(l.ratio)} release · usual ${times(t.median)}`;
      if (l.ratio < t.lo) title += ' Cheaper than most at this age; in the past such products went on to rise less, not more.';
      if (l.ratio > t.hi) title += ' Pricier than most at this age; in the past such products kept rising more.';
    } else {
      sub = `usual ${times(t.median)} release`;
      title += " This one's price history doesn't start at release, so it can't be compared.";
    }
  }
  title += ` From ${span}. Typical moves, not a forecast: sets vary a lot.`;
  return { label, sub, title };
}

/** How a price compares with the lowest it's been in about 6 months: from
 *  green (at it) to red (60%+ over it). What it could have been had for
 *  lately, not a forecast. */
export type PriceTone = ValueTone | 'high' | 'higher' | 'highest';
export const PRICE_TONES: [number, PriceTone][] = [[0.03, 'great'], [0.1, 'good'], [0.2, 'even'], [0.35, 'high'], [0.6, 'higher']];

/** A row's price colour, or null before release, while new, or without the measure. */
export function priceTone(t: Trend | null): PriceTone | null {
  if (!t || t.aboveRecentLow == null || t.signal === 'preorder' || t.signal === 'new') return null;
  return PRICE_TONES.find(([max]) => t.aboveRecentLow! <= max)?.[1] ?? 'highest';
}

/** The price colour's reason, for its tooltip. */
export function priceToneText(t: Trend): string {
  const over = t.aboveRecentLow ?? 0;
  return over < 0.005
    ? 'At its lowest of the last 6 months (7-day median)'
    : `${Math.round(over * 100)}% above its lowest of the last 6 months (${money(t.recentLow)}, 7-day median)`;
}

export function valueTone(price: number | null | undefined, contents: number | null | undefined): ValueTone | null {
  if (price == null || contents == null || contents <= 0) return null;
  const r = price / contents;
  if (r < 0.8) return 'great';
  if (r < 0.99) return 'good';
  return 'even';
}

/** A trends row's price against its contents value; null if unknown. */
export function contentsTone(r: TrendRow): ValueTone | null {
  if (r.priceDoubt) return null; // a price that looks wrong isn't compared
  return valueTone(r.trend?.current ?? r.marketPrice, r.ev?.value);
}

/** Below this many packs, an alert notes how many you have. */
export const LOW_STOCK = 10;

/** "you own none" / "you own 6" when you have few packs of it; null otherwise. */
export function stockNote(r: TrendRow): string | null {
  const n = r.stock ?? 0;
  if (n >= LOW_STOCK) return null;
  return n === 0 ? 'you own none' : `you own ${n}`;
}

/** Alerting rows grouped by set (sets in first-seen order); within a set,
 *  boxes before packs and regular before Collector. */
export function groupBySet(rows: TrendRow[]): { setName: string; rows: TrendRow[] }[] {
  const groups = new Map<string, TrendRow[]>();
  for (const r of rows) {
    if (!groups.has(r.setName)) groups.set(r.setName, []);
    groups.get(r.setName)!.push(r);
  }
  const rank = (r: TrendRow) => (isBox(r) ? 0 : 2) + (r.productType.includes('Collector') ? 1 : 0);
  return [...groups].map(([setName, list]) => ({
    setName,
    rows: [...list].sort((a, b) => rank(a) - rank(b) || a.productType.localeCompare(b.productType)),
  }));
}

/** A price alert typed in dollars: blank clears it (null), $0.01 to $1,000,000
 *  sets it (to the cent), anything else is ignored (undefined). */
export function priceAlertFrom(value: string): number | null | undefined {
  if (value.trim() === '') return null;
  const n = Math.round(Number(value) * 100) / 100;
  return n >= 0.01 && n <= 1_000_000 ? n : undefined;
}

/** A floor rule's product kind, for people. */
export const ruleKindName = (k: string) => (k === 'collector' ? 'Collector packs & boxes' : 'Regular packs & boxes');

const pct0 = (f: number) => `${Math.round(f * 100)}%`;

/** A backtest's results as table rows (label, value). */
export function backtestRows(m: BTMetrics): [string, string][] {
  return [
    ['Alerts within 5% of the eventual low', pct0(m.hit5 ?? 0)],
    ['Alerts within 10% of the eventual low', pct0(m.hit10 ?? 0)],
    ['Bought above the eventual low (median)', pct0(m.median)],
    ['Bought above the eventual low (average)', pct0(m.mean)],
    ['Fired on', `${pct0(m.coverage)} of products`],
    ['Price fell another 10%+ afterwards', pct0(m.falseRate)],
  ];
}

/** The toast after watching or unwatching every row shown. */
export function watchAllMessage(watch: boolean, count: number, alerting: number): { msg: string; type: 'success' | 'info' } {
  if (!watch) return { msg: `Stopped watching ${count}`, type: 'info' };
  return alerting
    ? { msg: `Watching ${count} · ${alerting} already alerting (see the top of the page)`, type: 'success' }
    : { msg: `Watching ${count} · none alerting right now`, type: 'info' };
}

/** "18% under usual", "5% over usual", "at usual", or null without a usual price. */
export function vsUsualText(v: number | null | undefined): string | null {
  if (v == null) return null;
  const n = Math.round(Math.abs(v) * 100);
  // Stryker disable next-line EqualityOperator: v is never 0 once n isn't
  return n === 0 ? 'at usual' : `${n}% ${v < 0 ? 'under' : 'over'} usual`;
}

/** Under this many price changes in 90 days (about one a month), a product sells rarely. */
export const FEW_SALES = 3;

/** A note when a product sells rarely, so its market price is an old sale; '' otherwise. */
export function fewSalesText(changes: number | undefined): string {
  if (changes == null || changes >= FEW_SALES) return '';
  return changes === 0
    ? "Few sales: its market price hasn't changed in 90 days, so it's an old sale and a rough guide"
    : `Few sales: its market price changed only ${changes === 1 ? 'once' : 'twice'} in 90 days, so it's a rough guide`;
}
