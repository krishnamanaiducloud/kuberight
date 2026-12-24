import { resolve } from 'node:path'
import { defineConfig, devices } from '@playwright/test'

const baseURL = process.env.KUBERIGHT_E2E_BASE_URL
if (!baseURL) throw new Error('KUBERIGHT_E2E_BASE_URL is required for live browser tests')
const evidenceRoot = process.env.KUBERIGHT_TEST_OUTPUT_DIR

export default defineConfig({
  testDir: './e2e-live',
  fullyParallel: false,
  forbidOnly: true,
  retries: process.env.CI ? 2 : 0,
  workers: 1,
  reporter: [
    ['list'],
    ['html', { outputFolder: evidenceRoot ? resolve(evidenceRoot, 'html-report') : 'playwright-live-report', open: 'never' }],
  ],
  outputDir: evidenceRoot ? resolve(evidenceRoot, 'test-results') : 'test-results-live',
  use: {
    baseURL,
    screenshot: 'only-on-failure',
    trace: 'retain-on-failure',
    video: 'retain-on-failure',
  },
  projects: [
    { name: 'live-chromium', use: { ...devices['Desktop Chrome'] } },
    { name: 'live-mobile-chromium', use: { ...devices['Pixel 7'] } },
  ],
})
