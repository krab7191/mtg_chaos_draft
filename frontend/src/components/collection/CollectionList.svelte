<script lang="ts">
  import { nextSort, sortLabel as sortLabelOf } from '../../lib/sort';
  import { untrack } from 'svelte';
  import CollectionCard from './CollectionCard.svelte';
  import { computeSortedSets, type CollectionSort, type Pack } from '../../lib/collection';
  import { toast } from '../../lib/toast.svelte';
  import { toastNetworkError, toastResponseError } from '../../lib/api';
  import { send } from '../../lib/send';

  let { packs: initialPacks }: { packs: Pack[] } = $props();

  // ── State ──────────────────────────────────────────────────
  let packs      = $state<Pack[]>(untrack(() => initialPacks.map(p => ({ ...p }))));
  let sortKey    = $state<CollectionSort>('name');
  let sortDir    = $state<'asc' | 'desc'>('asc');

  // ── Derived ────────────────────────────────────────────────
  const totalCount = $derived(packs.reduce((s, p) => s + p.quantity, 0));
  const totalValue = $derived(packs.reduce((s, p) => s + (p.marketPrice ?? 0) * p.quantity, 0));

  // Rows keep the order they were sorted into: taps don't re-sort. Re-sorting
  // on each tap moved a row that hit 0 (empty packs go last in their set), or
  // changed rank in the Qty sort, out from under the next tap, which then hit
  // another pack. Re-sorts on a sort click or when rows are added or removed.
  const rowIds = $derived(packs.map(p => p.id).join(','));
  const order = $derived.by(() => {
    const key = sortKey, dir = sortDir;
    void rowIds;
    return untrack(() => computeSortedSets(packs, key, dir))
      .map(([key, ps]) => [key, ps.map(p => p.id)] as [string, number[]]);
  });
  const byId = $derived(new Map(packs.map(p => [p.id, p])));
  const sortedSets = $derived(order.map(([key, ids]) => [key, ids.map(id => byId.get(id)!)] as [string, Pack[]]));

  // ── Sort ───────────────────────────────────────────────────
  function onSortClick(key: typeof sortKey) {
    ({ key: sortKey, dir: sortDir } = nextSort({ key: sortKey, dir: sortDir }, key, 'name'));
  }

  const sortLabel = (key: typeof sortKey, label: string) => sortLabelOf({ key: sortKey, dir: sortDir }, key, label);

  // ── Qty update ─────────────────────────────────────────────
  async function onQtyChange(id: number, delta: number) {
    const pack = packs.find(p => p.id === id);
    // Stryker disable next-line ConditionalExpression: rows come from packs, so it's always found
    if (!pack) return;
    const prev = pack.quantity;
    const next = Math.max(0, prev + delta);
    pack.quantity = next;
    if (!(await send(`/api/collection/${id}`, 'PUT', { quantity: next }, 'Failed to update quantity'))) {
      pack.quantity = prev;
    }
  }

  // ── Language ───────────────────────────────────────────────
  // Moving every pack relabels the row (or merges it into the row already in
  // that language); moving some splits them off. The server returns the row
  // the packs are in now.
  async function onLanguage(id: number, language: string, quantity: number | null): Promise<boolean> {
    const source = packs.find(p => p.id === id);
    // Stryker disable next-line ConditionalExpression: rows come from packs, so it's always found
    if (!source) return false;
    const moved = await send<Pack>(`/api/collection/${id}/language`, 'POST',
      quantity == null ? { language } : { language, quantity }, 'Failed to change language');
    if (!moved || moved === true) return false;
    const rest = quantity == null
      ? packs.filter(p => p.id !== id)
      : packs.map(p => (p.id === id ? { ...p, quantity: p.quantity - quantity } : p));
    const kept = { ...moved, releasedAt: moved.releasedAt ?? source.releasedAt };
    packs = rest.some(p => p.id === kept.id) ? rest.map(p => (p.id === kept.id ? kept : p)) : [...rest, kept];
    return true;
  }

  // ── Delete ─────────────────────────────────────────────────
  function onDelete(id: number, label: string) {
    toast.confirm(`Remove "${label}"?`, async () => {
      try {
        const res = await fetch(`/api/collection/${id}`, { method: 'DELETE' });
        if (!res.ok) return toastResponseError('Failed to delete', res);
      } catch {
        return toastNetworkError('Failed to delete');
      }
      packs = packs.filter(p => p.id !== id);
    });
  }
</script>

<!-- ── Header ────────────────────────────────────────────── -->
<div class="collection__header">
  <h2 class="collection__heading">In your collection</h2>
  {#if totalCount > 0}
    <span class="collection__value"><strong>{totalCount}</strong> packs</span>
  {/if}
  {#if totalValue > 0}
    <span class="collection__value"><strong>${totalValue.toFixed(2)}</strong></span>
  {/if}
</div>

<!-- ── Sort ──────────────────────────────────────────────── -->
<div class="collection__sort">
  <span class="collection__sort-label">Sort:</span>
  <button
    class="sort-btn"
    class:sort-btn--active={sortKey === 'name'}
    onclick={() => onSortClick('name')}
  >{sortLabel('name', 'Set')}</button>
  <button
    class="sort-btn"
    class:sort-btn--active={sortKey === 'qty'}
    onclick={() => onSortClick('qty')}
  >{sortLabel('qty', 'Qty')}</button>
  <button
    class="sort-btn"
    class:sort-btn--active={sortKey === 'price'}
    onclick={() => onSortClick('price')}
  >{sortLabel('price', 'Price')}</button>
  <button
    class="sort-btn"
    class:sort-btn--active={sortKey === 'released'}
    onclick={() => onSortClick('released')}
  >{sortLabel('released', 'Released')}</button>
</div>

<p class="collection__disclaimer">Prices update automatically once a day.</p>
{#if packs.some(p => p.cardsPerPack <= 8)}
  <p class="collection__footnote">* Non-standard pack size; multiples needed.</p>
{/if}

<!-- ── List ──────────────────────────────────────────────── -->
{#if packs.length === 0}
  <p class="collection__empty">Nothing yet — search above to add some packs.</p>
{:else}
  <div class="pack-list">
    {#each sortedSets as [groupKey, setPacks] (groupKey)}
      <CollectionCard
        setName={setPacks[0].setName}
        packs={setPacks}
        {onQtyChange}
        {onDelete}
        {onLanguage}
      />
    {/each}
  </div>
{/if}

<style>
  .collection__header {
    display: flex;
    align-items: baseline;
    gap: 1rem;
    margin-bottom: 0.75rem;
  }

  .collection__heading {
    font-size: 1rem;
    font-weight: 600;
    color: var(--color-text-muted);
    margin-bottom: 0;
  }

  .collection__value {
    font-size: 0.85rem;
    color: var(--color-text-muted);
  }
  .collection__value strong {
    color: var(--color-text);
    font-variant-numeric: tabular-nums;
  }

  .collection__sort {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    margin-bottom: 0.6rem;
  }

  .collection__sort-label {
    font-size: 0.78rem;
    color: var(--color-text-muted);
  }

  .collection__disclaimer {
    font-size: 0.78rem;
    color: var(--color-text-muted);
    opacity: 0.6;
    margin-bottom: 0.75rem;
  }

  .collection__footnote {
    font-size: 0.75rem;
    color: var(--color-text-muted);
    opacity: 0.7;
    margin-bottom: 0.75rem;
  }

  .collection__empty {
    color: var(--color-text-muted);
    padding: 2rem 0;
    text-align: center;
    font-size: 0.9rem;
  }

  .sort-btn {
    background: none;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    padding: 0.2rem 0.55rem;
    font-size: 0.78rem;
    color: var(--color-text-muted);
    cursor: pointer;
    transition: border-color 0.1s, color 0.1s;
  }
  .sort-btn:hover { border-color: var(--color-accent); color: var(--color-accent); }
  .sort-btn--active { border-color: var(--color-accent); color: var(--color-accent); }

  .pack-list {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }
</style>
