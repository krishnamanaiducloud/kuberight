import { expect, test } from '@playwright/test'

test.beforeEach(async ({ page }) => {
  await page.route('**/api/v1/version', (route) => route.fulfill({ json: { mode: 'recommend' } }))
  await page.route('**/api/v1/namespaces?*', (route) => route.fulfill({ json: { items: [{ name: 'shop' }], status: { available: true } } }))
})

test('GitOps links to pull request history and the approved queue even without an inventory provider', async ({ page }) => {
  await page.route('**/api/v1/gitops/changes?*', (route) => route.fulfill({ json: {
    items: [], status: { available: false, source: 'gitops/changes', reason: 'Change inventory is unavailable' },
  } }))
  await page.route('**/api/v1/audit?*', (route) => route.fulfill({ json: {
    items: [{ actor: 'mira', action: 'gitops.pull_request', resource: 'recommendations/rec_12', outcome: 'success' }],
  } }))
  await page.goto('/gitops')
  await expect(page.getByText(/Change inventory is unavailable/)).toBeVisible()
  const audit = page.waitForRequest((request) => new URL(request.url()).pathname === '/api/v1/audit')
  await page.getByRole('link', { name: 'Pull request history' }).click()
  expect(new URL((await audit).url()).searchParams.get('filter')).toBe('gitops.pull_request')
  await expect(page.getByRole('table', { name: 'Audit history records' })).toContainText('recommendations/rec_12')
  await page.goBack()
  await page.getByRole('link', { name: 'Approved recommendations' }).click()
  await expect(page.getByRole('tab', { name: 'Approved' })).toHaveAttribute('aria-selected', 'true')
  await expect(page.getByRole('button', { name: 'Export approved' })).toBeDisabled()
  await expect(page.getByText('Choose a namespace to begin.')).toBeVisible()
})

test('Audit resets pagination for a literal search, clears empty results and retries a denied read', async ({ page }) => {
  let denied = false
  const requests: URLSearchParams[] = []
  await page.route('**/api/v1/audit?*', (route) => {
    const params = new URL(route.request().url()).searchParams
    requests.push(params)
    if (denied) return route.fulfill({ status: 403, json: { error: { message: 'Scope denied' } } })
    const filter = params.get('filter')
    const actor = params.get('page') === '2' ? 'mira' : 'sam+qa'
    const items = filter && filter !== actor ? [] : [{ actor, resource: 'policies/safe', action: 'policy.create', outcome: 'success' }]
    return route.fulfill({ json: { items, pagination: { page: Number(params.get('page')), pageSize: 25, total: filter ? items.length : 26 } } })
  })
  await page.goto('/audit?page=2')
  const table = page.getByRole('table', { name: 'Audit history records' })
  await expect(table).toContainText('mira')
  await expect(page.getByRole('combobox', { name: 'Sort records' })).toHaveCount(0)
  const search = page.getByRole('textbox', { name: 'Search records' })
  await search.fill('sam+qa')
  await expect(table).toContainText('sam+qa')
  expect(requests.at(-1)?.get('filter')).toBe('sam+qa')
  expect(requests.at(-1)?.get('page')).toBe('1')
  await search.fill('no such event')
  await page.getByRole('button', { name: 'Clear search' }).click()
  await expect(search).toHaveValue('')
  await expect(table).toContainText('sam+qa')
  denied = true
  await page.getByRole('button', { name: 'Refresh' }).click()
  await expect(page.getByText('KubeRight cannot read this scope')).toBeVisible()
  await expect(page.getByText('sam+qa')).toHaveCount(0)
  denied = false
  await page.getByRole('button', { name: 'Retry' }).click()
  await expect(table).toContainText('sam+qa')
})

test('Savings updates the scoped summary and lifecycle rows together on search and refresh', async ({ page }) => {
  let verified = 8
  const requests: URLSearchParams[] = []
  await page.route('**/api/v1/savings?*', (route) => {
    const params = new URL(route.request().url()).searchParams
    requests.push(params)
    const item = { namespace: 'shop', container: 'api', stage: 'verified', replicas: 2, theoreticalMonthlyChange: verified }
    const items = [{ ...item, workload: 'checkout' }, { ...item, workload: 'worker', theoreticalMonthlyChange: 12 }]
      .filter((row) => row.workload.includes(params.get('filter') ?? ''))
    const total = items.reduce((sum, row) => sum + row.theoreticalMonthlyChange, 0)
    return route.fulfill({ json: { items, summary: {
      currency: 'EUR', basis: 'Recorded requests', realized: { available: false, reason: 'No billing baseline' },
      theoreticalMonthlyChange: total, recommendedMonthlyChange: total, approvedMonthlyChange: total,
      externallyObservedMonthlyChange: total, verifiedMonthlyChange: total,
    } } })
  })
  await page.goto('/savings?namespace=shop')
  const table = page.getByRole('table', { name: 'Savings records' })
  await expect(table).toContainText('worker')
  await expect(page.getByText('€20.00')).toHaveCount(5)
  await page.getByRole('textbox', { name: 'Search records' }).fill('checkout')
  await expect(table).not.toContainText('worker')
  await expect(page.getByText('€8.00')).toHaveCount(6)
  verified = 9
  await page.getByRole('button', { name: 'Refresh' }).click()
  await expect(page.getByText('€9.00')).toHaveCount(6)
  await expect(table).toContainText('Verified')
  await expect(page.getByText(/Realized infrastructure savings are unavailable/)).toBeVisible()
  expect(requests.every((params) => params.get('namespace') === 'shop' && params.get('pageSize') === '25')).toBe(true)
  expect(requests.at(-1)?.get('filter')).toBe('checkout')
})

test('Integrations refresh clears previously healthy results after access loss and recovers missing metrics', async ({ page }) => {
  let state = 'healthy'
  await page.route('**/api/v1/settings/integrations', (route) => {
    if (state === 'denied') return route.fulfill({ status: 403, json: { error: { message: 'Integration access denied' } } })
    const healthy = state === 'healthy'
    return route.fulfill({ json: {
      items: [{ name: 'Prometheus', configured: true, healthy, state: healthy ? 'healthy' : 'connected_metrics_missing', detail: 'Usage history' }],
      metricCoverage: [{
        metric: 'container_cpu_usage_seconds_total', usedFor: 'CPU recommendations', signal: 'CPU usage',
        source: 'cAdvisor', state: healthy ? 'available' : 'unavailable', series: healthy ? 42 : 0,
      }],
    } })
  })
  await page.goto('/settings')
  const refresh = page.getByRole('button', { name: 'Refresh' })
  await expect(page.getByText('42 series')).toBeVisible()
  state = 'denied'
  await refresh.click()
  await expect(page.getByText('Integration access denied')).toBeVisible()
  await expect(page.getByText('Healthy', { exact: true })).toHaveCount(0)
  await expect(page.getByText('42 series')).toHaveCount(0)
  state = 'missing'
  await refresh.click()
  await expect(page.getByText('Metrics missing', { exact: true })).toBeVisible()
  await expect(page.getByText('Missing', { exact: true })).toBeVisible()
  await expect(page.getByText('0 series')).toHaveCount(0)
  state = 'healthy'
  await refresh.click()
  await expect(page.getByText('42 series')).toBeVisible()
  await expect(page.getByText('Missing', { exact: true })).toHaveCount(0)
})
