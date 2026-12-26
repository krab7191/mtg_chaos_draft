<script lang="ts">
  import Spinner from '../Spinner.svelte';
  import { onMount, tick } from 'svelte';
  import Sparkline from './Sparkline.svelte';
  import PriceChart from './PriceChart.svelte';
  import { getJSON } from '../../lib/api';
  import { send } from '../../lib/send';
  import { toast } from '../../lib/toast.svelte';
  import { filters, withinMax } from '../../lib/filters.svelte';
  import { kindShown } from '../../lib/deals';
  import {
    SIGNALS, priceAlertFrom, ruleKindName, backtestRows, backtestFindings, type BacktestSummary, pricesAsOf, staleNote, fewSalesText, provenFor, unprovenSignal, signalTable, priceTone, priceToneText, lifecycleText, lateStart, watchAllMessage, evText, contentsTone, filterRows, YEAR_OPTIONS, yearsLabel, windowFor, isBox, perPack, money, pct, age, alertText, alertsFor, watchFeedback, stockNote, describeRule, groupBySet, MUTE_AT_STOCK, mutedStock,
    type TrendRow, type TrendsResponse, type PricePoint, type KindFilter, type ShowFilter, type RuleProposal,
  } from '../../lib/trends';

  let { canEdit = false }: { canEdit?: boolean } = $props();

  let data = $state<TrendsResponse | null>(null);
  let loading = $state(true);
  let years = $state(2);
  let kind = $state<KindFilter>('box');
  let show = $state<ShowFilter>('all');
  let open = $state<number | null>(null);
  let history = $state<Record<number, PricePoint[]>>({});

  async function load() {
    loading = true;
    const res = await getJSON<TrendsResponse>(`/api/trends?years=${years}`, "Couldn't load price trends");
    if (res) data = res;
    loading = false;
  }

  // The list always includes watched packs, however old. So the window opens
  // wide enough to cover the oldest one, and the dropdown says what's shown.
  onMount(async () => {
    await load();
    const needed = windowFor(data?.products ?? []);
    if (needed > years) {
      years = needed;
      await load();
    }
  });

  // What the shared "hide" filters let through, here and in the alerts.
  const products = $derived(data ? data.products.filter(r => kindShown(r, filters)) : []);
  // The shared max-price filter, per pack so boxes compare fairly.
  const rows = $derived(data ? filterRows(products, kind, show).filter(r => withinMax(perPack(r))) : []);
  const asOf = $derived(data ? pricesAsOf(data.products) : null);
  const alerting = $derived(products.filter(r => r.alerts.length > 0));
  const alertGroups = $derived(groupBySet(alerting));
  const ALERTS_OPEN_KEY = 'trendsAlertsOpen';
  let alertsOpen = $state((() => {
    try { return localStorage.getItem(ALERTS_OPEN_KEY) !== 'false'; } catch { return true; }
  })());
  function rememberAlertsOpen(isOpen: boolean) {
    alertsOpen = isOpen;
    try { localStorage.setItem(ALERTS_OPEN_KEY, String(isOpen)); } catch { /* private mode: not remembered */ }
  }
  // Leave "Needs a look" once nothing alerts (its button is hidden then).
  $effect(() => { if (show === 'alerting' && alerting.length === 0) show = 'all'; });
  const th = $derived(data?.thresholds);

  async function toggle(r: TrendRow, keepOpen = false) {
    open = keepOpen || open !== r.mtgstocksId ? r.mtgstocksId : null;
    if (open != null && !history[open]) {
      const pts = await getJSON<PricePoint[]>(`/api/trends/${r.mtgstocksId}/history`, "Couldn't load price history");
      if (pts) history[r.mtgstocksId] = pts;
    }
  }

  // "Needs a look" spans boxes and packs; picking a kind goes back to all of that kind.
  function pickKind(k: KindFilter) {
    kind = k;
    if (show === 'alerting') show = 'all';
  }

  /** From an alert: show the product's row in the table, scroll to it and open its graph. */
  async function reveal(r: TrendRow) {
    if (show !== 'alerting') { // "Needs a look" already lists it
      kind = isBox(r) ? 'box' : 'pack';
      show = 'all';
    }
    const loading = toggle(r, true);
    await tick();
    document.getElementById(`trend-${r.mtgstocksId}`)?.scrollIntoView({ behavior: 'smooth', block: 'start' });
    await loading;
  }

  async function setWatch(r: TrendRow, watch: boolean, priceAlert: number | null = r.watch?.priceAlert ?? null) {
    const ok = await send(`/api/trends/${r.mtgstocksId}/watch`, 'PUT', { watch, priceAlert }, "Couldn't update the watch");
    if (!ok) return;
    const wasWatched = r.watch != null;
    const hadAlert = r.alerts.length > 0;
    r.watch = watch ? { mtgstocksId: r.mtgstocksId, priceAlert } : null;
    // Recompute this row's alerts locally; the next load confirms them.
    r.alerts = alertsFor(r.trend, r.watch, r.stock, r.deal, provenFor(r, data?.proven));
    // Say right away whether it would alert: on a new watch, or when a
    // changed drop alert starts firing.
    if (watch && (!wasWatched || (!hadAlert && r.alerts.length > 0))) {
      const f = watchFeedback(r);
      toast.show(f.msg, f.alerting ? 'success' : 'info');
    }
  }

  // ── Watch / unwatch every row shown ──────────────────────────
  const allWatched = $derived(rows.length > 0 && rows.every(r => r.watch != null));
  const someWatched = $derived(rows.some(r => r.watch != null));

  async function setWatchAll(watch: boolean) {
    const targets = rows.filter(r => (r.watch != null) !== watch);
    // Stryker disable next-line ConditionalExpression: the box only asks for the opposite of "all watched", so some row always changes
    if (targets.length === 0) return;
    const ok = await send('/api/trends/watch', 'PUT', { ids: targets.map(r => r.mtgstocksId), watch }, "Couldn't update the watches");
    if (!ok) return;
    for (const r of targets) {
      r.watch = watch ? { mtgstocksId: r.mtgstocksId, priceAlert: null } : null;
      r.alerts = alertsFor(r.trend, r.watch, r.stock, r.deal, provenFor(r, data?.proven));
    }
    const m = watchAllMessage(watch, targets.length, targets.filter(r => r.alerts.length > 0).length);
    toast.show(m.msg, m.type);
  }

  let testing = $state(false);
  async function sendTest() {
    testing = true;
    if (await send('/api/trends/notify-test', 'POST', null, "Test alert failed")) {
      toast.show('Test alert sent: check your phone', 'success');
    }
    testing = false;
  }

  // ── Floor rule proposals from the quarterly backtest ─────────
  const kindName = ruleKindName;
  const resultRows = backtestRows;
  let deciding = $state(false);
  async function decide(p: RuleProposal, apply: boolean) {
    deciding = true;
    const ok = await send(`/api/trends/rules/${p.id}/${apply ? 'apply' : 'dismiss'}`, 'POST', null,
      apply ? "Couldn't apply the rule" : "Couldn't dismiss the proposal");
    deciding = false;
    if (!ok) return;
    toast.show(apply ? `New ${kindName(p.kind).toLowerCase()} rule applied` : 'Proposal dismissed', 'success');
    await load(); // signals recompute with the active rules
  }
  let running = $state(false);
  async function runBacktest() {
    running = true;
    const result = await send<BacktestSummary>('/api/trends/backtest', 'POST', null, 'Backtest failed');
    running = false;
    if (!result) return;
    await load();
    const proposed = result !== true && Object.values(result.kinds ?? {}).some(k => k.proposed);
    toast.show(proposed
      ? 'Backtest done: a new rule was proposed, see the top of the page'
      : 'Backtest done: no rule clearly beat the current ones. Results are under "How the signals work".', 'success');
  }

  /** Mixed selection shows as the checkbox's in-between state. */
  function indeterminate(node: HTMLInputElement, value: boolean) {
    node.indeterminate = value;
    return { update(v: boolean) { node.indeterminate = v; } };
  }

  function onPriceInput(r: TrendRow, value: string) {
    const priceAlert = priceAlertFrom(value);
    if (priceAlert === undefined) return; // ignore out-of-range input
    void setWatch(r, true, priceAlert);
  }

  const kindLabel = (r: TrendRow) => r.productType;
</script>

<!-- ── Proposed floor rules ──────────────────────────────── -->
{#each data?.proposals ?? [] as p (p.id)}
  <section class="proposal" aria-label="Proposed floor rule">
    <h2 class="proposal__title">The quarterly backtest found a better floor rule for {kindName(p.kind).toLowerCase()}</h2>
    <table class="proposal__table">
      <thead><tr><th></th><th>Current</th><th>Proposed</th></tr></thead>
      <tbody>
        <tr><td>Rule</td><td>{describeRule(p.current)}</td><td>{describeRule(p.rule)}</td></tr>
        {#if p.metrics}
          {@const cur = resultRows(p.metrics.current)}
          {@const prop = resultRows(p.metrics.proposed)}
          {#each cur as [label, value], i (label)}
            <tr><td>{label}</td><td>{value}</td><td>{prop[i][1]}</td></tr>
          {/each}
        {/if}
      </tbody>
    </table>
    {#if p.metrics}<p class="note">Tested on {p.metrics.products} products, each scored by a rule tuned without its release year.</p>{/if}
    {#if canEdit}
      <div class="proposal__actions">
        <button class="btn-apply" disabled={deciding} onclick={() => decide(p, true)}>Apply</button>
        <button class="link link--btn" disabled={deciding} onclick={() => decide(p, false)}>Dismiss</button>
      </div>
    {/if}
  </section>
{/each}

<!-- ── Alerts ─────────────────────────────────────────────── -->
{#if alerting.length > 0}
  <!-- Collapsible (it gets long); open or closed is remembered in this browser. -->
  <details class="alerts" aria-label="Alerts" open={alertsOpen} ontoggle={e => rememberAlertsOpen(e.currentTarget.open)}>
    <summary class="alerts__summary">
      <h2 class="alerts__title">
        ◆ {alerting.length} watched {alerting.length === 1 ? 'product' : 'products'}{alertGroups.length > 1 ? ` in ${alertGroups.length} sets` : ''}
        {alerting.length === 1 ? 'needs' : 'need'} a look
      </h2>
    </summary>
    {#each alertGroups as g (g.setName)}
      <h3 class="alerts__set">{g.setName}</h3>
      <ul>
        {#each g.rows as r (r.mtgstocksId)}
          <li>
            <button class="link" onclick={() => reveal(r)}>
              {kindLabel(r)}
            </button>
            — {r.alerts.map(a => alertText(r, a)).join('; ')}
            {#if stockNote(r)}<span class="stock-note">{stockNote(r)}</span>{/if}
          </li>
        {/each}
      </ul>
    {/each}
  </details>
{/if}

<!-- ── Filters ────────────────────────────────────────────── -->
<div class="filters">
  <div class="seg" role="group" aria-label="Product kind">
    <button class:on={kind === 'box' && show !== 'alerting'} aria-pressed={kind === 'box' && show !== 'alerting'} onclick={() => pickKind('box')}>Booster boxes</button>
    <button class:on={kind === 'pack' && show !== 'alerting'} aria-pressed={kind === 'pack' && show !== 'alerting'} onclick={() => pickKind('pack')}>Single packs</button>
  </div>
  <div class="seg" role="group" aria-label="Show">
    <button class:on={show === 'all'} aria-pressed={show === 'all'} onclick={() => (show = 'all')}>All</button>
    {#if alerting.length > 0}
      <button class:on={show === 'alerting'} aria-pressed={show === 'alerting'} onclick={() => (show = 'alerting')}>Needs a look ({alerting.length})</button>
    {/if}
    <button class:on={show === 'floor'} aria-pressed={show === 'floor'} onclick={() => (show = 'floor')}>◆ Possible floors</button>
    <button class:on={show === 'watched'} aria-pressed={show === 'watched'} onclick={() => (show = 'watched')}>Watched</button>
  </div>
  <label class="years">
    Released in the last
    <select bind:value={years} onchange={load}>
      {#each YEAR_OPTIONS as y (y)}<option value={y}>{yearsLabel(y)}</option>{/each}
    </select>
  </label>
  {#if data && data.backfilled < data.tracked}
    <span class="history" title="Products with price history loaded">History {data.backfilled}/{data.tracked}</span>
  {/if}
</div>

{#if data && canEdit}
  <p class="phone">
    {#if data.notifications}
      📱 Phone alerts are on: watched products notify you through ntfy when a new alert appears (checked daily).
      <button class="link link--btn" onclick={sendTest} disabled={testing}>{testing ? 'Sending…' : 'Send test alert'}</button>
    {:else}
      📱 Phone alerts are off. Install the free ntfy app, subscribe to a long random topic, and set
      <code>NTFY_URL=https://ntfy.sh/&lt;topic&gt;</code> in the server's <code>.env</code>.
    {/if}
  </p>
{/if}

<!-- ── Table ──────────────────────────────────────────────── -->
{#if asOf}<p class="asof">Market prices: TCGplayer, via MTGStocks, as of {asOf}.</p>{/if}
{#if loading && !data}
  <Spinner label="Loading price trends…" />
{:else if rows.length === 0}
  <p class="note">Nothing matches these filters.</p>
{:else}
  <div class="table-wrap sticky-head">
    <table class="trends">
      <thead>
        <tr>
          <th>Set</th>
          <th class="num">Price</th>
          <th class="num" title="Price now (7-day median) against the first week after release">Since release</th>
          <th title="Months since release, and how products at that age usually moved over the next 3 months: sets slide after release, hit a low, then mostly climb. Hover a cell for the usual low-price months">Lifecycle</th>
          <th class="num" title="Lowest 7-day median price since release: one odd day can't set it">Low since release</th>
          <th class="num" title="Change in the 7-day median price">{th?.trendWindow ?? 30} days</th>
          <th class="num" title="Value of the cards inside that sell as singles ($0.50+, basic lands excluded; pull rates × card prices), and its 2-week change">Contents</th>
          <th>Signal</th>
          <th>Trend</th>
          {#if canEdit}
            <th>
              <label class="watch__all" title={allWatched ? 'Stop watching every row shown' : 'Watch every row shown'}>
                <input
                  type="checkbox"
                  checked={allWatched}
                  use:indeterminate={someWatched && !allWatched}
                  onchange={async e => {
                    const box = e.currentTarget;
                    await setWatchAll(!allWatched);
                    box.checked = allWatched; // snap back if saving failed
                  }}
                />
                Watch
              </label>
            </th>
          {/if}
        </tr>
      </thead>
      <tbody>
        {#each rows as r (r.mtgstocksId)}
          {@const t = r.trend}
          {@const s = t ? SIGNALS[t.signal] : null}
          {@const late = t && t.signal !== 'preorder' ? lateStart(t, r.releasedAt) : null}
          <tr id="trend-{r.mtgstocksId}" class:open={open === r.mtgstocksId} class:alerting={r.alerts.length > 0}>
            <td class="name">
              <button class="link" aria-expanded={open === r.mtgstocksId} onclick={() => toggle(r)}>{r.setName}</button>
              <span class="muted">{kindLabel(r)}</span>
              <span class="sub">{r.releasedAt ? `${r.releasedAt} · ${age(r.releasedAt)}` : 'release date unknown'}</span>
            </td>
            <td class="num">
              {#if priceTone(t)}<span class="price tone--{priceTone(t)}" title={priceToneText(t!)}>{money(t!.current)}</span>{:else}{money(t?.current ?? r.marketPrice)}{/if}
              {#if isBox(r)}<span class="sub">{#if r.packsPerBox}{money(perPack(r))} / pack · {r.packsPerBox} packs{:else}pack count not verified yet{/if}</span>{/if}
              {#if r.priceDoubt}<span class="doubt" title={r.priceDoubt}>⚠ prices disagree</span>{/if}
              {#if fewSalesText(t?.priceChanges)}<span class="sub" title={fewSalesText(t?.priceChanges)}>few sales</span>{/if}
              {#if staleNote(r, asOf)}<span class="doubt" title="This product's price stopped updating">{staleNote(r, asOf)}</span>{/if}
            </td>
            <!-- Preorders have no release price yet: their change is only since listing. -->
            <td class="num" title={t?.signal === 'preorder' ? 'Not released yet' : late?.title}>
              {t && t.signal !== 'preorder' ? pct(-t.dropFromRelease) : '—'}
              {#if late}<span class="sub">{late.since}</span>{/if}
            </td>
            <td class="lifecycle">
              {#if r.lifecycle}
                {@const l = lifecycleText(r.lifecycle, r.releasedAt)}
                <span title={l.title}>{l.label}</span>{#if l.sub}<span class="sub">{l.sub}</span>{/if}
              {:else}—{/if}
            </td>
            <td class="num">
              {t ? money(t.low) : '—'}
              {#if t}<span class="sub">{t.aboveLow < 0.005 ? 'at the low' : `${pct(t.aboveLow)} above`}</span>{/if}
            </td>
            <td class="num">{t ? pct(t.change30) : '—'}</td>
            <td class="num">
              {#if evText(r)}
                <span class="ev tone--{contentsTone(r)}" title="Green: the price is under what the cards inside that sell are worth">{evText(r)!.value}</span>{#if evText(r)!.change}<span class="sub">{evText(r)!.change} 2 wk</span>{/if}
              {:else}—{/if}
            </td>
            <td>
              {#if s}
                {@const unproven = unprovenSignal(r, provenFor(r, data?.proven))}
                <span class="signal signal--{t!.signal}" class:signal--unproven={unproven}
                  title={unproven ? `${s.hint}. No proven edge: in the backtest, buying when this appeared did no better than a typical day for packs this age, so it doesn't alert` : s.hint}
                ><span aria-hidden="true">{s.icon}</span> {s.label}</span>
                {#if t!.signal === 'climbing' && t!.change365 != null}<span class="sub">{pct(t!.change365)} in a year</span>{/if}
                {#if t!.signal === 'rising' && t!.change30 != null}<span class="sub">{pct(t!.change30)} in 30 days</span>{/if}
                {#if mutedStock(r, provenFor(r, data?.proven)) != null}
                  <span class="sub" title="Alerts are muted once you have {MUTE_AT_STOCK}+ packs">alert muted · you own {mutedStock(r, provenFor(r, data?.proven))}</span>
                {/if}
              {:else}
                <span class="muted">no history yet</span>
              {/if}
            </td>
            <td>{#if t}<Sparkline values={t.spark} />{/if}</td>
            {#if canEdit}
              <td class="watch">
                <label class="watch__box">
                  <input type="checkbox" checked={r.watch != null} onchange={async e => {
                    const box = e.currentTarget;
                    await setWatch(r, box.checked, null);
                    box.checked = r.watch != null; // snap back if saving failed
                  }} />
                  <span class="sr-only">Watch {r.setName} {kindLabel(r)}</span>
                </label>
                {#if r.watch}
                  <label class="watch__drop" title="Also alert when the price is this or less{isBox(r) ? ' (for the whole box)' : ''}">
                    <input
                      type="number" min="0.01" max="1000000" step="0.01" inputmode="decimal" placeholder="$ alert"
                      value={r.watch.priceAlert ?? ''}
                      onchange={e => onPriceInput(r, (e.target as HTMLInputElement).value)}
                    />
                    <span class="sr-only">Price alert, in dollars</span>
                  </label>
                {/if}
              </td>
            {/if}
          </tr>
          {#if open === r.mtgstocksId}
            <tr class="detail">
              <td colspan={canEdit ? 10 : 9}>
                <div class="detail__inner">
                  {#if history[r.mtgstocksId]}
                    <PriceChart
                      points={history[r.mtgstocksId]}
                      released={r.releasedAt}
                      low={t?.low ?? null}
                      perPackDivisor={r.packsPerBox ?? 1}
                      title="{r.setName} {kindLabel(r)}: daily market price"
                    />
                  {:else}
                    <Spinner label="Loading history…" />
                  {/if}
                </div>
              </td>
            </tr>
          {/if}
        {/each}
      </tbody>
    </table>
  </div>
{/if}

{#if th}
  <details class="explain">
    <summary>How the signals work</summary>
    <ul>
      <li><strong>Only proven signals alert.</strong> The backtest replays every product's price history and notes
        each time a signal appeared, then asks: how close was that day's price to the lowest price of the next
        6 months? It compares that with a typical day for products the same age, because age alone moves prices a lot
        (new sets fall for months, older ones drift up). A buy signal raises alerts only when it clearly beat a typical
        day. The others still show, faded, because what they describe is true; it just hasn't been a better time to buy.
        {#if data?.lastBacktestSummary?.signals}
          {#each ['regular', 'collector'] as kind}
            {#if signalTable(data.lastBacktestSummary.signals[kind]).length}
              <table class="records">
                <caption>{ruleKindName(kind)}: when the signal appeared</caption>
                <thead><tr><th>Signal</th><th class="num">Within 5% of the 6-month low</th><th class="num">Typical day</th><th class="num">Still to save, avg</th><th class="num">Typical day</th><th class="num">Seen</th><th></th></tr></thead>
                <tbody>
                  {#each signalTable(data.lastBacktestSummary.signals[kind]) as row}
                    <tr class:proven={row.r.proven}>
                      <td>{row.name}</td>
                      <td class="num">{Math.round(row.r.hit5 * 100)}%</td>
                      <td class="num">{Math.round(row.r.typicalHit5 * 100)}%</td>
                      <td class="num">{Math.round(row.r.saved * 100)}%</td>
                      <td class="num">{Math.round(row.r.typicalSaved * 100)}%</td>
                      <td class="num">{row.r.onsets}× on {row.r.products}</td>
                      <td>{row.verdict}</td>
                    </tr>
                  {/each}
                </tbody>
              </table>
            {/if}
          {/each}
        {:else}
          Until the server's backtest has run, the results from 2019–2026 price histories apply: climbing proved
          itself for every product, rising for Collector products; possible floors, dips and new lows didn't.
        {/if}</li>
      <li><strong>◆ Possible floor</strong>, regular packs and boxes: {describeRule(th.floorRules.regular)}.</li>
      <li><strong>◆ Possible floor</strong>, Collector packs and boxes: {describeRule(th.floorRules.collector)}.
        Collector prices often don't drop much after release, so this rule doesn't require a drop.</li>
      <li><strong>Lifecycle</strong>: months since release, against the usual life of a set's price, built from
        this server's history of every product whose prices start at release (regular and Collector separately, each set
        compared with a curve built without its own release year). Sets usually slide after release, hit a low (the
        hover gives the usual months), then climb. The cell shows months since release and how products at that stage
        usually moved over the next 3 months, then this product's price as a multiple of its release price next to the
        usual multiple at that age. Tested on release years each curve wasn't
        built from, the stage held up (before the usual bottom prices mostly kept falling over the next 3 months; past it
        they mostly rose), but the exact multiples didn't, and being cheaper than most at its age didn't mean a bargain
        (those packs went on to rise less). The hover shows the stage's record and the usual range.</li>
      <li><strong>Price colour</strong>: how the price compares with its lowest of the last 6 months (7-day
        median). <span class="tone--great">Green</span>: at it or within 3%; <span class="tone--good">light green</span>: within
        10%; plain: within 20%; <span class="tone--high">yellow</span>: 20–35% over; <span class="tone--higher">orange</span>:
        35–60%; <span class="tone--highest">red</span>: 60%+ over. It says what it could have been had for lately, not where
        it's going: a climbing pack can be red and still get pricier. New releases aren't coloured.</li>
      <li>The price measures here (since release, the low, the {th.trendWindow}-day change and the floor rules) use
        7-day median prices, so one odd day can't set a low or move a change. The Price column is the latest day's.</li>
      <li>The floor rules are backtested on this server's price history: tuned for alerts that land within 5% of the
        eventual low, scored on release years the tuning didn't see, and compared with simply buying a while after
        release.
        {#if data?.lastBacktestSummary}
          <ul class="findings">
            {#each backtestFindings(data.lastBacktestSummary) as line}<li>{line}</li>{/each}
          </ul>
        {:else}
          No backtest results on this server yet.
        {/if}</li>
      <li>Alerts are muted for products you already have {MUTE_AT_STOCK}+ packs of (counting loose packs of the
        same set and kind); the signal still shows in the table.</li>
      <li><strong>▽ Below usual</strong> (watched packs 2+ years old): the week's median price is 15%+ under its usual
        price (the median over the 6 months before the last 2 weeks). Older packs mostly drift up, so this means "cheaper than
        usual right now", not "the bottom": in tests the price kept sliding about half the time.</li>
      <li><strong>$ Store deal</strong> (watched packs, once released): a store lists it in stock 15%+ under TCGplayer's
        market price (see Cheap Packs). Preorder listings don't count: before release the market price is preorder hype.</li>
      <li><strong>↗ Climbing</strong>: a year or more after release, up 25%+ over the past year and not falling over the
        last 30 days. In a one-off test on 2019–2026 price histories (Nov 2026), such packs were higher 6 months later
        85–93% of the time (median +16–26%), against 71–73% for other packs, and only about 1 in 10 dipped 10%+ below the
        price meanwhile: if you want one, waiting for a dip has rarely paid.</li>
      <li><strong>Contents</strong>: what the cards inside a pack that sell as singles are worth on average (cards from
        $0.50; bulk and basic lands count $0; for a box, its packs' value added up), from MTGJSON's pull rates
        and TCGplayer card prices, and how that moved over 2 weeks. When the cards are heating up (spoilers, new decks),
        packs have tended to follow over the next few weeks; when they cool off, waiting tends to pay. In a 90-day test the
        effect was a few percent, so it's a hint, not an alert. It's green when the price is under it (dark green 20%+
        under). Sealed packs usually cost more than their sellable cards, so being over is normal and isn't coloured.</li>
      <li>Not tracked here: Jumpstart (casual half-decks, not drafted) and sleeved retail packs (gone weeks after
        release). Both can still be added to the collection.</li>
      <li><strong>▼ New low</strong> (watched products): the week's median price broke at least 2% below its previous low,
        once a product has 2+ months of history. One cheap sale can't trigger it.</li>
      <li>The rules are re-tested every quarter on the latest price history; a clearly better rule is proposed here
        for you to apply.
        {#if data?.lastBacktest}Last run: {new Date(data.lastBacktest).toLocaleDateString()}.{:else}Not run yet.{/if}
        {#if canEdit}
          <button class="link link--btn" onclick={runBacktest} disabled={running}>{running ? 'Running…' : 'Run backtest now'}</button>
        {/if}
      </li>
      <li><strong>↓ Falling / ↑ Rising</strong>: moved more than {Math.round(th.trendMove * 100)}% over {th.trendWindow} days.</li>
      <li><strong>★ New</strong>: released under {th.newSetDays} days ago, when prices still carry release hype.</li>
      <li>Prices are TCGplayer market prices via MTGStocks. A box's per-pack price assumes its standard pack count.</li>
    </ul>
  </details>
{/if}

<style>
  /* Rows scrolled to from an alert clear the sticky nav. */
  tbody tr { scroll-margin-top: 4rem; }
  .proposal {
    border: 1px solid var(--color-accent);
    border-radius: var(--radius);
    padding: 0.75rem 1rem;
    margin-bottom: 1rem;
    font-size: 0.85rem;
  }
  .proposal__title { font-size: 0.95rem; margin: 0 0 0.5rem; }
  .proposal__table { width: 100%; border-collapse: collapse; }
  .proposal__table th, .proposal__table td {
    text-align: left; vertical-align: top; padding: 0.3rem 0.5rem; border-bottom: 1px solid var(--color-border);
  }
  .proposal__table th { font-size: 0.72rem; color: var(--color-text-muted); font-weight: 500; }
  .proposal__table td:first-child { color: var(--color-text-muted); white-space: nowrap; }
  .proposal__actions { display: flex; gap: 0.75rem; align-items: center; margin-top: 0.6rem; }
  .btn-apply {
    background: var(--color-accent); color: var(--color-text); border: none; border-radius: var(--radius);
    padding: 0.35rem 0.9rem; font: inherit; cursor: pointer;
  }
  .btn-apply:disabled { opacity: 0.6; cursor: default; }

  .alerts {
    border: 1px solid var(--color-success);
    border-radius: var(--radius);
    padding: 0.75rem 1rem;
    margin-bottom: 1rem;
  }
  .alerts__summary { cursor: pointer; }
  .alerts__title { display: inline; font-size: 0.95rem; margin: 0; }
  .alerts[open] .alerts__summary { margin-bottom: 0.4rem; }
  .alerts ul { margin: 0 0 0.35rem; padding-left: 1.1rem; font-size: 0.85rem; }
  .alerts__set { font-size: 0.85rem; font-weight: 600; margin: 0.5rem 0 0.15rem; }
  .stock-note {
    margin-left: 0.4rem; font-size: 0.75rem; padding: 0 0.4rem; border-radius: 999px;
    border: 1px solid var(--color-border); color: var(--color-text-muted); white-space: nowrap;
  }

  .filters { display: flex; flex-wrap: wrap; gap: 0.6rem 1rem; align-items: center; margin-bottom: 0.9rem; }
  .seg { display: inline-flex; border: 1px solid var(--color-border); border-radius: var(--radius); overflow: hidden; }
  .seg button {
    background: none; border: none; color: var(--color-text-muted); font: inherit; font-size: 0.85rem;
    padding: 0.35rem 0.75rem; cursor: pointer;
  }
  .seg button + button { border-left: 1px solid var(--color-border); }
  .seg button.on { background: var(--color-surface); color: var(--color-text); font-weight: 600; }
  .years { font-size: 0.85rem; color: var(--color-text-muted); display: inline-flex; gap: 0.4rem; align-items: center; }
  .years select { font: inherit; }
  .history { font-size: 0.8rem; color: var(--color-text-muted); margin-left: auto; font-variant-numeric: tabular-nums; }

  .note { font-size: 0.85rem; color: var(--color-text-muted); }
  .phone { font-size: 0.82rem; color: var(--color-text-muted); margin: 0 0 0.9rem; }
  .phone code { font-size: 0.78rem; }
  .link--btn { color: var(--color-accent); margin-left: 0.4rem; }

  /* position: relative keeps absolutely positioned bits (screen-reader labels) inside the
     scroll box; otherwise they sit at the table's full width and widen the page on phones. */
  .table-wrap { position: relative; overflow-x: auto; container-type: inline-size; border: 1px solid var(--color-border); border-radius: var(--radius); }
  .trends { width: 100%; border-collapse: collapse; font-size: 0.85rem; font-variant-numeric: tabular-nums; }
  .trends th {
    text-align: left; font-size: 0.72rem; font-weight: 500; color: var(--color-text-muted);
    background: var(--color-surface); padding: 0.45rem 0.7rem; border-bottom: 1px solid var(--color-border); white-space: nowrap;
  }
  .trends td { padding: 0.45rem 0.7rem; border-bottom: 1px solid var(--color-border); white-space: nowrap; vertical-align: middle; }
  .trends .num { text-align: right; }
  .trends tr.alerting td:first-child { box-shadow: inset 3px 0 0 var(--color-success); }
  .name { white-space: normal !important; min-width: 11rem; }
  .muted { color: var(--color-text-muted); font-size: 0.85em; white-space: nowrap; }
  .sub { display: block; font-size: 0.7rem; color: var(--color-text-muted); }
  .link { background: none; border: none; padding: 0; font: inherit; color: var(--color-text); cursor: pointer; text-align: left; }
  .link:hover, .link:focus-visible { text-decoration: underline; }

  .signal { font-size: 0.78rem; padding: 0.1rem 0.45rem; border-radius: 999px; border: 1px solid var(--color-border); white-space: nowrap; }
  .signal--floor { border-color: var(--color-success); color: var(--color-text); font-weight: 600; }
  .signal--falling { color: var(--color-text-muted); }
  .doubt { display: block; font-size: 0.72rem; color: var(--tone-higher); cursor: help; }
  .signal--climbing { color: var(--color-text); font-weight: 600; }

  .watch { display: flex; gap: 0.4rem; align-items: center; }
  .watch__all { display: inline-flex; gap: 0.35rem; align-items: center; cursor: pointer; }
  .watch__drop input { width: 5.6rem; font: inherit; font-size: 0.8rem; }
  .detail td { background: var(--color-bg); padding: 0.75rem 1rem 1rem; white-space: normal; }
  /* On a phone the table is wider than the screen: keep the chart screen-wide
     and in view while the table scrolls sideways. */
  /* Sized to the visible table box (not the window: on a wide screen the
     window is wider than the page, and a window-wide panel made the table
     scroll sideways). The detail cell's padding is 1rem a side. */
  .detail__inner { position: sticky; left: 1rem; max-width: calc(100cqi - 2rem); }

  .signal--unproven { opacity: 0.55; }
  .lifecycle { font-size: 0.85rem; white-space: nowrap; cursor: help; }
  .records { border-collapse: collapse; margin: 0.6rem 0; font-size: 0.78rem; }
  .records caption { text-align: left; font-weight: 600; color: var(--color-text); padding-bottom: 0.25rem; }
  .records th, .records td { padding: 0.2rem 0.6rem; border-bottom: 1px solid var(--color-border); text-align: left; }
  .records .num { text-align: right; }
  .records tr.proven td { color: var(--color-text); }
  .asof { font-size: 0.78rem; color: var(--color-text-muted); margin: 0.5rem 0; }
  .explain { margin-top: 1rem; font-size: 0.85rem; color: var(--color-text-muted); }
  .explain summary { cursor: pointer; }
  .explain ul { padding-left: 1.1rem; }

  .sr-only {
    position: absolute; width: 1px; height: 1px; margin: -1px; padding: 0; border: 0;
    overflow: hidden; clip-path: inset(50%); white-space: nowrap;
  }

</style>
