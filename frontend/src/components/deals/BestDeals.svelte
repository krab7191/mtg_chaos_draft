<script lang="ts">
  import { onMount } from 'svelte';
  import { getJSON } from '../../lib/api';
  import { money } from '../../lib/trends';
  import { languageLabel, confirmedNote } from '../../lib/deals';
  import { filters } from '../../lib/filters.svelte';
  import { rank, topPicks, reasons, verdict, isDeal, perPackText, withLive, toCheck, staleStoresText, shippingSettings, shippingCost, packsPerOrder, type BestDealsResponse, type ShippingSettings, type LiveOffer } from '../../lib/bestdeals';
  import Spinner from '../Spinner.svelte';

  let data = $state<BestDealsResponse | null>(null);
  let loading = $state(true);

  // Language and max price come from the shared filter bar above the page.

  const SHIP_KEY = 'bestDealsShipping';
  let ship = $state<ShippingSettings>({ perOrder: {}, packsPerOrder: 3 });
  $effect(() => {
    if (!data) return;
    try { localStorage.setItem(SHIP_KEY, JSON.stringify(ship)); } catch { /* private mode: not remembered */ }
  });

  // Store listings sell within minutes: the CardTrader and Card Kingdom
  // prices of the packs in the top 10 are checked live (read-only) — on load,
  // whenever filters or shipping bring unchecked packs in (e.g. switching to
  // English only), and again once a check is 10 minutes old while the page
  // stays open. After a failure it waits 2 minutes before trying again.
  const FRESH_MS = 10 * 60_000;
  const RETRY_MS = 2 * 60_000;
  let live = $state<'idle' | 'checking' | 'done' | 'failed'>('idle');
  const checkedAt = new Map<number, number>();
  let failedAt = 0;
  let now = $state(Date.now());
  onMount(() => {
    const timer = setInterval(() => (now = Date.now()), 60_000);
    return () => clearInterval(timer);
  });

  async function checkLive(ids: number[]) {
    live = 'checking';
    try {
      const res = await fetch(`/api/best-deals/live?ids=${ids.join(',')}`);
      if (!res.ok) throw new Error(String(res.status));
      const body = (await res.json()) as { offers: LiveOffer[] };
      const at = Date.now();
      ids.forEach(id => checkedAt.set(id, at));
      // Stryker disable next-line ConditionalExpression: checks only start once data is loaded
      if (data) data = { ...data, candidates: withLive(data.candidates, ids, body.offers ?? []) };
      live = 'done';
    } catch {
      failedAt = Date.now();
      live = 'failed'; // the page says prices are from the last read
    }
  }

  $effect(() => {
    if (!data || live === 'checking') return;
    // Stryker disable next-line ConditionalExpression: a check after a failure only succeeds RETRY_MS later anyway
    if (live === 'failed' && now - failedAt < RETRY_MS) return;
    const ids = toCheck(packs, id => now - (checkedAt.get(id) ?? -Infinity) < FRESH_MS);
    if (ids.length > 0) checkLive(ids);
  });

  onMount(async () => {
    const res = await getJSON<BestDealsResponse>('/api/best-deals', "Couldn't load the best deals");
    if (res) {
      let saved: string | null = null;
      try { saved = localStorage.getItem(SHIP_KEY); } catch { /* blocked storage: defaults */ }
      ship = shippingSettings(res.shipping, saved, Object.keys(res.confirmed ?? {}));
      data = res;
    }
    loading = false;
  });

  const ranked = $derived(data ? rank(data.candidates, filters, ship) : []);
  // Packs and boxes are ranked apart: a box is a far bigger buy, and one
  // shouldn't crowd out the pack buys the signals are for.
  const deals = $derived(ranked.filter(isDeal));
  const packs = $derived(deals.filter(r => !r.packsPerBox));
  const picks = $derived(topPicks(packs, 3));
  const runnersUp = $derived(topPicks(packs, 10).slice(3));
  const boxes = $derived(topPicks(deals.filter(r => r.packsPerBox), 5));
  const stale = $derived(staleStoresText(data?.readAt));
</script>

<section class="best">
  {#if loading}
    <Spinner label="Loading the best deals…" />
  {:else if !data}
    <p class="note">Best deals aren't available right now.</p>
  {:else if picks.length === 0 && boxes.length === 0 && stale}
    <p class="stale-stores">No deals to show: store prices are out of date. {stale}. Listings over 2 days old are left out; deals come back once the server can reach the stores again.</p>
  {:else if picks.length === 0 && boxes.length === 0}
    <p class="note">Nothing is listed under TCGplayer's market price right now (store listings refresh daily).</p>
  {:else}
    {#if stale}<p class="stale-stores">{stale}, so those listings are left out.</p>{/if}
    {#if live === 'checking'}
      <Spinner label="Checking store prices live…" />
    {:else if live === 'done'}
      <p class="note live">CardTrader and Card Kingdom prices checked live (rechecked every 10 minutes while this page is open).</p>
    {:else if live === 'failed'}
      <p class="note live">Couldn't reach the stores just now: prices are from the last read (up to 2 hours old). Trying again shortly.</p>
    {/if}
    <ol class="picks" class:stale={live === 'checking'}>
      {#each picks as p, i (p.mtgstocksId + p.store + p.url)}
        <li class="pick">
          <div class="pick__rank">{i + 1}</div>
          <div class="pick__body">
            <h2 class="pick__name">
              {p.setName} {p.productType}
              {#if languageLabel(p.language)}<span class="lang">{languageLabel(p.language)}</span>{/if}
            </h2>
            <p class="pick__buy">
              <strong>{money(p.delivered)}</strong>{p.confirmed ? ' delivered' : ''} at
              {#if p.url}<a href={p.url} target="_blank" rel="noopener noreferrer">{p.store}</a>{:else}{p.store}{/if}
              <span class="muted">{p.confirmed ? `(${money(p.price)} + shipping & tax)` : p.delivered > p.price ? `(${money(p.price)} + about ${money(p.delivered - p.price)} shipping)` : ''}</span>
              {#if perPackText(p)}<span class="per-pack">{perPackText(p)}</span>{/if}
            </p>
            <ul class="pick__why">
              {#each reasons(p) as why (why)}<li>{why}</li>{/each}
            </ul>
          </div>
        </li>
      {/each}
    </ol>

    {#if picks.length === 0}
      <p class="note">No single pack is listed under market right now.</p>
    {/if}
    {#if runnersUp.length > 0}
      <details class="more">
        <summary>Runners-up</summary>
        <ol start="4" class="runners">
          {#each runnersUp as p (p.mtgstocksId + p.store + p.url)}
            <li>
              {p.setName} {p.productType}{languageLabel(p.language) ? ` (${languageLabel(p.language)})` : ''} —
              {money(p.delivered)}{p.confirmed ? ' delivered' : ''}{perPackText(p) ? ` (${perPackText(p)})` : ''} at {p.store}: {verdict(p)}
            </li>
          {/each}
        </ol>
      </details>
    {/if}

    {#if boxes.length > 0}
      <details class="more boxes">
        <summary>Booster boxes</summary>
        <ol class="runners">
          {#each boxes as p (p.mtgstocksId + p.store + p.url)}
            <li>
              {p.setName} {p.productType}{languageLabel(p.language) ? ` (${languageLabel(p.language)})` : ''} —
              {#if p.url}<a href={p.url} target="_blank" rel="noopener noreferrer">{money(p.delivered)}</a>{:else}{money(p.delivered)}{/if}{p.confirmed ? ' delivered' : ''}{perPackText(p) ? ` (${perPackText(p)})` : ''} at {p.store}: {verdict(p)}
            </li>
          {/each}
        </ol>
      </details>
    {/if}

    <details class="settings">
      <summary>How these are picked · shipping</summary>
      <p class="note">
        Every in-stock store listing (Card Kingdom, CardTrader) is ranked on <strong>how far under TCGplayer's market
        price it is today, delivered</strong>: with the store's confirmed shipping and tax, or your shipping estimate below.
        Only listings under market are shown; paying TCGplayer's market price is the yardstick, not a deal.
        Each pick also says how products like it usually moved over the next 3 months: a proven buy signal (climbing;
        rising for Collector), else its lifecycle stage, else for a new set its usual slide. Those records come from sets
        released since 2019, so from 5 years old a product is judged by how products its age moved in 2021–2026 (5–10 years
        about +1%, 20+ years flat). When a product usually falls below what you'd pay, the pick says waiting may pay.
        Typical moves, not promises.
        The top 3 are from different sets. Booster boxes are listed on their own, under the packs: a box is a much bigger
        buy. A box is only included once its pack count is verified, and ships as an order of its own. Unreleased sets,
        products without real sales (only asking prices) and listings far above market are left out. The value of the
        sellable cards inside ($0.50+, no basic lands) is shown but not scored: sealed is bought to keep.
      </p>
      <p class="note">Language and max price come from the filter bar at the top of the page.</p>
      <div class="ship">
        <span>Shipping per order:</span>
        {#each Object.keys(ship.perOrder) as store (store)}
          <label>{store} $<input type="number" min="0" step="0.5" value={ship.perOrder[store]}
            onchange={e => { ship.perOrder[store] = shippingCost(e.currentTarget.value); e.currentTarget.value = String(ship.perOrder[store]); }} /></label>
        {/each}
        <label>Packs per order <input type="number" min="1" step="1" value={ship.packsPerOrder}
          onchange={e => { ship.packsPerOrder = packsPerOrder(e.currentTarget.value); e.currentTarget.value = String(ship.packsPerOrder); }} /></label>
      </div>
      {#if data.confirmed && confirmedNote(data.confirmed)}<p class="note">{confirmedNote(data.confirmed)}</p>{/if}
      <p class="note">Other stores' shipping is a guess (CardTrader Zero's US rate starts at $3.37), without tax. Adjust it to what you actually pay.</p>
    </details>
  {/if}
</section>

<style>
  .note { font-size: 0.85rem; color: var(--color-text-muted); }
  .stale-stores { font-size: 0.9rem; padding: 0.6rem 0.8rem; border: 1px solid var(--color-danger); border-radius: var(--radius); }
  .muted { color: var(--color-text-muted); font-size: 0.85rem; }
  .picks.stale { opacity: 0.5; }
  .live { margin: 0 0 0.6rem; }
  .picks { list-style: none; padding: 0; margin: 0 0 1rem; display: grid; gap: 0.8rem; }
  .pick { display: flex; gap: 0.9rem; padding: 0.8rem 1rem; border: 1px solid var(--color-border); border-radius: var(--radius); background: var(--color-surface); }
  .pick__rank { font-size: 1.6rem; font-weight: 700; color: var(--tone-great); min-width: 1.6rem; }
  .pick__name { font-size: 1rem; margin: 0 0 0.25rem; }
  .pick__buy { margin: 0 0 0.4rem; font-size: 0.9rem; }
  .per-pack { display: block; font-size: 0.8rem; color: var(--color-text-muted); }
  .pick__why { margin: 0; padding-left: 1.1rem; font-size: 0.85rem; color: var(--color-text-muted); }
  .pick__why li:first-child { color: var(--color-text); }
  .lang {
    margin-left: 0.35rem; font-size: 0.7rem; padding: 0 0.4rem; border-radius: 999px; font-weight: 400;
    border: 1px solid var(--color-border); color: var(--color-text-muted); white-space: nowrap;
  }
  .more, .settings { margin-top: 0.8rem; font-size: 0.85rem; }
  .more summary, .settings summary { cursor: pointer; color: var(--color-accent); }
  .runners { font-size: 0.85rem; color: var(--color-text-muted); }
  .ship { display: flex; flex-wrap: wrap; gap: 0.5rem 1rem; align-items: center; font-size: 0.82rem; color: var(--color-text-muted); }
  .ship input { width: 4rem; font: inherit; }
</style>
