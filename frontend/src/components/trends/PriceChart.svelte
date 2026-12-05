<script lang="ts">
  // Daily price chart for one product: the price line, a dashed line at the
  // low since release, a marker at release, and a crosshair + tooltip that
  // snaps to the nearest day.
  import type { PricePoint } from '../../lib/trends';
  import { money } from '../../lib/trends';
  import { chartRange, pickChartRange } from '../../lib/chartRange.svelte';
  import { DAY, rangesFor, shownRange, inRange, priceRange, priceTicks, timeTicks, thinTicks, nearestIndex, keyStep, type Range } from '../../lib/chart';

  let { points, released = null, low = null, lowLabel = 'low', perPackDivisor = 1, title }: {
    points: PricePoint[];
    released?: string | null;
    low?: number | null;
    /** What the dashed line is: "low" (since release) or e.g. "usual". */
    lowLabel?: string;
    /** Show a box's price per pack too when > 1. */
    perPackDivisor?: number;
    title: string;
  } = $props();

  // Drawn at the chart's real width, so text stays its normal size on a
  // phone instead of shrinking with the whole picture.
  let boxWidth = $state(0);
  const W = $derived(Math.max(280, Math.round(boxWidth || 720)));
  const H = $derived(W < 500 ? 200 : 220);
  const M = { top: 12, right: 12, bottom: 24, left: 52 };
  const iw = $derived(W - M.left - M.right), ih = $derived(H - M.top - M.bottom);

  const all = $derived(points.map(p => ({ t: new Date(p.day).getTime(), v: p.price })));
  const spanDays = $derived(all.length > 1 ? (all[all.length - 1].t - all[0].t) / DAY : 0);

  // Visible range: the one last picked on any chart (remembered), else the
  // past year (everything, for younger products).
  const ranges = $derived(rangesFor(spanDays));
  const range = $derived<Range>(shownRange(chartRange.picked, spanDays));
  const data = $derived(inRange(all, range));
  function pickRange(r: Range) { pickChartRange(r); hover = null; }

  const scale = $derived.by(() => {
    if (data.length < 2) return null;
    const t0 = data[0].t, t1 = data[data.length - 1].t;
    const { lo, hi } = priceRange(data.map(d => d.v));
    const x = (t: number) => M.left + ((t - t0) / (t1 - t0 || 1)) * iw;
    const y = (v: number) => M.top + (1 - (v - lo) / (hi - lo)) * ih;
    const { ticks, label: tickLabel } = priceTicks(lo, hi);
    const xticks = thinTicks(timeTicks(t0, t1), iw);
    const path = data.map((p, i) => `${i ? 'L' : 'M'}${x(p.t).toFixed(1)},${y(p.v).toFixed(1)}`).join('');
    return { x, y, ticks, xticks, path, t0, t1, tickLabel, lo, hi };
  });

  let hover = $state<number | null>(null);

  function onMove(e: PointerEvent) {
    if (!scale) return;
    const svg = (e.currentTarget as SVGElement).closest('svg')!;
    const rect = svg.getBoundingClientRect();
    const px = ((e.clientX - rect.left) / rect.width) * W;
    hover = nearestIndex(data.map(d => d.t), scale.t0 + ((px - M.left) / iw) * (scale.t1 - scale.t0));
  }

  function onKey(e: KeyboardEvent) {
    if (!data.length) return;
    const next = keyStep(hover, e.key, e.shiftKey, data.length);
    if (next == null) return;
    hover = next;
    e.preventDefault();
  }

  const fmtDay = (t: number) => new Date(t).toLocaleDateString(undefined, { year: 'numeric', month: 'short', day: 'numeric', timeZone: 'UTC' });
  const releasedT = $derived(released ? new Date(released).getTime() : null);
</script>

<figure class="chart" bind:clientWidth={boxWidth}>
  <figcaption class="chart__head">
    <span class="chart__title">{title}</span>
    {#if ranges.length > 1}
      <div class="chart__ranges" role="group" aria-label="Time range">
        {#each ranges as r (r.id)}
          <button class:on={range === r.id} aria-pressed={range === r.id} onclick={() => pickRange(r.id)}>{r.label}</button>
        {/each}
      </div>
    {/if}
  </figcaption>
  {#if scale}
    <!-- The chart is focusable so arrow keys can read prices day by day. -->
    <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
    <svg
      viewBox="0 0 {W} {H}"
      role="img"
      aria-label="{title}: daily price from {fmtDay(scale.t0)} to {fmtDay(scale.t1)}. Use arrow keys to read prices."
      tabindex="0"
      onkeydown={onKey}
      onblur={() => (hover = null)}
    >
      {#each scale.ticks as v (v)}
        <line class="grid" x1={M.left} x2={W - M.right} y1={scale.y(v)} y2={scale.y(v)} />
        <text class="axis" x={M.left - 6} y={scale.y(v)} text-anchor="end" dominant-baseline="middle">{scale.tickLabel(v)}</text>
      {/each}
      {#each scale.xticks as tk (tk.t)}
        <text class="axis" x={scale.x(tk.t)} y={H - 6} text-anchor="middle">{tk.label}</text>
      {/each}

      {#if releasedT != null && releasedT >= scale.t0 && releasedT <= scale.t1}
        <!-- Prices before release are preorders: shaded, and not used for the low. -->
        {#if releasedT > scale.t0}
          <rect class="preorder" x={M.left} y={M.top} width={scale.x(releasedT) - M.left} height={ih} />
          <text class="marker__label" x={M.left + 4} y={M.top + 10}>preorder</text>
        {/if}
        <line class="marker" x1={scale.x(releasedT)} x2={scale.x(releasedT)} y1={M.top} y2={H - M.bottom} />
        <text class="marker__label" x={scale.x(releasedT) + 4} y={M.top + 10}>release</text>
      {/if}
      {#if low != null && low >= scale.lo && low <= scale.hi}
        <line class="low" x1={M.left} x2={W - M.right} y1={scale.y(low)} y2={scale.y(low)} />
        <text class="marker__label" x={W - M.right} y={scale.y(low) - 4} text-anchor="end">{lowLabel} {money(low)}</text>
      {/if}

      <path class="line" d={scale.path} />

      {#if hover != null}
        {@const p = data[hover]}
        <line class="crosshair" x1={scale.x(p.t)} x2={scale.x(p.t)} y1={M.top} y2={H - M.bottom} />
        <circle class="dot" cx={scale.x(p.t)} cy={scale.y(p.v)} r="4" />
      {/if}

      <!-- Hit area bigger than the line: the whole plot. -->
      <rect
        class="hit" x={M.left} y={M.top} width={iw} height={ih}
        role="presentation"
        onpointermove={onMove}
        onpointerleave={() => (hover = null)}
      />
    </svg>
    {#if hover != null}
      {@const p = data[hover]}
      {@const at = scale.x(p.t) / W}
      <!-- Near an edge the tooltip aligns to it instead of centering, so it never sticks out of the chart. -->
      <div class="tip" class:tip--left={at < 0.15} class:tip--right={at > 0.85} style:left="{at * 100}%">
        <span class="tip__day">{fmtDay(p.t)}</span>
        <strong>{money(p.v)}</strong>
        {#if perPackDivisor > 1}<span class="tip__sub">{money(p.v / perPackDivisor)} / pack</span>{/if}
      </div>
    {/if}
  {:else}
    <p class="chart__empty">Not enough price history yet.</p>
  {/if}
</figure>

<style>
  .chart { position: relative; margin: 0; overflow: hidden; }
  .chart__head { display: flex; justify-content: space-between; align-items: center; gap: 0.5rem; margin-bottom: 0.25rem; }
  .chart__title { font-size: 0.8rem; color: var(--color-text-muted); }
  .chart__ranges { display: inline-flex; border: 1px solid var(--color-border); border-radius: var(--radius); overflow: hidden; }
  .chart__ranges button {
    background: none; border: none; color: var(--color-text-muted); font: inherit; font-size: 0.75rem;
    padding: 0.15rem 0.55rem; cursor: pointer;
  }
  .chart__ranges button + button { border-left: 1px solid var(--color-border); }
  .chart__ranges button.on { background: var(--color-surface); color: var(--color-text); font-weight: 600; }
  .chart__empty { font-size: 0.85rem; color: var(--color-text-muted); }
  svg { display: block; width: 100%; height: auto; outline: none; }
  svg:focus-visible { outline: 2px solid var(--color-accent); outline-offset: 2px; border-radius: var(--radius); }
  .grid { stroke: var(--color-border); stroke-width: 1; }
  .axis { fill: var(--color-text-muted); font-size: 11px; font-variant-numeric: tabular-nums; }
  .line { fill: none; stroke: var(--chart-line); stroke-width: 2; stroke-linejoin: round; stroke-linecap: round; }
  .low { stroke: var(--color-text-muted); stroke-width: 1; stroke-dasharray: 4 3; }
  .marker { stroke: var(--color-text-muted); stroke-width: 1; stroke-dasharray: 2 3; }
  .preorder { fill: var(--color-text-muted); opacity: 0.07; }
  .marker__label { fill: var(--color-text-muted); font-size: 10px; }
  .crosshair { stroke: var(--color-text); stroke-width: 1; opacity: 0.5; }
  .dot { fill: var(--chart-line); stroke: var(--color-surface); stroke-width: 2; }
  .hit { fill: transparent; cursor: crosshair; }
  .tip {
    position: absolute;
    top: 1.5rem;
    transform: translateX(-50%);
    pointer-events: none;
    background: var(--color-bg);
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    padding: 0.3rem 0.5rem;
    font-size: 0.78rem;
    display: flex;
    flex-direction: column;
    align-items: center;
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
  }
  .tip--left { transform: translateX(-0.5rem); }
  .tip--right { transform: translateX(calc(-100% + 0.5rem)); }
  .tip__day, .tip__sub { color: var(--color-text-muted); font-size: 0.72rem; }
</style>
