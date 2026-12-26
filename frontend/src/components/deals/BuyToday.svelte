<script lang="ts">
  import { onMount } from 'svelte';
  import { getJSON } from '../../lib/api';
  import { money } from '../../lib/trends';
  import { filters } from '../../lib/filters.svelte';
  import { rank, reasons, verdict, perPackText, withLive, staleStoresText, shippingSettings, LIVE_STORES, type BestDealsResponse, type LiveOffer, type Ranked } from '../../lib/bestdeals';
  import { buyToday, daysSince, windowStart } from '../../lib/buytoday';
  import Spinner from '../Spinner.svelte';

  let data = $state<BestDealsResponse | null>(null);
  let loading = $state(true);
  let live = $state<'checking' | 'done' | 'failed' | 'none'>('none');
  // Shipping estimates are set on Best Deals and shared with it.
  let savedShipping = $state<string | null>(null);

  const answer = (d: BestDealsResponse) =>
    buyToday(rank(d.candidates, filters, shippingSettings(d.shipping, savedShipping, Object.keys(d.confirmed ?? {}))), d.asOf);

  onMount(async () => {
    try { savedShipping = localStorage.getItem('bestDealsShipping'); } catch { /* blocked storage: defaults */ }
    const res = await getJSON<BestDealsResponse>('/api/best-deals', "Couldn't load today's prices");
    data = res ?? null;
    loading = false;
    if (res) await checkLive(res);
  });

  // Listings sell within minutes: check the boxes in their period live.
  async function checkLive(res: BestDealsResponse) {
    const { buy, targets } = answer(res);
    const ids = [...buy, ...targets.map(t => t.box)].map(r => r.mtgstocksId)
      .filter(id => res.candidates.some(c => c.mtgstocksId === id && LIVE_STORES.includes(c.store)));
    if (ids.length === 0) return;
    live = 'checking';
    try {
      const r = await fetch(`/api/best-deals/live?ids=${ids.join(',')}`);
      if (!r.ok) throw new Error(String(r.status));
      const body = (await r.json()) as { offers: LiveOffer[] };
      data = { ...res, candidates: withLive(res.candidates, ids, body.offers) };
      live = 'done';
    } catch {
      live = 'failed'; // the page says prices are from the last read
    }
  }

  const today = $derived(data ? answer(data) : null);
  const stale = $derived(staleStoresText(data?.readAt));
  const age = (r: Ranked) => `${daysSince(r.releasedAt, data!.asOf)} days since release`;
</script>

<section>
  {#if loading}
    <Spinner label="Loading today's prices…" />
  {:else if !today}
    <p class="note">Prices aren't available right now.</p>
  {:else}
    {#if stale}<p class="stale-stores">{stale}, so those listings are left out.</p>{/if}
    {#if live === 'checking'}<Spinner label="Checking store prices live…" />
    {:else if live === 'done'}<p class="note">Store prices checked live just now.</p>
    {:else if live === 'failed'}<p class="note">Couldn't reach the stores just now: prices are from the last read.</p>{/if}

    {#if today.buy.length > 0}
      <ol class="picks">
        {#each today.buy as r (r.mtgstocksId)}
          <li class="pick">
            <h2 class="pick__name">{r.setName} {r.productType}</h2>
            <p class="pick__buy">
              <strong>{money(r.delivered)}</strong>{r.confirmed ? ' delivered' : ' with estimated shipping'} at
              <a href={r.url} target="_blank" rel="noopener noreferrer">{r.store}</a>
              <span class="muted">{perPackText(r)}</span>
            </p>
            <ul class="pick__why">
              {#each [age(r), ...reasons(r)] as why (why)}<li>{why}</li>{/each}
            </ul>
          </li>
        {/each}
      </ol>
    {:else}
      <p class="nothing">{today.targets.length > 0 ? 'No store is under market today.' : 'Nothing today.'}</p>
      <p class="note">
        {today.targets.length > 0
          ? 'The stores read here usually charge more than market for new boxes. TCGplayer listings are not read, so check them below.'
          : 'No box is 2 to 4 months old right now, or your filters leave it out.'}
      </p>
    {/if}

    {#if today.targets.length > 0}
      <h2 class="sub">In their cheap period: pay market price or less, delivered</h2>
      <ul class="rows">
        {#each today.targets as t (t.box.mtgstocksId)}
          <li>
            <strong>{t.box.setName} {t.box.productType}</strong>: {money(t.box.market)} or less.
            {#if t.tcgUrl}<a href={t.tcgUrl} target="_blank" rel="noopener noreferrer">TCGplayer listings</a>.{/if}
            <span class="muted">{age(t.box)}{t.store ? `. ${t.store.store}: ${money(t.store.delivered)}, ${verdict(t.store)}` : ''}</span>
          </li>
        {/each}
      </ul>
    {/if}
    {#if today.upcoming.length > 0}
      <h2 class="sub">Coming up</h2>
      <ul class="rows">
        {#each today.upcoming as r (r.mtgstocksId)}
          <li><strong>{r.setName} {r.productType}</strong>: from {windowStart(r.releasedAt)}. Market now {money(r.market)}.</li>
        {/each}
      </ul>
    {/if}

    <details class="how">
      <summary>How this works</summary>
      <p class="note">
        On trial since December 26, 2026. Boxes released since June 2023 cost least 2 to 4 months after release: against
        their own average over the first 18 months, about 20% less for Collector boxes (17) and 5% less for the others (20).
        Boxes released before that kept getting cheaper for longer, so this can change again.
      </p>
      <p class="note">
        TCGplayer's market price (recent sales) is the most to pay. A box moves to the top when a store's price, delivered,
        is under it. Being near its
        lowest price doesn't count: buying on that was no cheaper than simply buying at 3 months.
        Language and max price come from the filter bar; shipping estimates are set on <a href="/admin/bestdeals">Best Deals</a>.
      </p>
    </details>
  {/if}
</section>

<style>
  .note { font-size: 0.85rem; color: var(--color-text-muted); }
  .muted { display: block; color: var(--color-text-muted); font-size: 0.8rem; }
  .stale-stores { font-size: 0.9rem; padding: 0.6rem 0.8rem; border: 1px solid var(--color-danger); border-radius: var(--radius); }
  .nothing { font-size: 1.3rem; font-weight: 700; margin: 0.8rem 0 0.2rem; }
  .picks { list-style: none; padding: 0; margin: 0.8rem 0 1rem; display: grid; gap: 0.8rem; }
  .pick { padding: 0.8rem 1rem; border: 1px solid var(--color-success, var(--color-border)); border-radius: var(--radius); background: var(--color-surface); }
  .pick__name { font-size: 1rem; margin: 0 0 0.25rem; }
  .pick__buy { margin: 0 0 0.4rem; font-size: 0.9rem; }
  .pick__why { margin: 0; padding-left: 1.1rem; font-size: 0.85rem; color: var(--color-text-muted); }
  .sub { font-size: 1rem; margin: 1.2rem 0 0.4rem; }
  .rows { margin: 0; padding-left: 1.1rem; font-size: 0.9rem; display: grid; gap: 0.3rem; }
  .how { margin-top: 1.2rem; font-size: 0.85rem; }
  .how summary { cursor: pointer; color: var(--color-accent); }
</style>
