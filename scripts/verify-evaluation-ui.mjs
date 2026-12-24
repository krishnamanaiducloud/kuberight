// Exercise the local, no-Prometheus evaluation profile after the live policy tests.
// Use the repository's locked Playwright version without a separate npm install.
import assert from 'node:assert/strict'
import { createRequire } from 'node:module'

const requireWeb = createRequire(new URL('../web/package.json', import.meta.url))
const { chromium, devices, expect } = requireWeb('@playwright/test')
const baseURL = new URL(process.env.KUBERIGHT_E2E_BASE_URL ?? 'http://127.0.0.1:18084')
assert.ok(['localhost', '127.0.0.1', '[::1]'].includes(baseURL.hostname), 'Use a local port-forward')

async function verify(page, device) {
  const errors = []
  page.on('pageerror', error => errors.push(error.message))
  page.on('response', response => {
    if (response.status() >= 500) errors.push([response.status(), new URL(response.url()).pathname])
  })
  const button = (name, parent = page) => parent.getByRole('button', { name, exact: true })
  const combo = name => page.getByRole('combobox', { name })
  const select = async (name, option) => {
    await combo(name).click()
    await page.getByRole('option', { name: option, exact: true }).click()
  }
  const pickSample = async () => {
    await select('Namespace', 'samples')
    await combo('Workload').fill('kr-tab-check')
    await page.getByRole('option', { name: 'samples / Deployment / kr-tab-check' }).click()
    await select('Container', 'metrics')
  }

  await page.goto('/workloads/samples/Deployment/kr-tab-check?scope=all')
  await button('Analyze all containers').click()
  const dialog = page.getByRole('dialog')
  for (const name of ['conservative', 'aggressive', 'balanced']) {
    const profile = dialog.getByRole('button', { name: new RegExp(name, 'i') })
    await profile.click()
    await expect(profile).toHaveAttribute('aria-pressed', 'true')
  }
  await button('Cancel', dialog).click()
  await expect(dialog).toHaveCount(0)
  const previewResponse = page.waitForResponse(r => r.url().endsWith('/api/v1/recommendations:generate'))
  await page.getByRole('button', { name: 'Generate', exact: true }).first().click()
  const preview = await previewResponse
  assert.equal(preview.request().postDataJSON().dryRun, true)
  assert.equal(preview.status(), 503)
  assert.match((await preview.json()).error.message, /prometheus/i)
  await expect(button('Save recommendation', dialog)).toBeDisabled()
  await expect(dialog.getByText(/Prometheus|usage history|metrics are unavailable/i).first()).toBeVisible()
  await button('Cancel', dialog).click()

  await page.getByRole('tab', { name: 'metrics' }).click()
  await page.getByRole('main').getByRole('link', { name: 'Correlation analysis' }).click()
  await expect(page).toHaveURL(/container=metrics/)
  await select('Window', '30 days')
  await expect(page).toHaveURL(/window=720h/)
  await page.goBack()
  await expect(combo('Window')).not.toHaveText('30 days')
  await page.goto('/utilization')
  await pickSample()
  for (const window of ['6 hours', '24 hours', '3 days', '7 days', '30 days']) {
    await select('Window', window)
    await expect(combo('Window')).toHaveText(window)
  }

  await page.goto('/forecasting')
  await pickSample()
  for (const [name, choice, horizon, step] of [['CPU', '6 hours', 6, '1h'], ['Memory', '90 days', 90, '24h']]) {
    await button(name).click()
    await select('Horizon', choice)
    const forecast = page.waitForResponse(r => r.url().endsWith('/api/v1/forecasts'))
    await button('Forecast').click()
    const response = await forecast
    const body = response.request().postDataJSON()
    assert.equal(body.container, 'metrics')
    assert.equal(body.resource, name.toLowerCase())
    assert.equal(body.horizon, horizon)
    assert.equal(body.step, step)
    assert.equal(response.status(), 503)
    assert.match((await response.json()).error.message, /prometheus/i)
    await expect(page.getByRole('main').getByText(/Prometheus|history|unavailable/i).first()).toBeVisible()
    await expect(page.getByRole('heading', { name: new RegExp(name + ' forecast', 'i') })).toHaveCount(0)
  }

  await page.goto('/audit')
  const search = page.getByRole('textbox', { name: 'Search records' })
  const table = page.getByRole('table', { name: 'Audit history records' })
  await search.fill('policies')
  await expect(table).toContainText('policies/')
  await search.fill('zzz-no-test-match')
  await expect(table).toHaveCount(0)
  await expect(page.getByRole('heading', { name: 'No records' })).toBeVisible()
  await search.fill('policies')
  await expect(table).toContainText('policies/')
  await page.goto('/settings')
  await expect(button('Refresh')).toBeEnabled()
  const refresh = page.waitForResponse(r => r.url().includes('/api/v1/settings/integrations'))
  await button('Refresh').click()
  assert.equal((await refresh).status(), 200)
  await expect(button('Refresh')).toBeEnabled()
  assert.deepEqual(errors, [
    [503, '/api/v1/recommendations:generate'],
    [503, '/api/v1/forecasts'],
    [503, '/api/v1/forecasts'],
  ])
  console.log(device, 'passed profile, preview, correlation, utilization, forecast, audit and refresh checks')
}

const browser = await chromium.launch()
try {
  for (const device of ['Desktop Chrome', 'Pixel 7']) {
    const page = await browser.newPage({ ...devices[device], baseURL: baseURL.href })
    page.setDefaultTimeout(10_000)
    await verify(page, device)
    await page.close()
  }
} finally {
  await browser.close()
}
