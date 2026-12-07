// TCGplayer sales history collector: run in the browser console on any
// tcgplayer.com page. For each product it opens the product page in a
// full-screen frame, reads every bar of the Market Price History chart (3M,
// plus 1Y or 6M) from its tooltips, and the page's sales snapshot, current
// listings and sellers. Progress is kept in localStorage, so a stopped run
// resumes where it left off; at the end it downloads two CSVs:
//   tcgplayer_bars_<BATCH>.csv     one row per bar
//   tcgplayer_summary_<BATCH>.csv  one row per product and view, with page_title
// File them under data/tcgplayer/<date>/ (git-ignored) with the batch's product
// list. To download what's collected so far: tcgDownload<BATCH>() in the console.
//
// For a new batch, change BATCH and PRODUCT_IDS only (TCGplayer product ids,
// taken from MTGJSON's sealed products: see data/tcgplayer/batch*_products.csv).
(async function tcgplayerHistory() {
  const BATCH = 4;
  const PRODUCT_IDS = [
    '202302', '208279', '220414', '221319', '233249', '236354', '244384', '246467',
    '257560', '267023', '275412', '275404', '449559', '451869', '484912', '484927',
    '516622', '529968', '563752', '562122', '604253', '621110', '648650', '675558',
    '675606', '692960', '692980', '723263',
  ];
  const STORE_KEY = `tcgHistory_${BATCH}`;
  const BARS_FILE = `tcgplayer_bars_${BATCH}.csv`;
  const SUMMARY_FILE = `tcgplayer_summary_${BATCH}.csv`;
  const DELAY_BETWEEN_PRODUCTS_MS = 5000;
  const PAGE_LOAD_TIMEOUT_MS = 30000;
  const VIEW_SWITCH_MS = 2500;
  const BACKOFF_MS = [30000, 60000, 120000, 300000];
  const MAX_FAILED_IN_A_ROW = 2;
  const BLOCK_PATTERN = /captcha|access denied|too many requests|rate limit|unusual traffic|verify you are human|are you a robot|request blocked|pardon our interruption/i;
  const MONTHS = { Jan: 0, Feb: 1, Mar: 2, Apr: 3, May: 4, Jun: 5, Jul: 6, Aug: 7, Sep: 8, Oct: 9, Nov: 10, Dec: 11 };
  const SWEEP_PASSES = [{ step: 2, pauseMs: 8 }, { step: 1, pauseMs: 20 }, { step: 1, pauseMs: 40 }];
  const BAR_SIZE_NAMES = { 1: 'daily', 3: '3-day', 7: 'weekly' };

  const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
  const today = new Date(new Date().setHours(0, 0, 0, 0));

  function failure(message, { retryable = true, blocked = false } = {}) {
    return Object.assign(new Error(message), { retryable, blocked });
  }

  function addDays(date, days) {
    return new Date(date.getFullYear(), date.getMonth(), date.getDate() + days);
  }

  function isoDate(date) {
    const pad = (n) => String(n).padStart(2, '0');
    return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
  }

  function labelToDate(label) {
    const match = label.trim().match(/^([A-Z][a-z]{2}) (\d{1,2})$/);
    if (!match) return null;
    const date = new Date(today.getFullYear(), MONTHS[match[1]], Number(match[2]));
    return date > today ? new Date(date.getFullYear() - 1, date.getMonth(), date.getDate()) : date;
  }

  function stripMoney(text) {
    return text.replace(/[$,]/g, '');
  }

  function createRunner() {
    const frame = document.createElement('iframe');
    Object.assign(frame.style, { position: 'fixed', inset: '0', width: '100vw', height: '100vh', border: '0', zIndex: '2147483646', background: '#fff' });
    const shield = document.createElement('div');
    Object.assign(shield.style, { position: 'fixed', inset: '0', zIndex: '2147483647' });
    const bar = document.createElement('div');
    Object.assign(bar.style, { position: 'absolute', top: '0', left: '0', right: '0', display: 'flex', gap: '12px', alignItems: 'center', padding: '8px 12px', background: '#111', color: '#fff', font: '14px system-ui, sans-serif', pointerEvents: 'auto' });
    const text = document.createElement('span');
    const stopButton = document.createElement('button');
    stopButton.textContent = 'Stop and download';
    bar.append(text, stopButton);
    shield.append(bar);
    document.body.append(frame, shield);
    const runner = {
      frame,
      stopRequested: false,
      setStatus(message) { text.textContent = message; console.log(message); },
      allowPageClicks(allowed) { shield.style.pointerEvents = allowed ? 'none' : 'auto'; },
      remove() { frame.remove(); shield.remove(); },
    };
    stopButton.onclick = () => { runner.stopRequested = true; runner.setStatus('Stopping after the current product…'); };
    return runner;
  }

  async function pause(ms, runner) {
    const end = Date.now() + ms;
    while (Date.now() < end && !runner.stopRequested) await sleep(Math.min(500, end - Date.now()));
  }

  function pageOf(frame) {
    try {
      const doc = frame.contentDocument;
      return doc ? { doc, win: frame.contentWindow } : null;
    } catch {
      return null;
    }
  }

  function looksBlocked(page) {
    if (!page) return true;
    return BLOCK_PATTERN.test(`${page.doc.title} ${(page.doc.body?.innerText ?? '').slice(0, 3000)}`);
  }

  function chartContainer(page) {
    return page.doc.querySelector('[data-testid="History__Line"]');
  }

  function chartCanvas(page) {
    return chartContainer(page)?.querySelector('canvas');
  }

  function chartReady(page) {
    const canvas = chartCanvas(page);
    return canvas && canvas.getBoundingClientRect().width > 100 && page.doc.querySelector('[data-testid="TimeFrameText"] button');
  }

  async function waitForChart(frame, id) {
    const deadline = Date.now() + PAGE_LOAD_TIMEOUT_MS;
    while (Date.now() < deadline) {
      const page = pageOf(frame);
      // A slow response leaves the frame on about:blank for a while: still loading, not a redirect.
      const loading = !page || page.doc.readyState === 'loading' || page.win.location.href === 'about:blank';
      if (!loading) {
        if (!page.win.location.pathname.includes(`/product/${id}`)) throw failure(`Redirected to ${page.win.location.pathname}`, { retryable: false });
        if (chartReady(page)) {
          page.doc.querySelector('[data-testid="History"]').scrollIntoView({ block: 'center' });
          await sleep(1500);
          return page;
        }
      }
      if (page && page.doc.readyState === 'complete' && looksBlocked(page)) throw failure('Captcha or block page', { blocked: true });
      await sleep(250);
    }
    if (looksBlocked(pageOf(frame))) throw failure('Captcha or block page', { blocked: true });
    throw failure('Price chart did not appear');
  }

  async function openProduct(runner, id) {
    runner.frame.src = 'about:blank';
    await sleep(100);
    runner.frame.src = `https://www.tcgplayer.com/product/${id}`;
    await sleep(500);
    return waitForChart(runner.frame, id);
  }

  async function selectView(page, view) {
    const buttons = [...page.doc.querySelectorAll('[data-testid="TimeFrameText"] button')];
    const button = buttons.find((b) => b.textContent.trim() === view);
    if (!button) throw failure(`No ${view} button on the page`);
    chartCanvas(page).dispatchEvent(new page.win.MouseEvent('mouseout', { bubbles: true }));
    button.click();
    await sleep(VIEW_SWITCH_MS);
  }

  function readVisibleTooltip(page, found) {
    const tooltip = chartContainer(page).querySelector('.tooltip');
    if (!tooltip || tooltip.style.opacity === '0') return;
    const text = tooltip.innerText.trim();
    const title = text.split('\n')[0].trim();
    if (/^[A-Z][a-z]{2} \d/.test(title) && !found.has(title)) found.set(title, text);
  }

  async function hoverAcrossChart(page, found, { step, pauseMs }) {
    const canvas = chartCanvas(page);
    const nextFrame = () => new Promise((resolve) => page.win.requestAnimationFrame(resolve));
    const offsets = [];
    for (let x = 1; x < canvas.getBoundingClientRect().width - 1; x += step) offsets.push(x);
    for (const sweep of [offsets, [...offsets].reverse()]) {
      for (const x of sweep) {
        const box = canvas.getBoundingClientRect();
        canvas.dispatchEvent(new page.win.MouseEvent('mousemove', { clientX: box.left + x, clientY: box.top + box.height * 0.6, bubbles: true }));
        await sleep(pauseMs);
        await nextFrame();
        readVisibleTooltip(page, found);
      }
    }
    canvas.dispatchEvent(new page.win.MouseEvent('mouseout', { bubbles: true }));
  }

  function parseTooltip(text) {
    const [title, ...lines] = text.split('\n').map((line) => line.trim()).filter(Boolean);
    const [startLabel, endLabel] = title.split(' - ');
    const start = labelToDate(startLabel);
    let end = endLabel ? labelToDate(endLabel) : start;
    if (end < start) end = new Date(end.getFullYear() + 1, end.getMonth(), end.getDate());
    const bar = { start, days: Math.round((end - start) / 864e5) + 1, price: '', sold: '', low: '', high: '' };
    for (const line of lines) {
      let match;
      if ((match = line.match(/^\$([\d,.]+)$/))) bar.price = stripMoney(match[1]);
      else if ((match = line.match(/^([\d,]+) items? sold$/))) bar.sold = stripMoney(match[1]);
      else if ((match = line.match(/^\$([\d,.]+) - \$([\d,.]+)$/))) [bar.low, bar.high] = [stripMoney(match[1]), stripMoney(match[2])];
    }
    return bar;
  }

  function orderedWithoutOverlaps(bars) {
    const sorted = [...bars].sort((a, b) => a.start - b.start || b.days - a.days);
    const kept = [];
    for (const bar of sorted) {
      const previous = kept[kept.length - 1];
      if (!previous || bar.start >= addDays(previous.start, previous.days)) kept.push(bar);
    }
    return kept;
  }

  function countGaps(bars) {
    let gaps = 0;
    for (let i = 1; i < bars.length; i++) {
      if (isoDate(addDays(bars[i - 1].start, bars[i - 1].days)) !== isoDate(bars[i].start)) gaps++;
    }
    return gaps;
  }

  function isEmpty(bar) {
    return Number(bar.price) === 0 && bar.sold === '';
  }

  function barSizeName(bars) {
    const counts = {};
    bars.forEach((bar) => { counts[bar.days] = (counts[bar.days] || 0) + 1; });
    const commonest = Object.keys(counts).sort((a, b) => counts[b] - counts[a])[0];
    return BAR_SIZE_NAMES[commonest] || `${commonest}-day`;
  }

  function readText(page, pattern) {
    return stripMoney(page.doc.body.innerText.match(pattern)?.[1] ?? '');
  }

  function readSnapshot(page) {
    return {
      label: readText(page, /([\w ]+?) Snapshot/),
      low: readText(page, /Low Sale Price:\s*\$?([\d,.]+)/),
      high: readText(page, /High Sale Price:\s*\$?([\d,.]+)/),
      totalSold: readText(page, /Total Sold:\s*([\d,]+)/),
      avgDailySold: readText(page, /Avg\.? Daily Sold:\s*([\d,.]+)/),
    };
  }

  function readPricePoints(page) {
    return {
      marketPrice: readText(page, /Market Price\s+\$([\d,.]+)/),
      mostRecentSale: readText(page, /Most Recent Sale\s+\$([\d,.]+)/),
      volatility: readText(page, /(Low|Med|Medium|High) Volatility/),
      listedMedian: readText(page, /Listed Median:\s*\$([\d,.]+)/),
      currentQuantity: readText(page, /Current Quantity:\s*([\d,]+)/),
      currentSellers: readText(page, /Current Sellers:\s*([\d,]+)/),
    };
  }

  function readListingCount(page) {
    const leafTexts = [...page.doc.querySelectorAll('body *')]
      .filter((el) => el.children.length === 0)
      .map((el) => el.textContent.trim());
    return (leafTexts.find((text) => /^[\d,]+ Listings$/.test(text)) ?? '').replace(/\D/g, '');
  }

  function readTitle(page) {
    return (page.doc.querySelector('h1')?.textContent ?? '').replace(/\s+/g, ' ').trim();
  }

  async function sweepView(page, view, showStep) {
    showStep(`reading ${view}`);
    await selectView(page, view);
    const found = new Map();
    let bars = [];
    for (const pass of SWEEP_PASSES) {
      await hoverAcrossChart(page, found, pass);
      bars = orderedWithoutOverlaps([...found.values()].map(parseTooltip));
      if (countGaps(bars) === 0) break;
    }
    if (bars.length === 0) throw failure(`No tooltips read in ${view}`);
    return { view, bars, gaps: countGaps(bars), snapshot: readSnapshot(page) };
  }

  function firstSaleStart(sweep) {
    return sweep.bars.find((bar) => !isEmpty(bar))?.start ?? null;
  }

  async function chooseViews(page, showStep) {
    const threeMonth = await sweepView(page, '3M', showStep);
    const oneYear = await sweepView(page, '1Y', showStep);
    const firstSale = firstSaleStart(oneYear);
    if (!firstSale || !isEmpty(oneYear.bars[0])) return [threeMonth, oneYear];
    if (threeMonth.bars[0].start <= firstSale) return [threeMonth];
    const sixMonth = await sweepView(page, '6M', showStep);
    return sixMonth.bars[0].start <= firstSale ? [threeMonth, sixMonth] : [threeMonth, oneYear];
  }

  function toStoredView(sweep) {
    const firstSaleIndex = sweep.bars.findIndex((bar) => !isEmpty(bar));
    const bars = firstSaleIndex < 0 ? [] : sweep.bars.slice(firstSaleIndex);
    return {
      view: sweep.view,
      barSize: barSizeName(sweep.bars),
      gaps: sweep.gaps,
      snapshot: sweep.snapshot,
      bars: bars.map((bar) => ({ date: isoDate(bar.start), price: bar.price, sold: bar.sold, low: bar.low, high: bar.high })),
    };
  }

  async function collectProduct(runner, id, label) {
    const showStep = (step) => runner.setStatus(`${label}: ${step}`);
    showStep('loading');
    const page = await openProduct(runner, id);
    const title = readTitle(page);
    const views = await chooseViews(page, (step) => showStep(`${title}, ${step}`));
    return {
      id,
      title,
      collectedAt: new Date().toISOString(),
      listings: readListingCount(page),
      pricePoints: readPricePoints(page),
      views: views.map(toStoredView),
    };
  }

  async function collectWithBackoff(runner, id, label) {
    for (let attempt = 0; ; attempt++) {
      try {
        runner.allowPageClicks(false);
        return await collectProduct(runner, id, label);
      } catch (error) {
        if (error.retryable === false || attempt >= BACKOFF_MS.length || runner.stopRequested) throw error;
        const waitMs = BACKOFF_MS[attempt];
        runner.allowPageClicks(Boolean(error.blocked));
        const hint = error.blocked ? ' Solve the captcha in the page if one is showing.' : '';
        runner.setStatus(`${label}: ${error.message}. Backing off ${waitMs / 1000}s (retry ${attempt + 1}/${BACKOFF_MS.length}).${hint}`);
        await pause(waitMs, runner);
      }
    }
  }

  function loadStore() {
    try { return JSON.parse(localStorage.getItem(STORE_KEY)) || {}; } catch { return {}; }
  }

  function saveStore(store) {
    localStorage.setItem(STORE_KEY, JSON.stringify(store));
  }

  function csvRow(values) {
    return values.map((value) => {
      const text = String(value ?? '');
      return /[",\n]/.test(text) ? `"${text.replace(/"/g, '""')}"` : text;
    }).join(',');
  }

  function collectedProducts(store) {
    return PRODUCT_IDS.map((id) => store[id]).filter(Boolean);
  }

  function barsCsv(store) {
    const rows = [csvRow(['tcgplayer_id', 'view', 'bar_date', 'market_price', 'items_sold', 'low', 'high', 'listings_now'])];
    for (const product of collectedProducts(store)) {
      for (const view of product.views) {
        for (const bar of view.bars) {
          rows.push(csvRow([product.id, view.view, bar.date, bar.price, bar.sold, bar.low, bar.high, product.listings]));
        }
      }
    }
    return rows.join('\n');
  }

  function summaryCsv(store) {
    const rows = [csvRow(['tcgplayer_id', 'view', 'bar_size', 'bar_count', 'unfilled_gaps', 'snapshot', 'snapshot_low', 'snapshot_high',
      'snapshot_total_sold', 'snapshot_avg_daily_sold', 'market_price', 'most_recent_sale', 'volatility', 'listed_median',
      'current_quantity', 'current_sellers', 'listings_now', 'collected_at', 'page_title'])];
    for (const product of collectedProducts(store)) {
      const p = product.pricePoints;
      for (const view of product.views) {
        const s = view.snapshot;
        rows.push(csvRow([product.id, view.view, view.barSize, view.bars.length, view.gaps, s.label, s.low, s.high, s.totalSold, s.avgDailySold,
          p.marketPrice, p.mostRecentSale, p.volatility, p.listedMedian, p.currentQuantity, p.currentSellers, product.listings,
          product.collectedAt, product.title]));
      }
    }
    return rows.join('\n');
  }

  async function downloadCsv(name, text) {
    const link = document.createElement('a');
    link.href = URL.createObjectURL(new Blob([text + '\n'], { type: 'text/csv' }));
    link.download = name;
    link.click();
    await sleep(1000);
  }

  async function downloadAll(store) {
    await downloadCsv(BARS_FILE, barsCsv(store));
    await downloadCsv(SUMMARY_FILE, summaryCsv(store));
    console.log(`Downloaded ${BARS_FILE} and ${SUMMARY_FILE}.`);
  }

  function report(product) {
    console.table(product.views.map((v) => ({ id: product.id, title: product.title, view: v.view, barSize: v.barSize, bars: v.bars.length, gaps: v.gaps })));
  }

  window[`tcgDownload${BATCH}`] = () => downloadAll(loadStore());
  const runner = createRunner();
  const store = loadStore();
  const todo = PRODUCT_IDS.filter((id) => !store[id]);
  const skipped = [];
  let failedInARow = 0;
  for (const [index, id] of todo.entries()) {
    if (runner.stopRequested) break;
    const label = `${PRODUCT_IDS.length - todo.length + index + 1}/${PRODUCT_IDS.length} (${id})`;
    try {
      store[id] = await collectWithBackoff(runner, id, label);
      saveStore(store);
      report(store[id]);
      failedInARow = 0;
    } catch (error) {
      skipped.push(`${id}: ${error.message}`);
      console.error(`${label} skipped: ${error.message}`);
      if (++failedInARow >= MAX_FAILED_IN_A_ROW) {
        console.error('Too many failures in a row. Stopping; run the script again later to resume.');
        break;
      }
    }
    await pause(DELAY_BETWEEN_PRODUCTS_MS, runner);
  }
  runner.remove();
  console.log(`${collectedProducts(store).length}/${PRODUCT_IDS.length} products collected.`);
  if (skipped.length) console.warn(`Skipped:\n${skipped.join('\n')}`);
  await downloadAll(store);
})();
