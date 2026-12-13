<script lang="ts">
  import PriceInput from './PriceInput.svelte';
  import PackPicker, { type PackChoice, type PickerPack } from './PackPicker.svelte';
  import { send } from '../../lib/send';
  import { toast } from '../../lib/toast.svelte';
  import { localToday, priceFields, type Purchase, type PriceMode } from '../../lib/purchases';

  /** A pack that was just created in the collection (picked from MTGStocks). */
  interface NewPack extends PickerPack { quantity: number; marketPrice: number | null }

  let { packs, loggedIds, oncreated, onpackadded }: {
    packs: PickerPack[];
    loggedIds: Set<number>;
    oncreated: (p: Purchase, addedToStock: boolean) => void;
    onpackadded: (pack: NewPack) => void;
  } = $props();

  let gift       = $state(false);
  let choice     = $state<PackChoice | null>(null);
  let quantity   = $state(1);
  let paid       = $state<number | null>(null);
  let mode       = $state<PriceMode>('total');
  let fees       = $state<number | null>(null);
  let date       = $state(localToday());
  let addToStock = $state(false);
  let saving     = $state(false);

  const unlogged = $derived(packs.filter(p => !loggedIds.has(p.id)).length);
  /** Market price per pack of the chosen pack: a gift's value unless one is typed. */
  const market = $derived(choice == null ? null : choice.kind === 'pack' ? (choice.pack.marketPrice ?? null) : choice.product.marketPrice);
  const priced = $derived(paid != null ? paid >= 0 : gift && market != null);
  const ok = $derived(choice != null && quantity >= 1 && priced && (gift || fees == null || fees >= 0) && !!date && !saving);

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    if (!ok) return;
    saving = true;
    // A gift without a typed value is valued at the market price by the server.
    const purchase = gift
      ? { quantity, ...(paid != null ? priceFields(mode, paid) : {}), gift: true, purchasedOn: date, addToStock }
      : { quantity, ...priceFields(mode, paid!), fees: fees ?? 0, purchasedOn: date, addToStock };
    let created: Purchase | null = null;
    if (choice!.kind === 'pack') {
      const res = await send<Purchase>('/api/purchases', 'POST', { packId: choice!.pack.id, ...purchase }, 'Failed to log purchase');
      if (res && res !== true) created = res;
    } else {
      // Not in the collection yet: add the pack (no stock unless ticked) and the purchase together.
      const c = choice!.product;
      const res = await send<NewPack & { purchase?: Purchase }>('/api/collection', 'POST', {
        mtgstocksId: c.mtgstocksId, name: c.name, setName: c.setName, setCode: c.setCode,
        productType: c.productType, marketPrice: c.marketPrice, weight: 1, ...purchase,
      }, 'Failed to add pack');
      if (res && res !== true) {
        const { purchase: bought, ...pack } = res;
        onpackadded(pack);
        created = bought ?? null;
      }
    }
    saving = false;
    if (!created) return;
    oncreated(created, addToStock);
    toast.show(gift ? 'Gift logged' : 'Purchase logged', 'success');
    // Keep the date for the next line of the same receipt.
    choice = null;
    paid = null;
    fees = null;
    quantity = 1;
  }
</script>

<form class="form" onsubmit={submit}>
  <div class="field">
    <span>Got by</span>
    <div class="kind" role="group" aria-label="Bought or gift">
      <button type="button" class="kind__btn" class:kind__btn--on={!gift} aria-pressed={!gift} onclick={() => (gift = false)}>Buying</button>
      <button type="button" class="kind__btn" class:kind__btn--on={gift} aria-pressed={gift} onclick={() => (gift = true)}>Gift</button>
    </div>
  </div>
  <PackPicker {packs} bind:value={choice} searchCatalog
    describe={p => (loggedIds.has(p.id) ? '' : ' · no price yet')} />
  <label class="field">
    <span>Qty</span>
    <input type="number" min="1" max="999" bind:value={quantity} required />
  </label>
  <PriceInput bind:value={paid} bind:mode {quantity} label={gift ? 'Value' : 'Paid'} required={!gift}
    placeholder={gift && market != null ? `market $${(market * (mode === 'total' ? quantity : 1)).toFixed(2)}` : undefined} />
  {#if !gift}
    <label class="field">
      <span>Tax & shipping</span>
      <input type="number" min="0" step="0.01" inputmode="decimal" placeholder="incl. above" bind:value={fees} />
    </label>
  {/if}
  <label class="field">
    <span>Date</span>
    <input type="date" max={localToday()} bind:value={date} required />
  </label>
  <label class="check">
    <input type="checkbox" bind:checked={addToStock} />
    Also add to stock
  </label>
  <button class="btn-save" type="submit" disabled={!ok}>{saving ? 'Saving…' : gift ? 'Log gift' : 'Log purchase'}</button>
  <p class="form__hint">
    {#if gift}
      A gift's cost is its market value when received{#if market == null && choice != null}: this pack has no market price, so type what it's worth{/if}. It isn't counted as money spent or as a deal.
    {/if}
    Going through old receipts? Leave "add to stock" off, since those packs are already counted.
    The date stays set between entries.
    {#if unlogged > 0}<strong>{unlogged} pack type{unlogged === 1 ? '' : 's'} with no price yet.</strong>{/if}
  </p>
</form>
