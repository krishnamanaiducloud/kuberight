import AxeBuilder from '@axe-core/playwright'
import { expect, test, type Page } from '@playwright/test'

function captureRuntimeFailures(page: Page) {
  const failures: string[] = []
  page.on('console', (message) => {
    if (message.type() === 'error') failures.push(`console: ${message.text()}`)
  })
  page.on('pageerror', (error) => failures.push(`page: ${error.message}`))
  return failures
}

test('uses the deployed API without any sign-in and renders live Kubernetes inventory', async ({ page }, testInfo) => {
  const failures = captureRuntimeFailures(page)
  const response = await page.request.get('/api/v1/version')
  expect(response.status()).toBe(200)
  expect(await response.json()).toMatchObject({ mode: 'recommend' })

  await page.goto('/')
  await expect(page).toHaveURL(/\/recommendations\/cpu$/)
  await expect(page.getByRole('heading', { level: 1, name: 'CPU recommendations' })).toBeVisible()
  await page.goto('/overview')
  await expect(page.getByRole('heading', { level: 1, name: 'Rightsize with evidence, not instinct.' })).toBeVisible()
  await expect(page.getByRole('region', { name: 'Workload health' })).toBeVisible()
  await expect(page.getByText('recommend mode', { exact: true })).toBeVisible()
  await expect(page.getByText(/unconfirmed/i)).toHaveCount(0)
  await expect(page.getByRole('button', { name: /connect/i })).toHaveCount(0)
  await page.goto('/workloads?scope=all')
  await expect(page.getByRole('heading', { level: 1, name: 'Workloads' })).toBeVisible()
  // The real deployment may be beyond the first page of a large inventory.
  await page.getByRole('textbox', { name: 'Search records' }).fill('kuberight')
  const inventory = page.getByRole('table', { name: 'Workloads records' })
  await expect(inventory.getByRole('cell', { name: 'kuberight', exact: true }).first()).toBeVisible()

  const accessibility = await new AxeBuilder({ page })
    .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'])
    .analyze()
  const blocking = accessibility.violations.filter((violation) => ['critical', 'serious'].includes(violation.impact ?? ''))
  expect(blocking, JSON.stringify(blocking, null, 2)).toEqual([])
  await testInfo.attach('live-workloads', { body: await page.screenshot({ fullPage: true }), contentType: 'image/png' })
  expect(failures).toEqual([])
})

test('serves the KubeRight favicon set from the deployed image', async ({ page }) => {
  const missing: string[] = []
  page.on('response', (response) => {
    if (response.status() === 404) missing.push(response.url())
  })
  await page.goto('/overview')
  await expect(page).toHaveTitle('KubeRight | Kubernetes Resource Intelligence')
  for (const [file, type] of Object.entries({
    'favicon.ico': 'image/x-icon',
    'favicon.svg': 'image/svg+xml',
    'favicon-16x16.png': 'image/png',
    'favicon-32x32.png': 'image/png',
    'apple-touch-icon.png': 'image/png',
    'android-chrome-192x192.png': 'image/png',
    'android-chrome-512x512.png': 'image/png',
    'site.webmanifest': 'application/manifest+json',
  })) {
    const response = await page.request.get(file)
    expect(response.status(), file).toBe(200)
    expect(response.headers()['content-type'], file).toBe(type)
  }
  const absent = await page.request.get('favicon-64x64.png')
  expect(absent.status()).toBe(404)
  expect(absent.headers()['content-type']).not.toMatch(/html/)
  expect(missing).toEqual([])
})

const liveRoutes = [
  '/overview', '/efficiency', '/hotspots', '/health', '/clusters', '/namespaces', '/workloads',
  '/utilization', '/correlation', '/recommendations/cpu', '/recommendations/memory', '/approvals',
  '/fleet', '/savings', '/forecasting', '/autoscalers', '/policies', '/gitops', '/audit', '/settings',
]

for (const route of liveRoutes) {
  test(`renders ${route} against the deployed APIs`, async ({ page }, testInfo) => {
    const failures = captureRuntimeFailures(page)
    await page.goto(route, { waitUntil: 'networkidle' })
    await expect(page.getByRole('heading', { level: 1 }), route).toBeVisible()
    await expect(page.getByRole('main').getByRole('progressbar', { name: /Loading/ })).toHaveCount(0)
    await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), { message: `horizontal overflow on ${route}` }).toBe(true)
    const accessibility = await new AxeBuilder({ page })
      .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'])
      .analyze()
    const blocking = accessibility.violations.filter((violation) => ['critical', 'serious'].includes(violation.impact ?? ''))
    expect(blocking, `${route}: ${JSON.stringify(blocking, null, 2)}`).toEqual([])
    await testInfo.attach(`live-${route.slice(1).replaceAll('/', '-')}`, { body: await page.screenshot({ fullPage: true }), contentType: 'image/png' })
    expect(failures).toEqual([])
  })
}

test('primary navigation and data tabs work against the deployed APIs', async ({ page }) => {
  const failures = captureRuntimeFailures(page)
  const destinations = [
    ['Overview', '/overview'], ['Efficiency', '/efficiency'], ['CPU hotspots', '/hotspots'],
    ['Workload health', '/health'], ['Clusters', '/clusters'], ['Namespaces', '/namespaces'],
    ['Workloads', '/workloads'], ['Utilization', '/utilization'], ['Correlation analysis', '/correlation'],
    ['CPU recommendations', '/recommendations/cpu'], ['Memory recommendations', '/recommendations/memory'],
    ['Approvals', '/approvals'], ['Fleet operations', '/fleet'], ['Savings', '/savings'],
    ['Forecasting', '/forecasting'], ['Autoscalers', '/autoscalers'], ['Policies', '/policies'],
    ['GitOps changes', '/gitops'], ['Audit history', '/audit'], ['Integrations', '/settings'],
  ] as const
  await page.goto('/overview')
  // The shell may still be mounting when the document load event fires.
  await expect(page.getByRole('heading', { level: 1, name: 'Rightsize with evidence, not instinct.', exact: true })).toBeVisible()
  const navigation = page.getByRole('navigation', { name: 'Primary navigation' })
  for (const [label, route] of destinations) {
    if (!await navigation.isVisible()) await page.getByRole('button', { name: 'Open navigation' }).click()
    await navigation.getByRole('link', { name: label }).click()
    await expect(page).toHaveURL(new RegExp(`${route.replaceAll('/', '\\/')}\\/?$`))
    // The URL can change while Suspense still shows the previous route.
    // Wait for this view before the next click or full-page navigation.
    const heading = route === '/overview' ? 'Rightsize with evidence, not instinct.' : label
    await expect(page.getByRole('heading', { level: 1, name: heading, exact: true }), route).toBeVisible()
  }

  const approvalResponses: URL[] = []
  page.on('response', (response) => {
    const url = new URL(response.url())
    if (url.pathname === '/api/v1/approvals') approvalResponses.push(url)
  })
  await page.goto('/approvals?scope=all')
  await expect(page.getByRole('tab', { name: 'Awaiting review' })).toHaveAttribute('aria-selected', 'true')
  await expect.poll(() => approvalResponses.some((url) => url.searchParams.get('reviewStatus') === 'pending')).toBe(true)
  for (const [label, status] of [['Approved', 'approved'], ['Rejected', 'rejected'], ['All', 'all'], ['Awaiting review', 'pending']] as const) {
    const tab = page.getByRole('tab', { name: label })
    await tab.click()
    await expect(tab).toHaveAttribute('aria-selected', 'true')
    await expect.poll(() => approvalResponses.some((url) => url.searchParams.get('reviewStatus') === status)).toBe(true)
  }

  const workload = process.env.KUBERIGHT_E2E_MULTI_CONTAINER_WORKLOAD
  const fixtureNamespace = process.env.KUBERIGHT_E2E_MULTI_CONTAINER_NAMESPACE ?? 'samples'
  await page.goto(`/workloads/${encodeURIComponent(fixtureNamespace)}/Deployment/${encodeURIComponent(workload ?? 'sample-api')}?scope=all`)
  const containerTabs = page.getByRole('tablist', { name: 'Container usage' }).getByRole('tab')
  await expect(containerTabs.first()).toBeVisible()
  await expect(containerTabs.first()).toHaveAttribute('aria-selected', 'true')
  const containerCount = await containerTabs.count()
  if (workload) expect(containerCount).toBeGreaterThan(1)
  // A URL change can precede the new tab's signal request. Reloading at
  // that point can abort the fetch while the old document is unloading.
  const waitForSignals = (container: string) => page.waitForResponse((response) => {
    const url = new URL(response.url())
    return response.request().method() === 'GET' && url.origin === new URL(page.url()).origin &&
      url.pathname.endsWith('/api/v1/metrics/signals') &&
      url.searchParams.get('namespace') === fixtureNamespace &&
      url.searchParams.get('kind') === 'Deployment' &&
      url.searchParams.get('workload') === (workload ?? 'sample-api') &&
      url.searchParams.get('container') === container
  })
  const checkSignals = async (pending: ReturnType<typeof waitForSignals>) => {
    const response = await pending
    expect(response.status()).toBe(200)
    expect(await response.finished()).toBeNull()
  }
  if (containerCount > 1) {
    const alternateContainer = (await containerTabs.nth(1).innerText()).trim()
    const selectedSignals = waitForSignals(alternateContainer)
    await containerTabs.nth(1).click()
    await expect(page).toHaveURL(new RegExp(`[?&]container=${encodeURIComponent(alternateContainer)}(?:&|$)`))
    await checkSignals(selectedSignals)
    const reloadedSignals = waitForSignals(alternateContainer)
    await page.reload()
    await checkSignals(reloadedSignals)
    await expect(page.getByRole('tab', { name: alternateContainer })).toHaveAttribute('aria-selected', 'true')
    await containerTabs.first().click()
    await expect(containerTabs.first()).toHaveAttribute('aria-selected', 'true')
    await expect(page.getByRole('tab', { name: alternateContainer })).toHaveAttribute('aria-selected', 'false')
  } else {
    const onlyContainer = (await containerTabs.first().innerText()).trim()
    await page.reload()
    await expect(page.getByRole('tab', { name: onlyContainer })).toHaveAttribute('aria-selected', 'true')
  }
  expect(failures).toEqual([])
})

// Writes are opt-in and restricted to the dedicated test Deployment on a local installation.
if (process.env.KUBERIGHT_E2E_POLICY_FIXTURE === 'kr-tab-check') {
  const policyNamespace = process.env.KUBERIGHT_E2E_MULTI_CONTAINER_NAMESPACE ?? 'samples'
  test('creates, resolves, edits and deletes a policy limited to the sample API', async ({ page }, testInfo) => {
    const base = new URL(testInfo.project.use.baseURL!)
    expect(['127.0.0.1', 'localhost', '[::1]']).toContain(base.hostname)
    const failures = captureRuntimeFailures(page)
    const name = `kr-test-${Date.now()}-${testInfo.workerIndex}`
    const path = '/api/v1/policies'
    const list = async () => {
      const response = await page.request.get(path + '?page=1&pageSize=100')
      expect(response.ok()).toBe(true)
      const data = await response.json()
      expect(data.pagination.total).toBeLessThan(100)
      return data.items.find((item: { name: string }) => item.name === name)
    }
    expect(await list()).toBeUndefined()
    await page.goto('/policies')
    await page.getByRole('button', { name: 'New policy' }).click()
    const create = page.getByRole('dialog', { name: 'New policy' })
    await create.getByRole('textbox', { name: 'Name' }).fill(name)
    await create.getByRole('combobox', { name: 'Applies to' }).click()
    await page.getByRole('option', { name: 'A container' }).click()
    await create.getByRole('combobox', { name: 'Namespace' }).click()
    await page.getByRole('option', { name: policyNamespace, exact: true }).click()
    await create.getByRole('combobox', { name: 'Kind' }).click()
    await page.getByRole('option', { name: 'Deployment', exact: true }).click()
    await create.getByRole('textbox', { name: 'Workload' }).fill('kr-tab-check')
    await create.getByRole('textbox', { name: 'Container' }).fill('api')
    const row = page.getByRole('table', { name: 'Policies' }).getByRole('row').filter({ hasText: name })
    try {
      await create.getByRole('button', { name: 'Create' }).click()
      await expect(row).toBeVisible()
      await page.getByRole('combobox', { name: 'Namespace' }).click()
      await page.getByRole('option', { name: policyNamespace, exact: true }).click()
      await page.getByRole('combobox', { name: 'Workload' }).fill('kr-tab-check')
      await page.getByRole('option', { name: policyNamespace + ' / Deployment / kr-tab-check' }).click()
      const resolve = page.getByRole('button', { name: 'Resolve' })
      await resolve.click()
      await expect(page.getByLabel('Resolution')).toContainText(name)
      await page.getByRole('combobox', { name: 'Container' }).click()
      await page.getByRole('option', { name: 'metrics', exact: true }).click()
      await resolve.click()
      await expect(page.getByLabel('Resolution')).toContainText('Applies')
      await expect(page.getByLabel('Resolution')).not.toContainText(name)
      await row.getByRole('button', { name: 'Edit' }).click()
      const edit = page.getByRole('dialog', { name: `Edit ${name}` })
      await edit.getByRole('textbox', { name: 'Description' }).fill('Local review complete')
      await edit.getByRole('button', { name: 'Save' }).click()
      await expect(row).toContainText('Local review complete')
      await page.reload()
      await expect(row).toContainText('Local review complete')
      await row.getByRole('button', { name: 'Delete' }).click()
      await page.getByRole('dialog', { name: `Delete ${name}?` }).getByRole('button', { name: 'Delete' }).click()
      await expect(row).toHaveCount(0)
      await expect.poll(list).toBeUndefined()
      expect(failures).toEqual([])
    } finally {
      const record = await list()
      if (record) {
        expect(record.scope).toMatchObject({ namespace: policyNamespace, workload: 'kr-tab-check', container: 'api' })
        const deleted = await page.request.delete(`${path}/${encodeURIComponent(record.id)}`, { data: { version: record.version } })
        expect(deleted.ok()).toBe(true)
      }
    }
  })
}
