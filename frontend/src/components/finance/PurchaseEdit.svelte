<script lang="ts">
  import { untrack } from 'svelte';
  import PriceInput from './PriceInput.svelte';
  import { send } from '../../lib/send';
  import { localToday, priceFields, isGift, type Purchase, type PriceMode } from '../../lib/purchases';
  import { LANGUAGES } from '../../lib/deals';

  interface Sibling { id: number; language?: string }

  let { purchase, siblings = [], onsaved, oncancel }: {
    purchase: Purchase;
    /** The same product's rows in other languages, to move the purchase to. */
    siblings?: Sibling[];
    onsaved: (p: Purchase) => void;
    oncancel: () => void;
  } = $props();

  // Start from the saved values; edits stay local until saved.
  const start = untrack(() => ({ ...purchase }));
  let qty    = $state(start.quantity);
  let paid   = $state<number | null>(start.totalPrice);
  let mode   = $state<PriceMode>('total');
  let fees   = $state<number | null>(start.fees || null);
  let date   = $state(start.purchasedOn);
  let gift   = $state(isGift(start));
  let packId = $state(start.packId);
  let saving = $state(false);

  const langName = (code: string | undefined) => LANGUAGES[code ?? 'en'] ?? code;

  const ok = $derived(qty >= 1 && paid != null && paid >= 0 && (gift || fees == null || fees >= 0) && !!date && !saving);

  async function save(e: SubmitEvent) {
    e.preventDefault();
    if (!ok) return;
    saving = true;
    const updated = await send<Purchase>(`/api/purchases/${start.id}`, 'PUT', {
      quantity: qty, ...priceFields(mode, paid!), fees: gift ? 0 : (fees ?? 0), purchasedOn: date,
      ...(gift !== isGift(start) ? { kind: gift ? 'gift' : 'purchase' } : {}),
      ...(packId !== start.packId ? { packId } : {}),
    }, 'Failed to save');
    saving = false;
    if (updated && updated !== true) onsaved(updated);
  }
</script>

<form class="form form--inline" onsubmit={save}>
  <div class="field">
    <span>Got by</span>
    <div class="kind" role="group" aria-label="Bought or gift">
      <button type="button" class="kind__btn" class:kind__btn--on={!gift} aria-pressed={!gift} onclick={() => (gift = false)}>Buying</button>
      <button type="button" class="kind__btn" class:kind__btn--on={gift} aria-pressed={gift} onclick={() => (gift = true)}>Gift</button>
    </div>
  </div>
  <label class="field">
    <span>Qty</span>
    <input type="number" min="1" max="999" bind:value={qty} required />
  </label>
  <PriceInput bind:value={paid} bind:mode quantity={qty} label={gift ? 'Value' : 'Paid'} />
  {#if !gift}
    <label class="field">
      <span>Tax & shipping</span>
      <input type="number" min="0" step="0.01" inputmode="decimal" placeholder="incl. above" bind:value={fees} />
    </label>
  {/if}
  {#if siblings.length > 0}
    <label class="field">
      <span>Language</span>
      <select bind:value={packId} aria-label="Language of these packs">
        <option value={start.packId}>{langName(start.language)}</option>
        {#each siblings as s (s.id)}<option value={s.id}>{langName(s.language)}</option>{/each}
      </select>
    </label>
  {/if}
  <label class="field">
    <span>Date</span>
    <input type="date" max={localToday()} bind:value={date} required />
  </label>
  <div class="form__actions">
    <button class="btn-save" type="submit" disabled={!ok}>{saving ? 'Saving…' : 'Save'}</button>
    <button class="btn-row" type="button" onclick={oncancel}>Cancel</button>
  </div>
</form>
