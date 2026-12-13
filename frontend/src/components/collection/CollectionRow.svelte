<script lang="ts">
  import { LANGUAGES, languageLabel, ESTIMATE_NOTE } from '../../lib/deals';

  interface Pack {
    id: number;
    productType: string;
    marketPrice: number | null;
    /** marketPrice is an estimate from the English pack's price. */
    priceEstimated?: boolean;
    quantity: number;
    cardsPerPack: number;
    language?: string;
    /** The only languages the row can be in (its product is a foreign printing); absent when any. */
    languages?: string[];
  }

  let { pack, onQtyChange, onDelete, onLanguage }: {
    pack: Pack;
    onQtyChange: (id: number, delta: number) => void;
    onDelete: (id: number, label: string) => void;
    /** Mark quantity packs (all of them when null) as being in another language. */
    onLanguage?: (id: number, language: string, quantity: number | null) => Promise<boolean>;
  } = $props();

  const ALL = Object.entries(LANGUAGES).filter(([code]) => code !== 'other');
  const choices = $derived(pack.languages ? ALL.filter(([code]) => pack.languages!.includes(code)) : ALL);
  const movable = $derived(choices.some(([code]) => code !== (pack.language ?? 'en')));
  const current = $derived(pack.language ?? 'en');
  const lang = $derived(languageLabel(pack.language));

  let editing  = $state(false);
  let target   = $state('ja');
  let moveQty  = $state(1);
  let moving   = $state(false);

  function open() {
    target = choices.find(([code]) => code !== current)![0];
    moveQty = pack.quantity;
    editing = true;
  }
  const canMove = $derived(target !== current && (pack.quantity === 0 || (moveQty >= 1 && moveQty <= pack.quantity)) && !moving);

  async function move(e: SubmitEvent) {
    e.preventDefault();
    if (!canMove || !onLanguage) return;
    moving = true;
    // All of them moves the row with its purchases and sales; fewer moves only stock.
    const ok = await onLanguage(pack.id, target, moveQty >= pack.quantity ? null : moveQty);
    moving = false;
    if (ok) editing = false;
  }
</script>

<div class="pack-row" class:row--empty={pack.quantity === 0}>
  <span class="pack-row__type">{pack.productType}{#if lang}{' '}<span class="pack-row__lang" title="{lang} packs: priced only from a verified {lang} product">{lang}</span>{/if}</span>
  <span class="pack-row__cpp">({pack.cardsPerPack})</span>
  <div class="qty">
    <button
      class="qty__btn qty__btn--dec"
      onclick={() => onQtyChange(pack.id, -1)}
      disabled={pack.quantity === 0}
    >-</button>
    <span class="qty__val">{pack.quantity}{pack.cardsPerPack <= 8 ? ' *' : ''}</span>
    <button
      class="qty__btn qty__btn--inc"
      onclick={() => onQtyChange(pack.id, +1)}
    >+</button>
  </div>
  <span class="price-val" title={pack.marketPrice != null && pack.priceEstimated ? ESTIMATE_NOTE : undefined}>
    {pack.marketPrice != null ? `$${pack.marketPrice.toFixed(2)}${pack.priceEstimated ? '*' : ''}` : '—'}
  </span>
  {#if onLanguage && movable}
    <button class="btn-lang" onclick={() => (editing ? (editing = false) : open())} title="Mark as another language">Lang</button>
  {/if}
  <button
    class="btn-delete"
    onclick={() => onDelete(pack.id, pack.productType)}
    title="Remove"
  >✕</button>
</div>
{#if editing}
  <form class="lang-form" onsubmit={move}>
    {#if pack.quantity > 0}
      <label>Move <input type="number" min="1" max={pack.quantity} bind:value={moveQty} aria-label="Packs to move" /> of {pack.quantity}</label>
    {/if}
    <label>to
      <select bind:value={target} aria-label="Language">
        {#each choices as [code, name] (code)}<option value={code} disabled={code === current}>{name}</option>{/each}
      </select>
    </label>
    <button type="submit" class="btn-lang" disabled={!canMove}>{moving ? 'Moving…' : 'Move'}</button>
    <button type="button" class="btn-lang" onclick={() => (editing = false)}>Cancel</button>
    <span class="lang-form__hint">
      {#if pack.quantity === 0 || moveQty >= pack.quantity}Its purchases and sales move too.{:else}Only stock moves; purchases stay here (move them on Finance).{/if}
      Foreign packs are priced only from their own language's product.
    </span>
  </form>
{/if}

<style>
  .pack-row {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    padding: 0.5rem 0.75rem;
    border-bottom: 1px solid var(--color-border);
  }
  .pack-row:last-child { border-bottom: none; }
  .pack-row:hover { background: var(--color-surface); }
  .pack-row.row--empty { opacity: 0.4; }

  .pack-row__type {
    flex: 1;
    min-width: 0;
    font-size: 0.9rem;
    font-weight: 400;
    color: var(--color-text-muted);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  @media (max-width: 599px) { .pack-row__type { white-space: normal; } }
  .pack-row__cpp {
    font-size: 0.78rem;
    opacity: 0.6;
    flex-shrink: 0;
  }

  .price-val {
    font-size: 0.85rem;
    color: var(--color-text-muted);
    font-variant-numeric: tabular-nums;
    width: 4.5rem;
    text-align: right;
    flex-shrink: 0;
  }

  .qty {
    display: flex;
    align-items: center;
    gap: 0.35rem;
    flex-shrink: 0;
    margin-left: 1rem;
  }

  .qty__val {
    min-width: 1.5rem;
    text-align: center;
    font-variant-numeric: tabular-nums;
    font-size: 0.9rem;
  }

  .qty__btn {
    background: none;
    border: 1px solid var(--color-border);
    color: var(--color-text-muted);
    border-radius: var(--radius);
    width: 1.6rem;
    height: 1.6rem;
    font-size: 1rem;
    line-height: 1;
    display: flex;
    align-items: center;
    justify-content: center;
    padding: 0;
    cursor: pointer;
  }
  .qty__btn:hover { border-color: var(--color-accent); color: var(--color-accent); }
  .qty__btn:disabled { opacity: 0.3; cursor: not-allowed; }

  .pack-row__lang {
    white-space: nowrap;
    font-size: 0.72rem;
    padding: 0.05rem 0.35rem;
    border: 1px solid var(--color-accent);
    border-radius: var(--radius);
    color: var(--color-accent);
  }

  .btn-lang {
    background: none;
    border: 1px solid var(--color-border);
    color: var(--color-text-muted);
    border-radius: var(--radius);
    padding: 0.2rem 0.45rem;
    font-size: 0.78rem;
    flex-shrink: 0;
    cursor: pointer;
  }
  .btn-lang:hover:not(:disabled) { border-color: var(--color-accent); color: var(--color-accent); }
  .btn-lang:disabled { opacity: 0.5; cursor: not-allowed; }

  .lang-form {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem 0.75rem;
    padding: 0.5rem 0.75rem;
    border-bottom: 1px solid var(--color-border);
    background: var(--color-surface);
    font-size: 0.8rem;
    color: var(--color-text-muted);
  }
  .lang-form input, .lang-form select {
    padding: 0.2rem 0.35rem;
    background: var(--color-bg);
    color: var(--color-text);
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    font-size: 0.8rem;
  }
  .lang-form input { width: 3.5rem; }
  .lang-form__hint { flex-basis: 100%; font-size: 0.72rem; }

  .btn-delete {
    background: none;
    border: 1px solid var(--color-border);
    color: var(--color-text-muted);
    border-radius: var(--radius);
    padding: 0.2rem 0.45rem;
    font-size: 0.78rem;
    flex-shrink: 0;
    cursor: pointer;
  }
  .btn-delete:hover { border-color: var(--color-danger); color: var(--color-danger); }
</style>
