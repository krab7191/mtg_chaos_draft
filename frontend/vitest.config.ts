/// <reference types="vitest/config" />
import { getViteConfig } from 'astro/config';

export default getViteConfig({
  resolve: process.env.VITEST ? { conditions: ['browser'] } : undefined,
  test: {
    environment: 'jsdom',
    // Only the app's tests: not copies in a Stryker sandbox (.stryker-tmp) left by an interrupted run.
    include: ['src/**/*.test.ts'],
    setupFiles: ['src/tests/setup.ts'],
    coverage: {
      provider: 'v8',
      reporter: ['text', 'json-summary', 'html'],
      include: ['src/**/*.ts', 'src/**/*.astro', 'src/**/*.svelte'],
      exclude: ['src/**/*.d.ts'],
      thresholds: { lines: 95, functions: 95, branches: 87, statements: 95 },
    },
  },
});
