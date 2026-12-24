// Read-only browser checks for the seeded PostgreSQL and Prometheus lab.
import assert from 'node:assert/strict'
import { createRequire } from 'node:module'

const requireWeb = createRequire(new URL('../web/package.json', import.meta.url))
const { chromium, devices, expect } = requireWeb('@playwright/test')
const url = new URL(process.env.KUBERIGHT_E2E_BASE_URL ?? 'http://127.0.0.1:18085')
assert.ok(['127.0.0.1', 'localhost', '[::1]'].includes(url.hostname), 'Use a local port-forward')
const worker = 'kr-compress-1222'

async function verify(page, device) {
  const failures = []
  page.on('pageerror', error => failures.push(error.message))
  page.on('console', message => {
    if (message.type() === 'error') failures.push(message.text())
  })
  page.on('response', response => {
    if (response.status() >= 400) failures.push([response.status(), new URL(response.url()).pathname])
  })
  await page.goto('/fleet')
  const scans = page.getByRole('table', { name: 'Fleet scan history' })
  const progress = scans.getByRole('progressbar', { name: /^Progress for fleet scan fsn_/ })
  await expect(progress.first()).toBeVisible({ timeout: 20_000 })
  const total = await progress.count()
  for (let i = 0; i < total; i++) {
    const bar = progress.nth(i)
    const id = (await bar.getAttribute('aria-label')).split(' ').at(-1)
    await expect(bar.locator('xpath=ancestor::tr')).toContainText(id)
    await expect(bar).toHaveAttribute('aria-valuenow', /^(100|[1-9]?[0-9])$/)
  }
  const schedules = page.getByRole('table', { name: 'Fleet scan schedules' })
  await expect(schedules.locator('tbody tr td').nth(1)).toBeVisible()
  await page.goto(`/workloads/samples/Deployment/${worker}?scope=all`)
  const pending = page.waitForResponse(r => r.url().endsWith('/api/v1/recommendations:generate')
    && r.request().method() === 'POST', { timeout: 45_000 })
  await page.getByRole('button', { name: 'Generate', exact: true }).first().click()
  const response = await pending
  const request = response.request().postDataJSON()
  assert.equal(request.dryRun, true)
  assert.equal(request.workload, worker)
  assert.equal(request.container, 'compress')
  assert.equal(response.status(), 200)
  const { recommendation: rec, source, dryRun } = await response.json()
  assert.equal(dryRun, true)
  assert.equal(source, 'prometheus')
  assert.equal(rec.workload, worker)
  assert.equal(rec.container, 'compress')
  assert.ok(rec.cpuStatisticsMilli.p95 > 0 && rec.memoryStatisticsBytes.max > 0)
  const quality = rec.dataQuality
  assert.ok(quality.cpuSampleCount > 0 && quality.memorySampleCount > 0)
  if (Math.min(quality.cpuSampleCount, quality.memorySampleCount) < quality.minimumRequired) {
    assert.equal(quality.sufficient, false)
    assert.equal(rec.confidence, 'low')
    assert.ok(quality.issues.length > 0)
    assert.ok(rec.currentCpuRequestMilli > 0 && rec.currentMemoryRequestBytes > 0)
    assert.ok(rec.cpuRequestMilli >= rec.currentCpuRequestMilli, 'Sparse history reduced CPU')
    assert.ok(rec.memoryRequestBytes >= rec.currentMemoryRequestBytes, 'Sparse history reduced memory')
  }
  const dialog = page.getByRole('dialog')
  await expect(dialog).toContainText(`Confidence: ${rec.confidence}`)
  await expect(dialog).toContainText(`from ${quality.cpuSampleCount} samples`)
  await dialog.getByRole('button', { name: 'Cancel', exact: true }).click()
  await expect(dialog).toHaveCount(0)
  assert.deepEqual(failures, [])
  console.log(JSON.stringify({ device, scans: total, source, worker,
    cpuSamples: quality.cpuSampleCount, memorySamples: quality.memorySampleCount,
    p95MilliCPU: rec.cpuStatisticsMilli.p95, peakBytes: rec.memoryStatisticsBytes.max,
    sufficient: quality.sufficient, confidence: rec.confidence }))
}

const browser = await chromium.launch()
try {
  for (const device of ['Desktop Chrome', 'Pixel 7']) {
    const page = await browser.newPage({ ...devices[device], baseURL: url.href })
    page.setDefaultTimeout(20_000)
    await verify(page, device)
    await page.close()
  }
} finally {
  await browser.close()
}
