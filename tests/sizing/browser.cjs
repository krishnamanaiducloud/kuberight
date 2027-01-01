// Run from web/ against the isolated tests/sizing fixtures. No writes.
const { chromium, expect } = require(process.cwd() + '/node_modules/@playwright/test')
const fs = require('fs')
const out = process.env.RESULTS_DIR
;(async () => {
  const browser = await chromium.launch()
  const report = []
  try {
    for (const width of [390, 1440]) {
      const base = process.env[width === 390 ? 'SINGLE_URL' : 'HA_URL']
      const page = await browser.newPage({ viewport: { width, height: 945 } })
      page.setDefaultTimeout(9500)
      const errors = [],
        writes = []
      page.on('response', (r) => {
        if (r.status() >= 400) errors.push([r.status(), new URL(r.url()).pathname])
      })
      page.on('request', (r) => {
        if (!['GET', 'OPTIONS', 'HEAD'].includes(r.method())) writes.push(r.method())
      })
      page.on('pageerror', (e) => errors.push(e.name))
      page.on('console', (m) => {
        if (m.type() === 'error') errors.push('console')
      })
      const ns = process.env.SIZING_NAMESPACE
      await page.goto(base + '/workloads/' + ns + '/Deployment/sizing-demo')
      const rows = page.locator('table[aria-label="Containers and latest recommendations"] tbody tr')
      await expect(rows).toHaveCount(5, { timeout: 15000 })
      const text = await page.locator('main').innerText()
      fs.writeFileSync(out + '/sizing-' + width + '.txt', text)
      for (const token of ['320m', '900m', '288 MiB', '576 MiB', '$60.75'])
        expect(text.includes(token), token).toBeTruthy()
      const details = (label) => page.locator('summary').filter({ hasText: label }).first().click()
      await details('What if I change api')
      const input = (name) => page.getByRole('spinbutton', { name, exact: true })
      await input('CPU request (m)').fill('750')
      await expect(page.getByText(/Use nonnegative inputs/)).toBeVisible()
      await input('CPU limit (m)').fill('1000')
      await input('Replicas').fill('3')
      await expect(page.getByText(/\$91\.13 \/ month/)).toBeVisible()
      await input('Extra request (%)').fill('25')
      await input('Memory request (MiB)').fill('180')
      await input('Memory limit (MiB)').fill('300')
      await input('Price per core-hour').fill('.055')
      await input('Price per GiB-hour').fill('.007')
      await page.getByRole('button', { name: /Reset container/i }).click()
      await expect(input('Replicas')).toHaveValue('2')
      await details('Node capacity')
      await details('sizing-demo-')
      await page.screenshot({ path: out + '/multicontainer-' + width + '.png', fullPage: true })
      for (const [filter, n] of Object.entries({
        Init: 2,
        'Native sidecars': 1,
        Throttling: 0,
        Saturation: 0,
        'Forecast risk': 0,
        'Node pressure': 0,
        All: 5,
      })) {
        await page
          .locator('.MuiChip-root')
          .filter({ hasText: new RegExp('^' + filter + '$') })
          .click()
        await expect(rows).toHaveCount(n)
      }
      for (const name of ['idle', 'proxy', 'unpack', 'migrate', 'api']) {
        await rows.getByRole('button', { name: new RegExp('^' + name + '$', 'i') }).click()
        await expect(page.getByRole('tab', { name: new RegExp('^' + name + '$', 'i') })).toHaveAttribute(
          'aria-selected',
          'true',
        )
        await expect(page.locator('#container-evidence')).toContainText(
          /Demand and saturation|No samples for this container/,
          { timeout: 15000 },
        )
      }
      await page.getByRole('link', { name: /Forecast api/i }).click()
      for (const label of ['Namespace', 'Workload', 'Container']) {
        await page.getByRole('combobox', { name: /Forecast scope/ }).click()
        await page.getByRole('option', { name: new RegExp('^' + label) }).click()
      }
      for (const label of ['7 days', '30 days', '90 days']) {
        await page.getByRole('combobox', { name: 'Horizon' }).click()
        await page.getByRole('option', { name: label, exact: true }).click()
      }
      await page.goto(base + '/workloads?namespace=' + ns)
      for (const label of ['Multi-container', 'Init drives scheduling', 'Native sidecars', 'All templates']) {
        await page
          .locator('.MuiChip-root')
          .filter({ hasText: new RegExp('^' + label + '$') })
          .click()
        await expect(page.getByText('sizing-demo', { exact: true }).first()).toBeVisible()
      }
      await details('Reserved capacity by cluster')
      await expect(page.getByText(/team · demo-checkout/)).toBeVisible()
      const overflow = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)
      report.push({ width, errors, writes, overflow, rows: 5, filters: 11, fields: 8, scopes: 3 })
      fs.writeFileSync(out + '/sizing-browser.json', JSON.stringify(report, null, 2))
      expect(overflow).toBe(0)
      expect(writes).toEqual([])
      expect(errors).toEqual([])
      await page.close()
    }
  } finally {
    await browser.close()
  }
})().catch((e) => {
  console.error(e.message.slice(0, 450), e.stack.split('\n').slice(-1))
  process.exitCode = 1
})
