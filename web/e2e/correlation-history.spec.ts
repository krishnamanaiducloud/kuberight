import { expect, test } from '@playwright/test'

test('correlation restores the evidence window on back, forward and reload', async ({ page }) => {
  const requests: string[] = []
  await page.route('**/api/v1/**', (route) => {
    const url = new URL(route.request().url())
    if (url.pathname === '/api/v1/version') return route.fulfill({ json: { mode: 'recommend', version: 'test' } })
    if (url.pathname === '/api/v1/correlation') {
      requests.push(url.searchParams.get('window') ?? '')
      return route.fulfill({ json: { status: { available: false, reason: 'No data' } } })
    }
    return route.fulfill({ json: { items: [] } })
  })
  const window = page.getByRole('combobox', { name: 'Window' })
  await page.goto('/correlation?scope=all&window=6h')
  await expect(window).toHaveText('7 days')
  await window.click()
  await page.getByRole('option', { name: '24 hours' }).click()
  await expect(page).toHaveURL(/scope=all&window=24h/)
  await page.reload()
  await expect(window).toHaveText('24 hours')
  await page.goto('/correlation?namespace=shop&kind=Deployment&workload=checkout&container=api&window=72h')
  await expect.poll(() => requests.at(-1)).toBe('72h')
  await window.click()
  await page.getByRole('option', { name: '30 days' }).click()
  await expect.poll(() => requests.at(-1)).toBe('720h')
  await page.goBack()
  await expect(window).toHaveText('3 days')
  await page.goForward()
  await expect(window).toHaveText('30 days')
  await expect(page).toHaveURL(/container=api&window=720h/)

  const detail = '/correlation?namespace=shop&kind=Deployment&workload=checkout&container=api&window='
  await page.goto(detail + '36h')
  await expect(window).toHaveText('36 hours')
  await expect.poll(() => requests.at(-1)).toBe('36h')
  await window.click()
  await page.getByRole('option', { name: '3 days' }).click()
  await expect.poll(() => requests.at(-1)).toBe('72h')
  await page.goBack()
  await expect(window).toHaveText('36 hours')
  await page.reload()
  await expect(window).toHaveText('36 hours')
  await expect.poll(() => requests.at(-1)).toBe('36h')

  for (const invalid of ['23h', '721h', '036h', '36hours']) {
    await page.goto(detail + invalid)
    await expect(window).toHaveText('7 days')
    await expect.poll(() => requests.at(-1)).toBe('168h')
  }
})
