import { expect, test, type Download, type Page } from '@playwright/test'

async function downloadText(download: Download) {
  const stream = await download.createReadStream()
  let text = ''
  for await (const chunk of stream) text += chunk.toString()
  return text
}

function record(namespace: string, workload: string, reviewStatus = 'pending') {
  return {
    id: 'rec_' + namespace + '_' + workload, namespace, workload, reviewStatus, kind: 'Deployment', container: 'app',
    source: 'request', cpuRequestMilli: 250, memoryRequestBytes: 134_217_728, cpuLimitMilli: 500, memoryLimitBytes: 268_435_456,
  }
}

async function reviewApi(page: Page) {
  const exports: URL[] = []
  const reviews: { path: string; body: unknown }[] = []
  const queues: URL[] = []
  const queue = { includeCheckout: true, denied: false }
  await page.route('**/api/v1/**', async (route) => {
    const request = route.request()
    const url = new URL(request.url())
    const params = url.searchParams
    const namespace = params.get('namespace')
    const currentPage = Number(params.get('page') ?? '1')
    const list = (items: unknown[], total = items.length) => route.fulfill({ json: {
      items, pagination: { page: currentPage, pageSize: Number(params.get('pageSize')), total }, status: { available: true },
    } })
    if (url.pathname === '/api/v1/version') return route.fulfill({ json: { mode: 'recommend', version: 'test' } })
    if (url.pathname === '/api/v1/namespaces') return list([{ name: 'shop' }, { name: 'ops' }])
    if (url.pathname === '/api/v1/approvals') {
      queues.push(url)
      if (queue.denied) return route.fulfill({ status: 403, json: { error: 'Namespace unavailable' } })
      if (params.get('reviewStatus') !== 'pending') return list([record('shop', 'historical', 'approved')])
      if (namespace === 'ops') return list([record('ops', 'reports')])
      const items = [
        ...(queue.includeCheckout ? [record('shop', 'checkout')] : []),
        { ...record('shop', 'paused'), assessment: { status: 'hold' } },
        ...Array.from({ length: 24 }, (_, i) => record('shop', 'worker-' + i)),
      ].filter((item) => item.workload.includes(params.get('filter') ?? ''))
      return list(items.slice((currentPage - 1) * 25, currentPage * 25), items.length)
    }
    if (url.pathname === '/api/v1/recommendations') {
      exports.push(url)
      return list([record('shop', 'checkout', 'approved'), record('shop', 'billing', 'approved'), record('ops', 'checkout', 'approved')]
        .filter((item) => (!namespace || item.namespace === namespace) && item.workload.includes(params.get('filter') ?? '')))
    }
    if (request.method() === 'POST' && url.pathname.endsWith('/review')) {
      reviews.push({ path: url.pathname, body: request.postDataJSON() })
      return route.fulfill({ json: { reviewStatus: 'approved' } })
    }
    return route.fulfill({ status: 404, json: { error: 'Unexpected request' } })
  })
  return { exports, reviews, queues, queue }
}

test('exports only matching approved patches after an explicit namespace choice', async ({ page }) => {
  const api = await reviewApi(page)
  await page.goto('/approvals')
  const button = page.getByRole('button', { name: 'Export approved' })
  await expect(button).toBeDisabled()
  await page.getByRole('combobox', { name: 'Namespace' }).click()
  await page.getByRole('option', { name: 'shop' }).click()
  await page.getByRole('textbox', { name: 'Search records' }).fill('checkout')
  await expect(page.getByRole('checkbox', { name: 'Select checkout' })).toBeVisible()
  const downloading = page.waitForEvent('download')
  await button.click()
  const patch = await downloadText(await downloading)
  expect(patch).toContain('namespace: "shop"')
  expect(patch).toContain('name: "checkout"')
  expect(patch).not.toMatch(/"ops"|"billing"/)
  expect(api.exports).toHaveLength(1)
  expect(Object.fromEntries(api.exports[0].searchParams)).toMatchObject({
    namespace: 'shop', filter: 'checkout', reviewStatus: 'approved', latest: 'true', page: '1',
  })
})

test('a scope change clears selected rows before another namespace can be reviewed', async ({ page }) => {
  const api = await reviewApi(page)
  await page.goto('/approvals?namespace=shop')
  await page.getByRole('checkbox', { name: 'Select checkout' }).check()
  const approve = page.getByRole('button', { name: 'Approve selected' })
  await expect(approve).toBeVisible()
  await page.getByRole('combobox', { name: 'Namespace' }).fill('ops')
  await page.getByRole('option', { name: 'ops' }).click()
  await expect(page.getByRole('checkbox', { name: 'Select reports' })).toBeVisible()
  await expect(approve).toHaveCount(0)
  await page.getByRole('checkbox', { name: 'Select reports' }).check()
  await approve.click()
  await expect(page.getByText('1 recommendation reviewed.')).toBeVisible()
  expect(api.reviews).toEqual([{ path: '/api/v1/recommendations/rec_ops_reports/review', body: { decision: 'approve', comment: '' } }])
})

test('keyboard selection excludes held advice and canceled rejection notes stay out of approvals', async ({ page }) => {
  const api = await reviewApi(page)
  await page.goto('/approvals?namespace=shop')
  const row = page.getByRole('checkbox', { name: 'Select checkout' })
  await row.press('Space')
  await expect(row).toBeChecked()
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await expect(page.getByRole('checkbox', { name: 'Select paused' })).toBeDisabled()
  const reject = page.getByRole('button', { name: 'Reject selected' })
  await reject.click()
  await page.getByRole('textbox', { name: 'Reason' }).fill('Canceled draft')
  await page.getByRole('button', { name: 'Cancel' }).click()
  await reject.click()
  await expect(page.getByRole('textbox', { name: 'Reason' })).toHaveValue('')
  await page.keyboard.press('Escape')
  await page.getByRole('button', { name: 'Approve selected' }).click()
  await expect(page.getByText('1 recommendation reviewed.')).toBeVisible()
  expect(api.reviews).toEqual([{ path: '/api/v1/recommendations/rec_shop_checkout/review', body: { decision: 'approve', comment: '' } }])
})

test('filters, pagination, status and refresh cannot retain hidden selections', async ({ page }) => {
  const api = await reviewApi(page)
  await page.goto('/approvals?namespace=shop')
  const checkout = page.getByRole('checkbox', { name: 'Select checkout' })
  const approve = page.getByRole('button', { name: 'Approve selected' })
  const search = page.getByRole('textbox', { name: 'Search records' })
  await checkout.check()
  await search.fill('worker')
  await expect(page.getByRole('checkbox', { name: 'Select worker-0', exact: true })).toBeVisible()
  await expect(checkout).toHaveCount(0)
  await expect(approve).toHaveCount(0)
  await search.clear()
  await checkout.check()
  await page.getByRole('combobox', { name: 'Sort records' }).click()
  await page.getByRole('option', { name: 'Risk' }).click()
  await expect(checkout).not.toBeChecked()
  await expect(approve).toHaveCount(0)
  await checkout.check()
  await page.getByRole('button', { name: 'Go to page 2' }).click()
  await expect(page.getByRole('checkbox', { name: 'Select worker-23' })).toBeVisible()
  await expect(approve).toHaveCount(0)
  await page.getByRole('tab', { name: 'Approved', exact: true }).click()
  await expect(page.getByText('historical')).toBeVisible()
  expect(api.queues.at(-1)?.searchParams.get('page')).toBe('1')
  await page.reload()
  await expect(page.getByRole('tab', { name: 'Approved', exact: true })).toHaveAttribute('aria-selected', 'true')
  await page.getByRole('tab', { name: 'Awaiting review' }).click()
  await checkout.check()
  api.queue.includeCheckout = false
  await page.getByRole('button', { name: 'Refresh' }).click()
  await expect(checkout).toHaveCount(0)
  await expect(approve).toHaveCount(0)
  expect(api.reviews).toEqual([])
})

test('a denied refresh removes cached rows and retry never restores the old batch', async ({ page }) => {
  const api = await reviewApi(page)
  await page.goto('/approvals?namespace=shop')
  const selectAll = page.getByRole('checkbox', { name: 'Select all on this page' })
  await selectAll.check()
  await expect(page.getByText('24 selected')).toBeVisible()
  await expect(page.getByRole('checkbox', { name: 'Select paused' })).not.toBeChecked()
  api.queue.denied = true
  await page.getByRole('button', { name: 'Refresh' }).click()
  await expect(page.getByText('KubeRight cannot read this scope')).toBeVisible()
  await expect(page.getByText('checkout', { exact: true })).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Approve selected' })).toHaveCount(0)
  api.queue.denied = false
  await page.getByRole('button', { name: 'Retry' }).click()
  await expect(selectAll).toBeEnabled()
  await expect(selectAll).not.toBeChecked()
  expect(api.reviews).toEqual([])
})

test('an explicit fleet export includes every page and keeps the search filter', async ({ page }) => {
  const api = await reviewApi(page)
  const requests: URL[] = []
  await page.route('**/api/v1/recommendations?*', async (route) => {
    const url = new URL(route.request().url())
    requests.push(url)
    const current = Number(url.searchParams.get('page'))
    return route.fulfill({ json: {
      items: [record(current === 1 ? 'shop' : 'ops', 'checkout', 'approved')],
      pagination: { page: current, pageSize: 1, total: 2 },
    } })
  })
  await page.goto('/approvals?namespace=%20&q=checkout')
  await expect(page.getByRole('button', { name: 'Export approved' })).toBeDisabled()
  expect(api.queues).toEqual([])
  await page.getByRole('button', { name: 'All visible' }).click()
  const downloading = page.waitForEvent('download')
  await page.getByRole('button', { name: 'Export approved' }).click()
  const patch = await downloadText(await downloading)
  expect(patch).toContain('namespace: "shop"')
  expect(patch).toContain('namespace: "ops"')
  expect(requests.map(({ searchParams }) => [searchParams.get('page'), searchParams.get('filter'), searchParams.has('namespace')]))
    .toEqual([['1', 'checkout', false], ['2', 'checkout', false]])
})

test('incomplete and mismatched approvals never produce a patch download', async ({ page }) => {
  await reviewApi(page)
  const downloads: string[] = []
  page.on('download', (item) => downloads.push(item.suggestedFilename()))
  let mismatch = false
  await page.route('**/api/v1/recommendations?*', async (route) => {
    const current = Number(new URL(route.request().url()).searchParams.get('page'))
    return route.fulfill({ json: {
      items: current === 1 ? [record(mismatch ? 'ops' : 'shop', 'checkout', 'approved')] : [],
      pagination: { page: current, pageSize: 1, total: 2 },
    } })
  })
  await page.goto('/approvals?namespace=shop')
  const button = page.getByRole('button', { name: 'Export approved' })
  await button.click()
  await expect(page.getByText(/approved export is incomplete/)).toBeVisible()
  mismatch = true
  await button.click()
  await expect(page.getByText(/do not match the requested scope/)).toBeVisible()
  expect(downloads).toEqual([])
})
