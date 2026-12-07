import { describe, it, expect } from 'vitest';
import { render, fireEvent, act } from '../../tests/svelte';
import Sparkline from './Sparkline.svelte';
import PriceChart from './PriceChart.svelte';
import { CHART_RANGE_KEY, chartRange } from '../../lib/chartRange.svelte';

describe('Sparkline', () => {
  it('draws a line, the low, and the latest point', () => {
    const { container } = render(Sparkline, { props: { values: [10, 8, 6, 7] } });
    expect(container.querySelector('.spark__line')?.getAttribute('d')).toMatch(/^M.*L.*L.*L/);
    expect(container.querySelector('.spark__low')).not.toBeNull();
    expect(container.querySelector('.spark__end')).not.toBeNull();
  });

  it('handles flat and too-short series', () => {
    const flat = render(Sparkline, { props: { values: [5, 5, 5] } });
    expect(flat.container.querySelector('.spark__line')).not.toBeNull();
    const short = render(Sparkline, { props: { values: [5] } });
    expect(short.container.textContent).toContain('no history yet');
  });
});

const day = (i: number) => new Date(Date.UTC(2024, 0, 1 + i)).toISOString().slice(0, 10);
const points = (n: number, f: (i: number) => number) => Array.from({ length: n }, (_, i) => ({ day: day(i), price: f(i) }));

describe('PriceChart', () => {
  function svgRect(container: HTMLElement) {
    const svg = container.querySelector('svg')!;
    svg.getBoundingClientRect = () => ({ left: 0, top: 0, width: 720, height: 220, right: 720, bottom: 220, x: 0, y: 0, toJSON: () => ({}) });
    return svg;
  }

  it('shows axes, the release marker, the low line, and a tooltip on hover', async () => {
    const { container } = render(PriceChart, {
      props: { points: points(800, i => 10 - i / 200), released: day(100), low: 6.5, perPackDivisor: 36, title: 'Box price' },
    });
    expect(container.querySelector('.chart__title')?.textContent).toBe('Box price');
    // Opens on the past year: release (day 100 of 800) is out of view until "All".
    expect(container.textContent).not.toContain('release');
    await act(() => fireEvent.click(Array.from(container.querySelectorAll('.chart__ranges button')).find(b => b.textContent === 'All')!));
    expect(container.querySelectorAll('text.axis').length).toBeGreaterThan(3);
    expect(container.textContent).toContain('release');
    // Before release is shaded as preorder; ~2 years of data gets quarterly labels.
    expect(container.querySelector('rect.preorder')).not.toBeNull();
    expect(container.textContent).toContain('preorder');
    const labels = Array.from(container.querySelectorAll('text.axis')).map(t => t.textContent ?? '').filter(t => !t.startsWith('$'));
    expect(labels.length).toBeGreaterThanOrEqual(6);
    expect(container.textContent).toContain('low $6.50');

    svgRect(container);
    await act(() => fireEvent.pointerMove(container.querySelector('.hit')!, { clientX: 400, clientY: 100 }));
    const tip = container.querySelector('.tip')!;
    expect(tip.textContent).toMatch(/\$\d+\.\d\d/);
    expect(tip.textContent).toContain('/ pack');
    await act(() => fireEvent.pointerLeave(container.querySelector('.hit')!));
    expect(container.querySelector('.tip')).toBeNull();
  });

  it('reads prices with the arrow keys', async () => {
    const { container } = render(PriceChart, { props: { points: points(60, i => 5 + i / 10), title: 'Pack' } });
    const svg = container.querySelector('svg')!;
    await act(() => fireEvent.keyDown(svg, { key: 'ArrowLeft' }));
    expect(container.querySelector('.tip')?.textContent).toContain('$10.80'); // last-but-one day
    await act(() => fireEvent.keyDown(svg, { key: 'ArrowRight', shiftKey: true }));
    expect(container.querySelector('.tip')?.textContent).toContain('$10.90');
    await act(() => fireEvent.keyDown(svg, { key: 'Enter' }));
    await act(() => fireEvent.blur(svg));
    expect(container.querySelector('.tip')).toBeNull();
  });

  it('uses year labels for long histories', async () => {
    const long = render(PriceChart, { props: { points: points(1500, () => 4), title: 'Pack' } });
    await act(() => fireEvent.click(Array.from(long.container.querySelectorAll('.chart__ranges button')).find(b => b.textContent === 'All')!));
    const labels = Array.from(long.container.querySelectorAll('text.axis')).map(t => t.textContent ?? '').filter(t => !t.startsWith('$'));
    expect(labels).toEqual(['2024', '2025', '2026', '2027', '2028']); // Jan 2024 → Feb 2028
  });

  it('uses month labels for short histories and copes with too little data', () => {
    const short = render(PriceChart, { props: { points: points(120, () => 4), title: 'Pack' } });
    expect(Array.from(short.container.querySelectorAll('text.axis')).some(t => /[A-Za-z]/.test(t.textContent ?? ''))).toBe(true);
    const none = render(PriceChart, { props: { points: points(1, () => 4), title: 'Pack' } });
    expect(none.container.textContent).toContain('Not enough price history');
  });

  it('picks sensible price ticks for a flat line and for a wide range', () => {
    const flat = render(PriceChart, { props: { points: points(30, () => 120), title: 'Flat' } });
    const flatTicks = Array.from(flat.container.querySelectorAll('text.axis')).map(t => t.textContent);
    expect(flatTicks.some(t => t?.startsWith('$1'))).toBe(true);

    const wide = render(PriceChart, { props: { points: points(30, i => 20 + i * 40), title: 'Wide' } });
    const wideTicks = Array.from(wide.container.querySelectorAll('text.axis')).map(t => t.textContent ?? '').filter(t => t.startsWith('$'));
    expect(wideTicks.length).toBeGreaterThanOrEqual(3);
    expect(wideTicks.every(t => /^\$\d+$/.test(t))).toBe(true); // whole dollars above $10
  });

  it('defaults to the past year with quarterly labels, and offers only useful ranges', async () => {
    const twoYears = render(PriceChart, { props: { points: points(730, i => 10 + (i % 50) / 10), low: 3, title: 'Box' } });
    const buttons = () => Array.from(twoYears.container.querySelectorAll('.chart__ranges button')).map(b => b.textContent);
    expect(buttons()).toEqual(['3M', '6M', '1Y', 'All']); // 2 years of data: 3Y would equal All
    expect(twoYears.container.querySelector('.chart__ranges .on')?.textContent).toBe('1Y');
    const labels = () => Array.from(twoYears.container.querySelectorAll('text.axis')).map(t => t.textContent ?? '').filter(t => !t.startsWith('$'));
    expect(labels().length).toBeGreaterThanOrEqual(3);
    expect(labels().length).toBeLessThanOrEqual(5); // quarters in a year
    // A low far outside the visible prices isn't drawn off-chart.
    expect(twoYears.container.textContent).not.toContain('low $3.00');

    await act(() => fireEvent.click(Array.from(twoYears.container.querySelectorAll('.chart__ranges button')).find(b => b.textContent === 'All')!));
    expect(twoYears.container.querySelector('.chart__ranges .on')?.textContent).toBe('All');
    expect(labels().length).toBeGreaterThan(5);
    // Short ranges zoom in: 3 months gets monthly labels.
    await act(() => fireEvent.click(Array.from(twoYears.container.querySelectorAll('.chart__ranges button')).find(b => b.textContent === '3M')!));
    expect(labels().length).toBeGreaterThanOrEqual(2);
    expect(labels().length).toBeLessThanOrEqual(4);

    // Under a year: opens on everything (with nothing picked yet), with 3M and 6M to zoom in.
    chartRange.picked = null;
    const young = render(PriceChart, { props: { points: points(200, () => 4), title: 'New' } });
    expect(Array.from(young.container.querySelectorAll('.chart__ranges button')).map(b => b.textContent)).toEqual(['3M', '6M', 'All']);
    expect(young.container.querySelector('.chart__ranges .on')?.textContent).toBe('All');
    // Under 3 months: nothing to choose.
    const brandNew = render(PriceChart, { props: { points: points(60, () => 4), title: 'Brand new' } });
    expect(brandNew.container.querySelector('.chart__ranges')).toBeNull();
  });

  it('keeps the tooltip inside the chart at either edge', async () => {
    const { container } = render(PriceChart, { props: { points: points(60, i => 5 + i / 10), title: 'Pack' } });
    const svg = container.querySelector('svg')!;
    await act(() => fireEvent.keyDown(svg, { key: 'ArrowLeft' })); // last-but-one day: right edge
    expect(container.querySelector('.tip')?.classList.contains('tip--right')).toBe(true);
    for (let i = 0; i < 60; i++) await act(() => fireEvent.keyDown(svg, { key: 'ArrowLeft' }));
    expect(container.querySelector('.tip')?.classList.contains('tip--left')).toBe(true);
  });
});

describe('Sparkline, exactly', () => {
  it('fits the line into the box with a 3px margin, ending on the last value', () => {
    const { container } = render(Sparkline, { props: { values: [10, 6, 8], width: 46, height: 23 } });
    // x: 3, 23, 43; y: 3 at the high, 20 at the low.
    expect(container.querySelector('.spark__line')?.getAttribute('d')).toBe('M3.0,3.0L23.0,20.0L43.0,11.5');
    const low = container.querySelector('.spark__low')!;
    expect([low.getAttribute('x1'), low.getAttribute('x2'), low.getAttribute('y1')]).toEqual(['3', '43', '20']);
    const end = container.querySelector('.spark__end')!;
    expect([end.getAttribute('cx'), end.getAttribute('cy')]).toEqual(['43', '11.5']);
    const svg = container.querySelector('svg')!;
    expect([svg.getAttribute('width'), svg.getAttribute('viewBox')]).toEqual(['46', '0 0 46 23']);
  });

  it('draws a flat series across the middle, at the default size', () => {
    const { container } = render(Sparkline, { props: { values: [5, 5] } });
    expect(container.querySelector('.spark__line')?.getAttribute('d')).toBe('M3.0,14.0L93.0,14.0');
    expect(container.querySelector('svg')?.getAttribute('height')).toBe('28');
    expect(render(Sparkline, { props: { values: [0, 0] } }).container.querySelector('.spark__line')?.getAttribute('d'))
      .toBe('M3.0,14.0L93.0,14.0');
  });

  it("keeps a small move small, fills the height with a big one, and says the range", () => {
    // $100 → $102 is 2%: the height spans 25% of the price, so it barely rises.
    const small = render(Sparkline, { props: { values: [100, 102] } }).container;
    expect(small.querySelector('.spark__line')?.getAttribute('d')).toBe('M3.0,14.9L93.0,13.1');
    expect(small.querySelector('title')?.textContent).toBe('$100.00 to $102.00');
    // $10 → $20 doubles: bottom to top.
    const big = render(Sparkline, { props: { values: [10, 20] } }).container;
    expect(big.querySelector('.spark__line')?.getAttribute('d')).toBe('M3.0,25.0L93.0,3.0');
  });
});

describe('PriceChart, details', () => {
  const chart = (props: Record<string, unknown>) =>
    render(PriceChart, { props: { points: points(60, i => 5 + i / 10), title: 'Pack', ...props } });
  const pressed = (c: HTMLElement) => Array.from(c.querySelectorAll('.chart__ranges button')).map(b => [b.textContent, b.getAttribute('aria-pressed')]);

  it('names what it shows for screen readers', () => {
    const { container } = chart({});
    expect(container.querySelector('svg')?.getAttribute('aria-label'))
      .toBe('Pack: daily price from Jan 1, 2024 to Feb 29, 2024. Use arrow keys to read prices.');
  });

  it('marks release inside the chart only, and preorders only before it', () => {
    expect(chart({ released: day(-5) }).container.textContent).not.toContain('release'); // before the first day
    expect(chart({ released: day(70) }).container.textContent).not.toContain('release'); // after the last
    const first = chart({ released: day(0) }).container;
    expect([first.textContent?.includes('release'), first.querySelector('rect.preorder')]).toEqual([true, null]);
    const last = chart({ released: day(59) }).container;
    expect([last.textContent?.includes('release'), last.querySelector('rect.preorder') != null]).toEqual([true, true]);
  });

  it('draws the low line only when it is on the chart, with its own label', () => {
    expect(chart({ low: 50 }).container.querySelector('line.low')).toBeNull();
    expect(chart({ low: 0 }).container.querySelector('line.low')).toBeNull(); // the range starts above $0 here
    const usual = chart({ low: 6, lowLabel: 'usual' }).container;
    expect(usual.querySelector('line.low')).not.toBeNull();
    expect(usual.textContent).toContain('usual $6.00');
  });

  it('shows the per-pack price only for a box, and clears the crosshair on blur', async () => {
    const pack = chart({});
    const svg = pack.container.querySelector('svg')!;
    await act(() => fireEvent.keyDown(svg, { key: 'ArrowLeft' }));
    expect(pack.container.querySelector('.tip')?.textContent).not.toContain('/ pack');
    expect(pack.container.querySelector('circle.dot')).not.toBeNull();
    await act(() => fireEvent.blur(svg));
    expect([pack.container.querySelector('.tip'), pack.container.querySelector('circle.dot')]).toEqual([null, null]);
    const box = chart({ perPackDivisor: 36, points: points(60, () => 72) });
    await act(() => fireEvent.keyDown(box.container.querySelector('svg')!, { key: 'ArrowRight' }));
    expect(box.container.querySelector('.tip')?.textContent).toContain('$2.00 / pack');
  });

  it('takes the arrow keys only', async () => {
    const svg = chart({}).container.querySelector('svg')!;
    expect(await fireEvent.keyDown(svg, { key: 'ArrowLeft' })).toBe(false); // handled: no page scroll
    expect(await fireEvent.keyDown(svg, { key: 'Tab' })).toBe(true);
  });

  it('marks the range shown, and switching it clears the crosshair', async () => {
    const { container } = render(PriceChart, { props: { points: points(400, i => 5 + i / 100), title: 'Pack' } });
    expect(pressed(container)).toEqual([['3M', 'false'], ['6M', 'false'], ['1Y', 'true'], ['All', 'false']]);
    await act(() => fireEvent.keyDown(container.querySelector('svg')!, { key: 'ArrowLeft' }));
    await act(() => fireEvent.click(Array.from(container.querySelectorAll('.chart__ranges button')).find(b => b.textContent === '3M')!));
    expect(pressed(container)).toEqual([['3M', 'true'], ['6M', 'false'], ['1Y', 'false'], ['All', 'false']]);
    expect(container.querySelector('.tip')).toBeNull();
  });

  it('offers no range buttons for a short history', () => {
    expect(chart({}).container.querySelector('.chart__ranges')).toBeNull();
  });
});

describe('PriceChart range', () => {
  const on = (c: HTMLElement) => c.querySelector('.chart__ranges button.on')?.textContent;
  const pick = (c: HTMLElement, label: string) =>
    act(() => fireEvent.click(Array.from(c.querySelectorAll('.chart__ranges button')).find(b => b.textContent === label)!));

  it('keeps the range picked on one chart for every chart, opened now or later, and remembers it', async () => {
    const a = render(PriceChart, { props: { points: points(800, i => 10 + i / 100), title: 'A' } });
    const b = render(PriceChart, { props: { points: points(800, i => 20 - i / 100), title: 'B' } });
    expect([on(a.container), on(b.container)]).toEqual(['1Y', '1Y']);
    await pick(a.container, '3M');
    expect([on(a.container), on(b.container)]).toEqual(['3M', '3M']);
    expect(localStorage.getItem(CHART_RANGE_KEY)).toBe('3m');
    b.unmount();
    const c = render(PriceChart, { props: { points: points(1200, i => 5 + i / 50), title: 'C' } }); // opened after
    expect(on(c.container)).toBe('3M');
    await pick(c.container, '3Y');
    // A younger product has no 3Y: it shows everything.
    const young = render(PriceChart, { props: { points: points(400, i => 5 + i / 50), title: 'Young' } });
    expect(on(young.container)).toBe('All');
    expect([on(a.container), on(c.container)]).toEqual(['All', '3Y']); // A has only 800 days
  });
});
