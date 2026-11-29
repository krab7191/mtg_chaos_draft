// Mutation testing for the frontend (https://stryker-mutator.io). Run via
// `make mutation-frontend` / `npm run test:mutation`. Slow; not part of `make test`.
/** @type {import('@stryker-mutator/api/core').PartialStrykerOptions} */
export default {
  testRunner: 'vitest',
  vitest: { configFile: 'vitest.config.ts' },
  // .astro files can't be mutated; their logic is covered through the .ts/.svelte they use.
  mutate: [
    'src/**/*.ts',
    'src/**/*.svelte',
    '!src/**/*.test.ts',
    '!src/tests/**',
    '!src/**/*.d.ts',
    // Pure svelte-sonner config; Stryker's Svelte instrumenter can't parse its {{ }} props.
    '!src/components/Toast.svelte',
  ],
  reporters: ['clear-text', 'progress', 'html', 'json'],
  htmlReporter: { fileName: 'reports/mutation/index.html' },
  jsonReporter: { fileName: 'reports/mutation/mutation.json' },
  // break = regression floor: 93 after the 2026-11-24 survivor pass (93.80%). Raise it as survivors
  // get killed; never lower it.
  thresholds: { high: 85, low: 70, break: 93 },
  // Workers: MUTATION_WORKERS (CI runners have 4 cores), else 6.
  concurrency: Number(process.env.MUTATION_WORKERS) || 6,
  tempDirName: '.stryker-tmp',
  cleanTempDir: 'always',
};
