<script lang="ts">
  import PriceInput from './PriceInput.svelte';
  import PackPicker, { type PackChoice } from './PackPicker.svelte';
  import { send } from '../../lib/send';
  import { toast } from '../../lib/toast.svelte';
  import { localToday, type PriceMode } from '../../lib/purchases';
  import { netProceeds, money, signed, tone, type Disposal } from '../../lib/portfolio';

  interface PackOption { id: number; setName: string; productType: string; quantity: number; language?: string }

  let { packs, costOf = () => null, oncreated }: {
    packs: PackOption[];
    /** Average cost of a pack's packs in stock that have a logged cost. */
    costOf?: (packId: number) => { avg: number; costed: number } | null;
    oncreated: (d: Disposal) => void;
  } = $props();

  const inStock = $derived(packs.filter(p => p.quantity > 0));

  let choice   = $state<PackChoice | null>(null);
  const packId = $derived(choice?.kind === 'pack' ? choice.pack.id : null);
  let quantity = $state(1);
  let price    = $state<number | null>(null);
  let mode     = $state<PriceMode>('total');
  let fees     = $state<number | null>(null);
  let shipping = $state<number | null>(null);
  let date     = $state(localToday());
  let saving   = $state(false);

  const stock = $derived(packs.find(p => p.id === packId)?.quantity ?? 0);
  const ok = $derived(
    packId != null && quantity >= 1 && quantity <= stock && price != null && price >= 0 &&
    (fees == null || fees >= 0) && (shipping == null || shipping >= 0) && !!date && !saving,
  );
  const total = $derived(price == null ? null : mode === 'total' ? price : price * quantity);
  const net = $derived(total == null ? null : netProceeds({ proceeds: total, fees: fees ?? 0, shipping: shipping ?? 0 }));
  // Profit against the average cost, when every pack sold has a logged cost.
  const basis = $derived(packId == null ? null : costOf(packId));
  const profit = $derived(net != null && basis != null && basis.costed >= quantity ? net - basis.avg * quantity : null);

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    if (!ok) return;
    saving = true;
    const created = await send<Disposal>('/api/sales', 'POST', {
      packId, quantity, ...(mode === 'total' ? { saleTotal: price } : { salePrice: price }),
      fees: fees ?? 0, shipping: shipping ?? 0, soldOn: date,
    }, 'Failed to record sale');
    saving = false;
    if (!created || created === true) return;
    oncreated(created);
    toast.show('Sale recorded', 'success');
    choice = null;
    price = null;
    fees = null;
    shipping = null;
    quantity = 1;
  }
</script>

<form class="form" onsubmit={submit}>
  <PackPicker packs={inStock} bind:value={choice}
    describe={p => ` (${inStock.find(x => x.id === p.id)?.quantity ?? 0} in stock)`} />
  <label class="field">
    <span>Qty</span>
    <input type="number" min="1" max={stock || undefined} bind:value={quantity} required />
  </label>
  <PriceInput bind:value={price} bind:mode {quantity} label="Sold for" />
  <label class="field">
    <span>Marketplace fee</span>
    <input type="number" min="0" step="0.01" inputmode="decimal" placeholder="e.g. TCG fee" bind:value={fees} />
  </label>
  <label class="field">
    <span>Shipping</span>
    <input type="number" min="0" step="0.01" inputmode="decimal" placeholder="you paid" bind:value={shipping} />
  </label>
  <label class="field">
    <span>Date</span>
    <input type="date" max={localToday()} bind:value={date} required />
  </label>
  {#if net != null}
    <span class="form__net">
      net <strong>{money(net)}</strong>{#if profit != null}&nbsp;· <span class="tone--{tone(profit)}">{signed(profit)} profit</span>{/if}
    </span>
  {/if}
  <button class="btn-save" type="submit" disabled={!ok}>{saving ? 'Saving…' : 'Record sale'}</button>
  <p class="form__hint">
    The packs come out of stock. Sold for is what the buyer paid, shipping they paid included; the fee and
    shipping you paid come off it. Profit is the net minus the packs' average cost and goes to realized gains.
    {#if packId != null && quantity > stock}<strong>Only {stock} in stock.</strong>{/if}
  </p>
</form>
