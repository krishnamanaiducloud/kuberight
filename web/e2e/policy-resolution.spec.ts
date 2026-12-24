import { expect, test, type Page } from '@playwright/test'

const checkout = { namespace: 'shop', kind: 'Deployment', workload: 'checkout', container: 'api' }

async function pickCheckout(page: Page) {
  await page.route('**/api/v1/**', async (route) => {
    const url = new URL(route.request().url())
    if (url.pathname === '/api/v1/version') return route.fulfill({ json: { mode: 'recommend', version: 'test' } })
    if (url.pathname === '/api/v1/namespaces') return route.fulfill({ json: { items: [{ name: 'shop' }, { name: 'billing' }] } })
    if (url.pathname === '/api/v1/workloads') {
      const namespace = url.searchParams.get('namespace')
      const name = namespace === 'shop' ? 'checkout' : 'payments'
      const items = name.includes(url.searchParams.get('filter') ?? '')
        ? [{ id: namespace + '/Deployment/' + name, namespace, name, kind: 'Deployment', containers: [{ name: 'api' }, { name: 'proxy' }] }]
        : []
      return route.fulfill({ json: { items, status: { available: true } } })
    }
    if (url.pathname === '/api/v1/policies') return route.fulfill({ json: { items: [] } })
    return route.fallback()
  })
  await page.goto('/policies')
  await page.getByRole('combobox', { name: 'Namespace' }).click()
  await page.getByRole('option', { name: 'shop' }).click()
  await page.getByRole('combobox', { name: 'Workload' }).fill('check')
  await page.getByRole('option', { name: 'shop / Deployment / checkout' }).click()
}

test('a new workload search clears the previous target and effective policy', async ({ page }) => {
  await pickCheckout(page)
  await page.route('**/api/v1/policies:resolve', (route) => route.fulfill({ json: { source: 'built_in', name: 'balanced' } }))
  const resolve = page.getByRole('button', { name: 'Resolve' })
  await resolve.click()
  await expect(page.getByLabel('Resolution')).toContainText('built-in balanced profile')
  const workload = page.getByRole('combobox', { name: 'Workload' })
  await workload.fill('missing')
  await expect(page.getByText('No matching workloads')).toBeVisible()
  await expect(workload).toHaveValue('missing')
  await expect(resolve).toBeDisabled()
  await expect(page.getByRole('combobox', { name: 'Container' })).toBeDisabled()
  await expect(page.getByLabel('Resolution')).toHaveCount(0)
  await workload.fill('checkout')
  await page.getByRole('option', { name: 'shop / Deployment / checkout' }).click()
  await expect(resolve).toBeEnabled()
  await expect(page.getByLabel('Resolution')).toHaveCount(0)
  await resolve.click()
  await expect(page.getByLabel('Resolution')).toBeVisible()
  await page.getByRole('combobox', { name: 'Namespace' }).click()
  await page.getByRole('option', { name: 'billing' }).click()
  await expect(resolve).toBeDisabled()
  await expect(workload).toHaveValue('')
  await expect(page.getByLabel('Resolution')).toHaveCount(0)
  await workload.click()
  await page.getByRole('option', { name: 'billing / Deployment / payments' }).click()
  await expect(resolve).toBeEnabled()
})

test('switching containers detaches a pending lookup and discards completed results', async ({ page }) => {
  await pickCheckout(page)
  const targets: unknown[] = []
  const pending = Promise.withResolvers<void>()
  await page.route('**/api/v1/policies:resolve', async (route) => {
    const target = route.request().postDataJSON()
    targets.push(target)
    if (target.container === 'api') await pending.promise
    await route.fulfill({ json: { source: 'built_in', name: target.container === 'api' ? 'conservative' : 'balanced' } })
  })

  const resolve = page.getByRole('button', { name: 'Resolve' })
  const container = page.getByRole('combobox', { name: 'Container' })
  const result = page.getByLabel('Resolution')
  try {
    await resolve.click()
    await expect.poll(() => targets).toEqual([checkout])
    await expect(resolve).toBeDisabled()
    await container.click()
    await page.getByRole('option', { name: 'proxy' }).click()
    await expect(resolve).toBeEnabled()
    await resolve.click()
    await expect(result).toContainText('built-in balanced profile')
    expect(targets).toEqual([checkout, { ...checkout, container: 'proxy' }])
    const late = page.waitForResponse((response) => response.url().endsWith('/policies:resolve'))
    pending.resolve()
    await (await late).finished()
    await expect(result).toContainText('built-in balanced profile')
    await container.click()
    await page.getByRole('option', { name: 'api' }).click()
    await expect(result).toHaveCount(0)
    await resolve.click()
    await expect(result).toContainText('built-in conservative profile')
  } finally {
    pending.resolve()
  }
})
