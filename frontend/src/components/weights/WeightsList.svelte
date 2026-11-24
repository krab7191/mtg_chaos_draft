<script lang="ts">
  import { nextSort, sortLabel as sortLabelOf } from '../../lib/sort';
  import { untrack } from 'svelte';
  import SetCard from './SetCard.svelte';
  import { toast } from '../../lib/toast.svelte';
  import { send } from '../../lib/send';
  import { chanceWeights, oddsPct, packsPerSlot, positiveOrZero } from '../../lib/roll';

  let { packs, settings }: {
    packs: any[];
    settings: {
      priceFloor: number;
      priceCap: number;
      quantityCap: number;
      packWeights: Record<string, number>;
    };
  } = $props();

  // ── State ──────────────────────────────────────────────────
  let priceFloor  = $state(untrack(() => settings.priceFloor  > 0 ? settings.priceFloor  : 0));
  let priceCap    = $state(untrack(() => settings.priceCap    > 0 ? settings.priceCap    : 0));
  let quantityCap = $state(untrack(() => settings.quantityCap > 0 ? settings.quantityCap : 0));

  // Initialize ALL packs so we always send the full set on save (no dynamic key additions needed)
  const initMultipliers = (): Record<string, number> => {
    const m: Record<string, number> = {};
    for (const p of packs) {
      m[String(p.id)] = (settings.packWeights ?? {})[String(p.id)] ?? 0;
    }
    return m;
  };
  let multipliers = $state<Record<string, number>>(initMultipliers());
  let sortKey     = $state<'name' | 'price' | 'weight'>('name');
  let sortDir     = $state<'asc' | 'desc'>('asc');
  let saving      = $state(false);
  let frozenOrder = $state<string[] | null>(null);
  let debounceTimer: ReturnType<typeof setTimeout> | null = null;

  // ── Helpers ────────────────────────────────────────────────
  const toNum = positiveOrZero;
  const toInt = (v: string) => positiveOrZero(String(parseInt(v)));
  function updateMult(id: string, value: number) {
    if (sortKey === 'weight' && frozenOrder === null) {
      frozenOrder = sortedSets.map(([id]) => id);
    }
    multipliers[id] = value;
    if (debounceTimer) clearTimeout(debounceTimer);
    debounceTimer = setTimeout(() => { frozenOrder = null; debounceTimer = null; }, 500);
    saveSettings();
  }

  // ── Odds: the same weighting the pack selector draws with ─────
  function computeOdds(
    allPacks: any[],
    floor: number,
    cap: number,
    qtyCap: number,
    mults: Record<string, number>,
  ): Record<string, number> {
    const pct = oddsPct(chanceWeights(allPacks.map(p => ({
      qty: Math.floor(p.quantity / packsPerSlot(p.cardsPerPack ?? 15)),
      price: p.marketPrice ?? null,
      boost: mults[String(p.id)] ?? 0,
    })), { priceFloor: floor, priceCap: cap, quantityCap: qtyCap }));
    return Object.fromEntries(allPacks.map((p, i) => [String(p.id), pct[i]]));
  }

  // ── Sorted sets computation ────────────────────────────────
  function computeSortedSets(
    allPacks: any[],
    currentOdds: Record<string, number>,
    key: typeof sortKey,
    dir: typeof sortDir,
    frozen: string[] | null,
  ): [string, any[]][] {
    if (key === 'weight' && frozen !== null) {
      const packById = new Map(allPacks.map(p => [String(p.id), p]));
      const result: [string, any[]][] = [];
      for (const id of frozen) {
        const p = packById.get(id);
        if (p) result.push([id, [p]]);
      }
      return result;
    }

    if (key === 'name') {
      // Group by set, sort groups alphabetically
      const setMap = new Map<string, any[]>();
      for (const pack of allPacks) {
        if (!setMap.has(pack.setName)) setMap.set(pack.setName, []);
        setMap.get(pack.setName)!.push(pack);
      }
      const sets = Array.from(setMap.entries());
      sets.sort(([a], [b]) => dir === 'asc' ? a.localeCompare(b) : b.localeCompare(a));
      return sets;
    }

    // Price / weight: each pack is its own row — true global ordering
    const fn = key === 'price'
      ? (p: any) => (p.marketPrice ?? 0) as number
      : (p: any) => currentOdds[String(p.id)] ?? 0;

    return [...allPacks]
      .sort((a, b) => dir === 'asc' ? fn(a) - fn(b) : fn(b) - fn(a))
      .map(pack => [String(pack.id), [pack]]);
  }

  // ── Derived ────────────────────────────────────────────────
  const odds       = $derived(computeOdds(packs, priceFloor, priceCap, quantityCap, multipliers));
  const sortedSets = $derived(computeSortedSets(packs, odds, sortKey, sortDir, frozenOrder));

  // ── Sort ───────────────────────────────────────────────────
  function onSortClick(key: typeof sortKey) {
    ({ key: sortKey, dir: sortDir } = nextSort({ key: sortKey, dir: sortDir }, key, 'name'));
  }

  const sortLabel = (key: typeof sortKey, label: string) => sortLabelOf({ key: sortKey, dir: sortDir }, key, label);

  // ── Save ───────────────────────────────────────────────────
  async function saveSettings(showSuccess = false) {
    const ok = await send('/api/settings', 'PUT',
      { priceFloor, priceCap, quantityCap, packWeights: { ...multipliers } }, 'Failed to save');
    if (ok && showSuccess) toast.show('Settings saved', 'success');
  }

  async function save() {
    saving = true;
    await saveSettings(true);
    saving = false;
  }
</script>

<!-- ── Global caps ──────────────────────────────────────── -->
<div class="caps">
  <div class="caps__field">
    <label class="caps__label" for="price-floor">Price floor</label>
    <div class="caps__input-wrap">
      <span class="caps__prefix">$</span>
      <input
        id="price-floor"
        class="caps__input"
        type="number"
        min="0"
        step="1"
        placeholder="None"
        value={priceFloor > 0 ? priceFloor : ''}
        oninput={(e) => { priceFloor = toNum((e.target as HTMLInputElement).value); }}
      />
    </div>
    <span class="caps__hint">Cheap packs treated as this price</span>
  </div>
  <div class="caps__field">
    <label class="caps__label" for="price-cap">Price cap</label>
    <div class="caps__input-wrap">
      <span class="caps__prefix">$</span>
      <input
        id="price-cap"
        class="caps__input"
        type="number"
        min="0"
        step="1"
        placeholder="None"
        value={priceCap > 0 ? priceCap : ''}
        oninput={(e) => { priceCap = toNum((e.target as HTMLInputElement).value); }}
      />
    </div>
    <span class="caps__hint">Expensive packs treated as this price</span>
  </div>
  <div class="caps__field">
    <label class="caps__label" for="qty-cap">Pack qty cap</label>
    <input
      id="qty-cap"
      class="caps__input"
      type="number"
      min="0"
      step="1"
      placeholder="None"
      value={quantityCap > 0 ? quantityCap : ''}
      oninput={(e) => { quantityCap = toInt((e.target as HTMLInputElement).value); }}
    />
    <span class="caps__hint">High-qty packs treated as this qty</span>
  </div>
  <button class="btn-save" disabled={saving} onclick={save}>Save</button>
</div>

<!-- ── Sort bar ────────────────────────────────────────── -->
<div class="pack-sort">
  <span class="pack-sort__label">Sort:</span>
  <button
    class="sort-btn"
    class:sort-btn--active={sortKey === 'name'}
    onclick={() => onSortClick('name')}
  >{sortLabel('name', 'Set')}</button>
  <button
    class="sort-btn"
    class:sort-btn--active={sortKey === 'price'}
    onclick={() => onSortClick('price')}
  >{sortLabel('price', 'Price')}</button>
  <button
    class="sort-btn"
    class:sort-btn--active={sortKey === 'weight'}
    onclick={() => onSortClick('weight')}
  >{sortLabel('weight', 'Odds')}</button>
</div>

<!-- ── Column headers ─────────────────────────────────── -->
<div class="col-headers">
  <span>Qty</span>
  <span>Price</span>
  <span>Odds</span>
  <span>Weight</span>
</div>

<!-- ── Pack list ───────────────────────────────────────── -->
<div class="pack-list">
  {#each sortedSets as [groupKey, setPacks] (groupKey)}
    <SetCard
      setName={setPacks[0].setName}
      packs={setPacks}
      packOdds={odds}
      {multipliers}
      onMultChange={updateMult}
    />
  {/each}
</div>

<style>
  /* ── Caps ──────────────────────────────────────────────── */
  .caps {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-end;
    gap: 0.75rem 1.25rem;
    background: var(--color-surface);
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    padding: 0.9rem 1.1rem;
    margin-bottom: 1.25rem;
  }

  .caps__field {
    display: flex;
    flex-direction: column;
    gap: 0.2rem;
  }

  .caps__label {
    font-size: 0.78rem;
    font-weight: 600;
    color: var(--color-text-muted);
    text-transform: uppercase;
    letter-spacing: 0.04em;
  }

  .caps__input-wrap {
    position: relative;
    display: flex;
    align-items: center;
  }

  .caps__prefix {
    position: absolute;
    left: 0.55rem;
    color: var(--color-text-muted);
    font-size: 0.88rem;
    pointer-events: none;
  }

  .caps__input {
    background: var(--color-bg);
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    color: var(--color-text);
    font-size: 0.88rem;
    padding: 0.35rem 0.55rem;
    width: 7rem;
  }
  .caps__input:focus { outline: none; border-color: var(--color-accent); }
  .caps__input-wrap .caps__input { padding-left: 1.3rem; }

  .caps__hint {
    font-size: 0.72rem;
    color: var(--color-text-muted);
    opacity: 0.7;
  }

  .btn-save {
    background: var(--color-accent);
    color: #fff;
    border: none;
    border-radius: var(--radius);
    padding: 0.4rem 1rem;
    font-size: 0.88rem;
    font-weight: 500;
    cursor: pointer;
    align-self: flex-end;
  }
  .btn-save:hover { opacity: 0.85; }
  .btn-save:disabled { opacity: 0.5; cursor: default; }

  /* ── Sort bar ──────────────────────────────────────────── */
  .pack-sort {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    margin-bottom: 0.75rem;
  }

  .pack-sort__label {
    font-size: 0.78rem;
    color: var(--color-text-muted);
    margin-right: 0.2rem;
  }

  .sort-btn {
    background: none;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    color: var(--color-text-muted);
    font-size: 0.78rem;
    padding: 0.2rem 0.55rem;
    cursor: pointer;
    transition: border-color 0.1s, color 0.1s;
  }
  .sort-btn:hover { border-color: var(--color-accent); color: var(--color-text); }
  .sort-btn--active { border-color: var(--color-accent); color: var(--color-accent); }

  /* ── Column headers ────────────────────────────────────── */
  .col-headers {
    display: flex;
    justify-content: space-between;
    padding: 0.25rem 0.75rem 0.3rem;
    font-size: 0.68rem;
    font-weight: 600;
    color: var(--color-text-muted);
    text-transform: uppercase;
    letter-spacing: 0.05em;
    opacity: 0.7;
  }

  /* ── Pack list ─────────────────────────────────────────── */
  .pack-list {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }
</style>
