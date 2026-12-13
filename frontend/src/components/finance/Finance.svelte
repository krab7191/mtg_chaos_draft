<script lang="ts">
  import { untrack } from 'svelte';
  import { toast } from '../../lib/toast.svelte';
  import { send } from '../../lib/send';
  import PurchaseForm from './PurchaseForm.svelte';
  import SaleForm from './SaleForm.svelte';
  import PurchaseEdit from './PurchaseEdit.svelte';
  import SaleEdit from './SaleEdit.svelte';
  import DraftEdit from './DraftEdit.svelte';
  import { packCost, discount, verdict, formatDiscount, formatReturn, isGift, type Purchase } from '../../lib/purchases';
  import { languageLabel, ESTIMATE_NOTE } from '../../lib/deals';
  import { portfolio, activity, netProceeds, sortHoldings, nextHoldingSort, parseHoldingSort, type Disposal, type HoldingSort, type HoldingSortKey, money, signed, tone, packsLabel } from '../../lib/portfolio';

  interface Pack {
    id: number;
    name?: string;
    setCode?: string;
    setName: string;
    productType: string;
    quantity: number;
    marketPrice: number | null;
    priceEstimated?: boolean;
    mtgstocksId?: number | null;
    language?: string;
    languages?: string[];
  }

  let { purchases: initialPurchases, disposals: initialDisposals, packs: initialPacks, canEdit = false }: {
    purchases: Purchase[];
    disposals: Disposal[];
    packs: Pack[];
    canEdit?: boolean;
  } = $props();

  let purchases = $state<Purchase[]>(untrack(() => initialPurchases.map(p => ({ ...p }))));
  let disposals = $state<Disposal[]>(untrack(() => initialDisposals.map(d => ({ ...d }))));
  let packs     = $state<Pack[]>(untrack(() => initialPacks.map(p => ({ ...p }))));

  const pf      = $derived(portfolio(purchases, disposals, packs));

  // ── Holdings sort (remembered per browser) ─────────────────
  const SORT_KEY = 'finance-holdings-sort';
  let holdingSort = $state<HoldingSort | null>(readSort());
  function readSort(): HoldingSort | null {
    try { return parseHoldingSort(localStorage.getItem(SORT_KEY)); } catch { return null; }
  }
  function sortBy(key: HoldingSortKey) {
    setSort(nextHoldingSort(holdingSort, key));
  }
  function setSort(s: HoldingSort | null) {
    holdingSort = s;
    try {
      if (holdingSort) localStorage.setItem(SORT_KEY, JSON.stringify(holdingSort));
      else localStorage.removeItem(SORT_KEY);
    } catch { /* storage unavailable */ }
  }
  const holdings = $derived(sortHoldings(pf.positions, holdingSort));
  // Phones show cards without the header row: a menu sorts them instead.
  const SORT_OPTIONS: [string, string][] = [
    ['', 'Default order'],
    ['unrealized:desc', 'Unrealized, highest'], ['unrealized:asc', 'Unrealized, lowest'],
    ['gain:desc', '% gain, highest'], ['gain:asc', '% gain, lowest'],
    ['realized:desc', 'Realized, highest'], ['realized:asc', 'Realized, lowest'],
    ['avgCost:desc', 'Avg cost, highest'], ['avgCost:asc', 'Avg cost, lowest'],
    ['name:asc', 'Name, A–Z'], ['name:desc', 'Name, Z–A'],
  ];
  const sortValue = $derived(holdingSort ? `${holdingSort.key}:${holdingSort.dir}` : '');
  function pickSort(value: string) {
    const [key, dir] = value.split(':') as [HoldingSortKey, HoldingSort['dir']];
    setSort(value ? { key, dir } : null);
  }
  const ariaSort = (key: HoldingSortKey) =>
    holdingSort?.key === key ? (holdingSort.dir === 'desc' ? 'descending' : 'ascending') : 'none';
  const active = (key: HoldingSortKey) => holdingSort?.key === key;
  const icon = (key: HoldingSortKey) => (active(key) ? (holdingSort!.dir === 'desc' ? '↓' : '↑') : '⇅');
  const rows    = $derived(activity(purchases, disposals));
  const loggedIds = $derived(new Set(purchases.map(p => p.packId)));
  /** Average cost of a pack's costed packs in stock (for a sale's profit preview). */
  const avgCostOf = (packId: number) => {
    const pos = pf.positions.find(p => p.packId === packId);
    return pos && pos.costed > 0 ? { avg: pos.avgCost, costed: pos.costed } : null;
  };
  /** Other rows of the same product (another language), to move a purchase to. */
  const siblingsOf = (packId: number) => {
    const me = packs.find(p => p.id === packId);
    return me?.mtgstocksId == null ? [] : packs.filter(p => p.mtgstocksId === me.mtgstocksId && p.id !== packId);
  };
  const packOptions = $derived(
    [...packs].sort((a, b) => a.setName.localeCompare(b.setName) || a.productType.localeCompare(b.productType)),
  );

  let openForm = $state<'buy' | 'sale' | null>(null);
  let editing  = $state<string | null>(null); // activity row key

  // ── Keep stock in step with sales (for the sale form's limits) ──
  function moveStock(packId: number, delta: number) {
    const p = packs.find(x => x.id === packId);
    // Stryker disable next-line ConditionalExpression: every pack moved is in packs (new ones are added first)
    if (p) p.quantity = Math.max(0, p.quantity + delta);
  }

  function onPurchase(p: Purchase, addedToStock: boolean) {
    purchases = [p, ...purchases]; // activity() and portfolio() order by date
    if (addedToStock) moveStock(p.packId, p.quantity);
  }
  function onPackAdded(p: Pack) {
    if (!packs.some(x => x.id === p.id)) packs = [...packs, p];
  }
  function onPurchaseSaved(p: Purchase) {
    purchases = purchases.map(x => (x.id === p.id ? p : x));
    editing = null;
  }
  function onSale(d: Disposal) {
    disposals = [d, ...disposals];
    moveStock(d.packId, -d.quantity);
  }
  function onSaleSaved(d: Disposal) {
    const before = disposals.find(x => x.id === d.id);
    // Stryker disable next-line ConditionalExpression: an edited sale is always in disposals
    if (before) moveStock(d.packId, before.quantity - d.quantity);
    disposals = disposals.map(x => (x.id === d.id ? d : x));
    editing = null;
  }
  function onDraftSaved(records: Disposal[]) {
    const byId = new Map(records.map(r => [r.id, r]));
    disposals = disposals.map(x => byId.get(x.id) ?? x);
    editing = null;
  }

  function deletePurchase(p: Purchase) {
    toast.confirm(`Delete the ${p.purchasedOn} purchase of ${p.setName} ${p.productType}? Stock is not changed.`, async () => {
      if (await send(`/api/purchases/${p.id}`, 'DELETE', null, 'Failed to delete')) {
        purchases = purchases.filter(x => x.id !== p.id);
      }
    }, undefined, 'Delete');
  }
  function undoSale(d: Disposal) {
    toast.confirm(`Undo the ${d.disposedOn} sale of ${d.quantity} ${d.setName} ${d.productType}? The packs go back into stock.`, async () => {
      if (await send(`/api/sales/${d.id}`, 'DELETE', null, 'Failed to undo sale')) {
        disposals = disposals.filter(x => x.id !== d.id);
        moveStock(d.packId, d.quantity);
      }
    }, undefined, 'Undo sale');
  }

  const sum = (list: Disposal[], f: (d: Disposal) => number) => list.reduce((s, d) => s + f(d), 0);

  function gainOf(list: Disposal[]): number | null {
    let g: number | null = null;
    for (const d of list) {
      const r = pf.results.get(d.id)?.gain;
      if (r != null) g = (g ?? 0) + r;
    }
    return g;
  }
  const unknownOf = (list: Disposal[]) => list.reduce((n, d) => n + (pf.results.get(d.id)?.unknownPacks ?? 0), 0);
</script>

<div class="finance">
  <!-- ── Overview ─────────────────────────────────────────── -->
  {#if pf.boughtPacks > 0 || pf.giftedPacks > 0}
    <p class="invested">
      {#if pf.boughtPacks > 0}
        All purchases: <strong>{money(pf.invested)}</strong> for {packsLabel(pf.boughtPacks)}{#if pf.purchaseFees > 0}&nbsp;(incl. {money(pf.purchaseFees)} tax & shipping){/if}.
      {/if}
      {#if pf.giftedPacks > 0}
        Gifts: {packsLabel(pf.giftedPacks)} worth <strong>{money(pf.giftValue)}</strong> at market when received (their cost).
      {/if}
      Of those, {[
        `${pf.stockPacks - pf.uncostedPacks} in stock`,
        pf.openedPacks > 0 ? `${pf.openedPacks} opened or given away` : '',
        pf.disposedPacks > 0 ? `${pf.disposedPacks} sold or drafted` : '',
      ].filter(Boolean).join(' · ')}.
    </p>
  {/if}
  <div class="summary">
    <div class="card">
      <span class="card__label">Holdings</span>
      <span class="card__value">{money(pf.value)}</span>
      <span class="card__sub">
        {packsLabel(pf.stockPacks)} in stock at today's market, before any costs of selling{#if pf.uncostedPacks > 0}&nbsp;· {pf.uncostedPacks} with no logged cost{/if}
      </span>
    </div>
    <div class="card">
      <span class="card__label">Unrealized</span>
      <span class="card__value tone--{tone(pf.unrealized)}">
        {signed(pf.unrealized)}<span class="card__pct">{formatReturn(pf.unrealizedPct)}</span>
      </span>
      <span class="card__sub">packs in stock with a logged cost of {money(pf.cost)}, before tax & shipping (like market prices)</span>
    </div>
    <div class="card">
      <span class="card__label">Realized</span>
      <span class="card__value tone--{tone(pf.realized)}">{signed(pf.realized)}</span>
      <span class="card__sub">
        recorded sales & drafts · {money(pf.proceeds)} collected{#if pf.unknownPacks > 0}&nbsp;· {packsLabel(pf.unknownPacks)} with no logged cost{/if}
      </span>
    </div>
    <div class="card">
      <span class="card__label">Opened or given away</span>
      <span class="card__value">{money(pf.openedCost)}</span>
      <span class="card__sub">cost of {packsLabel(pf.openedPacks)} that left stock without a sale: opened, free drafts, prizes or gifts. Not a loss{#if pf.openedGiftValue > 0.005}; gifts among them, worth {money(pf.openedGiftValue)}, cost nothing{/if}</span>
    </div>
  </div>

  <!-- ── Holdings ─────────────────────────────────────────── -->
  {#if pf.positions.length > 0}
    <section class="section">
      <div class="section__header">
        <h2 class="section__title">Holdings</h2>
        <label class="holdings__sort">
          <span class="muted">Sort</span>
          <select value={sortValue} onchange={e => pickSort(e.currentTarget.value)}>
            {#each SORT_OPTIONS as [value, label] (value)}<option {value}>{label}</option>{/each}
          </select>
        </label>
      </div>
      <div class="table-wrap sticky-head holdings-wrap">
        <table class="holdings">
          <colgroup>
            <col />
            {#each { length: 7 } as _, i (i)}<col class="holdings__col" />{/each}
          </colgroup>
          <thead>
            <tr>
              <th aria-sort={ariaSort('name')}>
                <button class="sort" class:sort--active={active('name')} title="Sort by name" onclick={() => sortBy('name')}>
                  Pack<span class="sort__icon" aria-hidden="true">{icon('name')}</span>
                </button>
              </th>
              <th class="num">In stock</th>
              <th class="num" aria-sort={ariaSort('avgCost')}>
                <button class="sort" class:sort--active={active('avgCost')} title="Sort by average cost" onclick={() => sortBy('avgCost')}>
                  Avg cost<span class="sort__icon" aria-hidden="true">{icon('avgCost')}</span>
                </button>
              </th>
              <th class="num">Market</th>
              <th class="num">Value</th>
              <th class="num group-start" aria-sort={ariaSort('unrealized')}>
                <button class="sort" class:sort--active={active('unrealized')} title="Sort by unrealized $" onclick={() => sortBy('unrealized')}>
                  Unrealized<span class="sort__icon" aria-hidden="true">{icon('unrealized')}</span>
                </button>
              </th>
              <th class="num" aria-sort={ariaSort('gain')}>
                <button class="sort" class:sort--active={active('gain')} title="Sort by % gain" onclick={() => sortBy('gain')}>
                  %<span class="sort__icon" aria-hidden="true">{icon('gain')}</span>
                </button>
              </th>
              <th class="num" aria-sort={ariaSort('realized')}>
                <button class="sort" class:sort--active={active('realized')} title="Sort by realized $" onclick={() => sortBy('realized')}>
                  Realized<span class="sort__icon" aria-hidden="true">{icon('realized')}</span>
                </button>
              </th>
            </tr>
          </thead>
          <tbody>
            {#each holdings as h (h.packId)}
              <tr class:closed={h.stock === 0}>
                <td class="holdings__name">
                  {h.setName} <span class="muted holdings__type">{h.productType}</span>{#if languageLabel(h.language)}{' '}<span class="lang">{languageLabel(h.language)}</span>{/if}
                  {#if h.bought > 0 || h.gifted > 0 || h.uncosted > 0}
                    <span class="holdings__detail">
                      {[
                        h.bought > 0 ? `${h.bought} bought` : '',
                        h.gifted > 0 ? `${h.gifted} gifted` : '',
                        h.disposed > 0 ? `${h.disposed} sold/drafted` : '',
                        h.opened > 0 ? `${h.opened} opened or given away` : '',
                        h.uncosted > 0 ? `${h.uncosted} with no logged cost` : '',
                      ].filter(Boolean).join(' · ')}
                    </span>
                  {/if}
                </td>
                <td class="num" data-label="In stock">{h.stock}</td>
                <td class="num" data-label="Avg cost">{h.costed > 0 ? money(h.avgCost) : '—'}</td>
                <td class="num" data-label="Market">{money(h.currentPrice)}{#if h.estimated}<span class="est" title={ESTIMATE_NOTE}>*</span>{/if}</td>
                <td class="num" data-label="Value">{money(h.value)}{#if h.estimated && h.value != null}<span class="est" title={ESTIMATE_NOTE}>*</span>{/if}</td>
                <td class="num group-start tone--{tone(h.unrealized)}" data-label="Unrealized">{h.unrealized != null ? signed(h.unrealized) : '—'}</td>
                <td class="num muted-cell" data-label="%">{h.unrealizedPct != null ? formatReturn(h.unrealizedPct) : '—'}</td>
                <td class="num tone--{tone(h.realized)}" data-label="Realized">{h.disposed > 0 ? signed(h.realized) : '—'}</td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
      <p class="note">
        In stock is what Manage Collection shows. Avg cost and unrealized cover packs with a logged purchase,
        without tax & shipping (market prices don't include them). Logged packs that left stock without being
        recorded as sold or drafted (opened yourself, used in a free draft, given as prizes or gifts) count as
        "opened or given away".
      </p>
    </section>
  {/if}

  <!-- ── Activity ─────────────────────────────────────────── -->
  <section class="section">
    <div class="section__header">
      <h2 class="section__title">Activity</h2>
      {#if canEdit}
        <div class="section__actions">
          <button class="btn-link" class:btn-link--on={openForm === 'buy'}
            onclick={() => (openForm = openForm === 'buy' ? null : 'buy')}>+ Log a purchase</button>
          <button class="btn-link" class:btn-link--on={openForm === 'sale'}
            onclick={() => (openForm = openForm === 'sale' ? null : 'sale')}>+ Record a sale</button>
        </div>
      {/if}
    </div>

    {#if canEdit && openForm === 'buy'}
      <PurchaseForm packs={packOptions} {loggedIds} oncreated={onPurchase} onpackadded={onPackAdded} />
    {:else if canEdit && openForm === 'sale'}
      <SaleForm packs={packOptions} costOf={avgCostOf} oncreated={onSale} />
    {/if}

    {#if rows.length === 0}
      <p class="empty">
        Nothing yet. Enter what you paid when adding packs on Manage Collection, or log past purchases here.
        Approved drafts show up here automatically.
      </p>
    {:else}
      <ul class="log">
        {#each rows as row (row.key)}
          <li class="log__item">
            {#if row.type === 'buy'}
              {@const p = row.purchase}
              {@const each = packCost(p) / p.quantity}
              {@const gift = isGift(p)}
              {@const d = gift || p.currentEstimated ? null : discount(each, p.currentPrice)}
              <div class="log__main">
                {#if gift}<span class="tag tag--gift">Gift</span>{:else}<span class="tag tag--buy">Buy</span>{/if}
                <span class="log__date">{p.purchasedOn}</span>
                <span class="log__name">{p.setName} <span class="muted">{p.productType}</span>{#if languageLabel(p.language)}{' '}<span class="lang">{languageLabel(p.language)}</span>{/if}</span>
                {#if canEdit && editing !== row.key}
                  <button class="btn-row" onclick={() => (editing = row.key)}>Edit</button>
                  <button class="btn-row btn-row--danger" title="Delete purchase" onclick={() => deletePurchase(p)}>✕</button>
                {/if}
              </div>
              {#if editing === row.key}
                <PurchaseEdit purchase={p} siblings={siblingsOf(p.packId)} onsaved={onPurchaseSaved} oncancel={() => (editing = null)} />
              {/if}
              <div class="log__nums">
                <span>
                  {#if gift}
                    <strong>{money(p.totalPrice)}</strong> at market for {packsLabel(p.quantity)}{#if p.quantity > 1}&nbsp;({money(each)} each){/if} · its cost
                  {:else}
                    <strong>{money(p.totalPrice)}</strong> for {packsLabel(p.quantity)}{#if p.quantity > 1}&nbsp;({money(each)} each){/if}{#if p.fees > 0}&nbsp;· incl. {money(p.fees)} tax & shipping{/if}
                  {/if}
                </span>
                <span title={p.currentEstimated ? ESTIMATE_NOTE : 'Market price per pack today'}>
                  market {money(p.currentPrice)}{#if p.currentEstimated}<span class="est">*</span>{/if}
                  {#if d != null}<span class="tone--{verdict(d) ?? 'none'} strong">{formatDiscount(d)}</span>{/if}
                </span>
              </div>
            {:else if row.type === 'sale'}
              {@const s = row.disposal}
              {@const r = pf.results.get(s.id)}
              <div class="log__main">
                <span class="tag tag--sale">Sale</span>
                <span class="log__date">{s.disposedOn}</span>
                <span class="log__name">{s.setName} <span class="muted">{s.productType}</span>{#if languageLabel(s.language)}{' '}<span class="lang">{languageLabel(s.language)}</span>{/if}</span>
                {#if canEdit && editing !== row.key}
                  <button class="btn-row" onclick={() => (editing = row.key)}>Edit</button>
                  <button class="btn-row btn-row--danger" title="Undo sale" onclick={() => undoSale(s)}>✕</button>
                {/if}
              </div>
              {#if editing === row.key}
                <SaleEdit sale={s} onsaved={onSaleSaved} oncancel={() => (editing = null)} />
              {/if}
              <div class="log__nums">
                <span>
                  <strong>{money(s.proceeds)}</strong> for {packsLabel(s.quantity)}{#if s.quantity > 1}&nbsp;({money(s.proceeds / s.quantity)} each){/if}{#if s.fees > 0}&nbsp;− {money(s.fees)} fee{/if}{#if (s.shipping ?? 0) > 0}&nbsp;− {money(s.shipping)} shipping{/if}{#if s.fees > 0 || (s.shipping ?? 0) > 0}&nbsp;= <strong>{money(netProceeds(s))}</strong> net{/if}
                </span>
                <span class="tone--{tone(r?.gain)} strong">
                  {r?.gain != null ? `${signed(r.gain)} gain` : 'no logged cost'}
                </span>
              </div>
            {:else}
              {@const list = row.disposals}
              {@const collected = sum(list, d => d.proceeds)}
              {@const market = sum(list, d => d.marketValue ?? 0)}
              {@const gain = gainOf(list)}
              {@const unknown = unknownOf(list)}
              <div class="log__main">
                <span class="tag tag--draft">Draft</span>
                <span class="log__date">{row.date}</span>
                <span class="log__name">
                  {packsLabel(sum(list, d => d.quantity))} opened
                  <span class="muted">{list.map(d => d.setName).join(', ')}</span>
                </span>
                {#if canEdit && row.draftId != null && editing !== row.key}
                  <button class="btn-row" onclick={() => (editing = row.key)}>Edit</button>
                {/if}
              </div>
              {#if editing === row.key && row.draftId != null}
                <DraftEdit draftId={row.draftId} {collected} onsaved={onDraftSaved} oncancel={() => (editing = null)} />
              {/if}
              <div class="log__nums">
                <span>
                  <strong>{money(collected)}</strong> collected{#if market > 0}&nbsp;· market {money(market)}{/if}
                </span>
                <span class="tone--{tone(gain)} strong">
                  {gain != null ? `${signed(gain)} gain` : 'no logged cost'}
                </span>
                {#if gain != null && unknown > 0}
                  <span>{packsLabel(unknown)} with no logged cost</span>
                {/if}
              </div>
            {/if}
          </li>
        {/each}
      </ul>
    {/if}
  </section>
</div>

<style>
  .muted { color: var(--color-text-muted); font-size: 0.85em; }
  .strong { font-weight: 600; }
  .est { color: var(--color-text-muted); margin-left: 0.1em; cursor: help; }
  .tone--good { color: var(--color-success); }
  .tone--bad  { color: var(--color-danger); }
  .tone--fair, .tone--none { color: inherit; }

  /* ── Summary ──────────────────────────────────────────────── */
  .summary {
    display: grid;
    grid-template-columns: repeat(4, minmax(0, 1fr));
    gap: 0.6rem;
    margin-bottom: 1.75rem;
  }
  .card {
    display: flex;
    flex-direction: column;
    gap: 0.15rem;
    padding: 0.8rem 0.9rem;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    background: var(--color-surface);
    min-width: 0;
  }
  .card__label { font-size: 0.75rem; color: var(--color-text-muted); }
  .card__value { font-size: 1.3rem; font-weight: 600; font-variant-numeric: tabular-nums; }
  .card__pct { font-size: 0.82rem; font-weight: 500; margin-left: 0.35rem; }
  .card__sub { font-size: 0.72rem; color: var(--color-text-muted); }

  @media (max-width: 959px) { .summary { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
  @media (max-width: 479px) { .summary { grid-template-columns: 1fr; } }

  /* ── Sections ─────────────────────────────────────────────── */
  .section { margin-bottom: 2rem; }
  .section__header {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: 0.5rem 1rem;
    margin-bottom: 0.75rem;
  }
  .section__title {
    font-size: 1rem;
    font-weight: 600;
    color: var(--color-text-muted);
    margin: 0 0 0.75rem;
  }
  .section__header .section__title { margin: 0; }
  .section__actions { display: flex; gap: 1rem; }
  .note, .empty {
    font-size: 0.75rem;
    color: var(--color-text-muted);
    opacity: 0.85;
    margin: 0.5rem 0 0;
  }
  .empty { font-size: 0.85rem; padding: 1rem 0; }

  /* ── Holdings ─────────────────────────────────────────────── */
  .table-wrap {
    overflow-x: auto;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
  }
  .holdings {
    width: 100%;
    border-collapse: collapse;
    font-size: 0.85rem;
    font-variant-numeric: tabular-nums;
  }
  .holdings th {
    text-align: left;
    font-size: 0.72rem;
    font-weight: 500;
    color: var(--color-text-muted);
    background: var(--color-surface);
    padding: 0.45rem 0.7rem;
    border-bottom: 1px solid var(--color-border);
    white-space: nowrap;
  }
  /* Sortable headers: a faint ⇅ marks them; the active one is highlighted. */
  .sort {
    display: inline-flex;
    align-items: center;
    gap: 0.25rem;
    background: none;
    border: none;
    border-radius: var(--radius);
    padding: 0.1rem 0.3rem;
    margin: -0.1rem -0.3rem;
    font: inherit;
    color: inherit;
    cursor: pointer;
    white-space: nowrap;
  }
  .sort:hover { color: var(--color-text); background: rgba(255, 255, 255, 0.06); }
  .sort:focus-visible { outline: 2px solid var(--color-accent); outline-offset: 1px; }
  .sort__icon { opacity: 0.45; font-size: 0.85em; }
  .sort--active { color: var(--color-text); font-weight: 600; }
  .sort--active .sort__icon { opacity: 1; color: var(--color-accent); }
  .holdings td {
    padding: 0.45rem 0.7rem;
    border-bottom: 1px solid var(--color-border);
    white-space: nowrap;
  }
  .holdings tr:last-child td { border-bottom: none; }
  .holdings .num { text-align: right; }
  .holdings .muted-cell { color: var(--color-text-muted); font-size: 0.8rem; }
  /* The pack type wraps as a whole, never mid-name ("Play / Booster"). */
  .holdings__type { white-space: nowrap; }
  .holdings__name { white-space: normal !important; min-width: 12rem; }
  /* Numbers fit their content until there's room for even columns; the name
     always takes what's left. */
  .holdings th:last-child, .holdings td:last-child { padding-right: 1rem; }
  .holdings th:first-child, .holdings td:first-child { padding-left: 1rem; }
  /* A rule between the position (what you hold) and the return columns. */
  .holdings .group-start { border-left: 1px solid var(--color-border); }
  .holdings__sort { display: none; align-items: center; gap: 0.4rem; font-size: 0.85rem; }
  .holdings__sort select {
    background: var(--color-surface);
    color: var(--color-text);
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    padding: 0.3rem 0.5rem;
    font: inherit;
  }
  @media (min-width: 1100px) {
    .holdings { font-size: 0.9rem; }
    .holdings th, .holdings td { padding-top: 0.6rem; padding-bottom: 0.6rem; }
  }
  @media (min-width: 1300px) { .holdings__col { width: 7.5rem; } }
  @media (min-width: 1600px) { .holdings__col { width: 9rem; } }

  /* Phones and tablets: each pack is a card, the name on top, then its
     labelled numbers: what you hold, then what it returned (two rows on a
     phone, one on a tablet). */
  @media (max-width: 959px) {
    .holdings__sort { display: inline-flex; }
    .holdings-wrap { max-height: none; overflow: visible; border: none; border-radius: 0; }
    .holdings, .holdings tbody { display: block; }
    .holdings colgroup { display: none; }
    .holdings thead {
      position: absolute; width: 1px; height: 1px; overflow: hidden;
      clip-path: inset(50%); white-space: nowrap;
    }
    .holdings tr {
      display: grid;
      grid-template-columns: repeat(4, minmax(0, 1fr));
      gap: 0.5rem 0.6rem;
      padding: 0.7rem 0.8rem;
      margin-bottom: 0.5rem;
      border: 1px solid var(--color-border);
      border-radius: var(--radius);
      background: var(--color-surface);
    }
    .holdings td, .holdings td:first-child, .holdings td:last-child {
      display: flex;
      flex-direction: column;
      gap: 0.1rem;
      padding: 0;
      border: none;
      text-align: left;
      min-width: 0;
    }
    .holdings td::before {
      content: attr(data-label);
      font-size: 0.68rem;
      color: var(--color-text-muted);
    }
    .holdings td.num { text-align: left; }
    .holdings td.holdings__name { display: block; grid-column: 1 / -1; min-width: 0; font-size: 0.95rem; }
    .holdings td.holdings__name::before { content: none; }
    .holdings .group-start { border-left: none; }
    .holdings .muted-cell { font-size: inherit; }
  }
  @media (min-width: 560px) and (max-width: 959px) {
    .holdings tr { grid-template-columns: repeat(7, minmax(0, 1fr)); }
  }
  .holdings__detail { display: block; font-size: 0.7rem; color: var(--color-text-muted); }
  .invested { font-size: 0.85rem; color: var(--color-text-muted); margin: 0 0 0.6rem; }
  .invested strong { color: var(--color-text); }
  .holdings tr.closed td { opacity: 0.55; }

  /* ── Activity ─────────────────────────────────────────────── */
  .btn-link {
    background: none;
    border: none;
    color: var(--color-accent);
    font-size: 0.85rem;
    cursor: pointer;
    padding: 0;
  }
  .btn-link--on { text-decoration: underline; }
  .log {
    list-style: none;
    margin: 0;
    padding: 0;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    overflow: hidden;
  }
  .log__item {
    padding: 0.55rem 0.75rem;
    border-bottom: 1px solid var(--color-border);
    display: flex;
    flex-direction: column;
    gap: 0.2rem;
  }
  .log__item:last-child { border-bottom: none; }
  .log__main { display: flex; align-items: baseline; gap: 0.6rem; min-width: 0; }
  .log__date {
    font-size: 0.75rem;
    color: var(--color-text-muted);
    font-variant-numeric: tabular-nums;
    flex-shrink: 0;
  }
  .log__name {
    flex: 1;
    min-width: 0;
    font-size: 0.88rem;
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  /* A phone can't fit set, type and language on one line: wrap rather than cut them off. */
  @media (max-width: 599px) { .log__name { white-space: normal; } }
  .log__nums {
    display: flex;
    flex-wrap: wrap;
    gap: 0.2rem 1rem;
    font-size: 0.78rem;
    color: var(--color-text-muted);
    font-variant-numeric: tabular-nums;
  }
  .log__nums strong { color: var(--color-text); font-weight: 600; }
  .tag {
    font-size: 0.65rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.04em;
    padding: 0.05rem 0.4rem;
    border-radius: var(--radius);
    border: 1px solid currentColor;
    flex-shrink: 0;
    align-self: center;
  }
  .tag--buy   { color: var(--color-accent); }
  .tag--sale  { color: var(--color-success); }
  .tag--draft { color: var(--color-text-muted); }
  .tag--gift  { color: var(--color-text); }
  .lang {
    white-space: nowrap;
    font-size: 0.72rem;
    padding: 0 0.3rem;
    border: 1px solid var(--color-accent);
    border-radius: var(--radius);
    color: var(--color-accent);
  }

  /* ── Forms (shared by the form components) ────────────────── */
  .finance :global(.form) {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-start;
    gap: 0.6rem 0.75rem;
    padding: 0.75rem;
    margin-bottom: 1rem;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    background: var(--color-surface);
  }
  .finance :global(.form--inline) { padding: 0.5rem 0 0.25rem; margin: 0; border: none; background: none; }
  .finance :global(.form__actions) { display: flex; align-items: center; gap: 0.5rem; align-self: center; }
  .finance :global(.form__hint) {
    flex-basis: 100%;
    margin: 0;
    font-size: 0.72rem;
    color: var(--color-text-muted);
    opacity: 0.85;
  }
  .finance :global(.field) {
    display: flex;
    flex-direction: column;
    gap: 0.2rem;
    font-size: 0.75rem;
    color: var(--color-text-muted);
  }
  .finance :global(.field--wide) { flex: 1 1 100%; }
  .finance :global(.field input), .finance :global(.field select) {
    padding: 0.35rem 0.5rem;
    background: var(--color-bg);
    color: var(--color-text);
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    font-size: 0.9rem;
    font-variant-numeric: tabular-nums;
  }
  .finance :global(.field input[type='number']) { width: 6.5rem; }
  .finance :global(.field input:focus), .finance :global(.field select:focus) { outline: none; border-color: var(--color-accent); }
  .finance :global(.check) {
    display: flex;
    align-items: center;
    gap: 0.35rem;
    font-size: 0.82rem;
    color: var(--color-text-muted);
    align-self: center;
  }
  .finance :global(.check input) { accent-color: var(--color-accent); }
  .finance :global(.kind) { display: flex; }
  .finance :global(.kind__btn) {
    background: var(--color-bg);
    border: 1px solid var(--color-border);
    color: var(--color-text-muted);
    font-size: 0.82rem;
    padding: 0.35rem 0.6rem;
    cursor: pointer;
  }
  .finance :global(.kind__btn:first-child) { border-radius: var(--radius) 0 0 var(--radius); }
  .finance :global(.kind__btn:last-child) { border-radius: 0 var(--radius) var(--radius) 0; border-left: none; }
  .finance :global(.kind__btn--on) { border-color: var(--color-accent); color: var(--color-accent); }
  .finance :global(.kind__btn--on + .kind__btn) { border-left: 1px solid var(--color-accent); }
  .finance :global(.form__net) { align-self: center; font-size: 0.82rem; color: var(--color-text-muted); font-variant-numeric: tabular-nums; }
  .finance :global(.form__net strong) { color: var(--color-text); }
  .finance :global(.btn-save) {
    background: var(--color-accent);
    color: white;
    border: none;
    border-radius: var(--radius);
    padding: 0.45rem 1.1rem;
    font-size: 0.9rem;
    cursor: pointer;
    align-self: center;
  }
  .finance :global(.btn-save:disabled) { opacity: 0.5; cursor: not-allowed; }
  .finance :global(.btn-row) {
    background: none;
    border: 1px solid var(--color-border);
    color: var(--color-text-muted);
    border-radius: var(--radius);
    padding: 0.1rem 0.45rem;
    font-size: 0.72rem;
    cursor: pointer;
    flex-shrink: 0;
  }
  .finance :global(.btn-row:hover) { border-color: var(--color-accent); color: var(--color-accent); }
  .finance :global(.btn-row--danger:hover) { border-color: var(--color-danger); color: var(--color-danger); }
</style>
