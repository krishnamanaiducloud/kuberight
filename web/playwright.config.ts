import { resolve } from 'node:path'
import { defineConfig, devices } from '@playwright/test'

const evidenceRoot = process.env.KUBERIGHT_TEST_OUTPUT_DIR
const serverCommand = process.env.KUBERIGHT_E2E_SERVER_COMMAND ?? (
  process.env.KUBERIGHT_E2E_SERVER === 'preview'
    ? 'npm run preview -- --host 127.0.0.1 --port 4173 --strictPort'
    : 'npm run dev -- --host 127.0.0.1 --port 4173 --strictPort'
)

export default defineConfig({
  testDir: './e2e',
  fullyParallel: true,
  forbidOnly: Boolean(process.env.CI),
  retries: process.env.CI ? 2 : 0,
  workers: process.env.CI ? 2 : undefined,
  reporter: [
    ['list'],
    ['html', { outputFolder: evidenceRoot ? resolve(evidenceRoot, 'html-report') : 'playwright-report', open: 'never' }],
  ],
  outputDir: evidenceRoot ? resolve(evidenceRoot, 'test-results') : 'test-results',
  use: {
    baseURL: 'http://127.0.0.1:4173',
    screenshot: 'only-on-failure',
    trace: 'retain-on-failure',
    video: 'retain-on-failure',
  },
  projects: [
    { name: 'desktop-chromium', use: { ...devices['Desktop Chrome'] } },
    { name: 'mobile-chromium', use: { ...devices['Pixel 7'] } },
  ],
  webServer: {
    command: serverCommand,
    url: 'http://127.0.0.1:4173',
    reuseExistingServer: false,
    timeout: 120_000,
  },
})
