import { defineConfig } from '@playwright/test';

// The suite runs against an already deployed KFARM stack. Point it at a
// different address with KFARM_BASE_URL and, on machines without the default
// Playwright browser download, at a Chromium binary with KFARM_CHROMIUM.
export default defineConfig({
  testDir: './e2e',
  timeout: 45_000,
  expect: { timeout: 10_000 },
  fullyParallel: false,
  retries: 0,
  reporter: [['list']],
  use: {
    baseURL: process.env.KFARM_BASE_URL || 'https://localhost:9000',
    ignoreHTTPSErrors: true,
    headless: true,
    viewport: { width: 1440, height: 900 },
    launchOptions: { executablePath: process.env.KFARM_CHROMIUM || undefined },
    trace: 'retain-on-failure',
  },
});
