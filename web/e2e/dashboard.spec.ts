import AxeBuilder from '@axe-core/playwright'
import { expect, test, type Page, type TestInfo } from '@playwright/test'

const recommendationId = 'rec_0123456789abcdef0123456789abcdef'

const recommendation = {
  id: recommendationId,
  cluster: 'production-us',
  namespace: 'shop',
  kind: 'Deployment',
  workload: 'checkout',
  container: 'api',
  replicas: 3,
  cpuRequestMilli: 360,
  memoryRequestBytes: 402_653_184,
  cpuLimitMilli: 700,
  memoryLimitBytes: 536_870_912,
  currentCpuRequestMilli: 800,
  currentMemoryRequestBytes: 805_306_368,
  currentCpuLimitMilli: 1_000,
  currentMemoryLimitBytes: 1_073_741_824,
  cpuStatisticsMilli: { p50: 170, p90: 240, p95: 280, p99: 330, max: 460 },
  memoryStatisticsBytes: { p50: 220_200_960, p90: 283_115_520, p95: 304_087_040, p99: 335_544_320, max: 356_515_840 },
  confidence: 'high',
  confidenceScore: 0.94,
  risk: 'low',
  burstable: true,
  cpuThrottlingRatio: 0.02,
  cpuThrottlingPeakRatio: 0.08,
  cpuThrottlingMaxRatio: 0.42,
  cpuPressureRatio: 0.01,
  cpuPressurePeakRatio: 0.03,
  memoryPressurePeakRatio: 0.002,
  cpuLimitPinned: false,
  spikes: { classification: 'rare', count: 2, spikesPerDay: 0.3, medianDurationMinutes: 5, peakToMedian: 2.7, threshold: 380 },
  trends: {
    cpu: { slopePerDay: 2, growthPerDayPercent: 0.8, rSquared: 0.12, significant: false, projectedUplift: 0 },
    memory: { slopePerDay: 1_048_576, growthPerDayPercent: 0.4, rSquared: 0.2, significant: false, projectedUplift: 0 },
  },
  backtest: {
    cpuCurrent: { overRequest: 0, overLimit: 0, nearLimit: 0 },
    cpuRecommended: { overRequest: 0.01, overLimit: 0, nearLimit: 0 },
    memoryCurrent: { overRequest: 0, overLimit: 0, nearLimit: 0 },
    memoryRecommended: { overRequest: 0, overLimit: 0, nearLimit: 0 },
  },
  dataQuality: { cpuSampleCount: 1_980, memorySampleCount: 1_976, minimumRequired: 30, sufficient: true, issues: [] },
  estimatedCpuChangePercent: -55,
  estimatedMemoryChangePercent: -50,
  reason: 'P95 demand plus calibrated safety margins covers the observed workload.',
  warnings: [],
  applied: false,
  effectivePolicy: {
    cpuSafetyMargin: 0.2,
    memorySafetyMargin: 0.2,
    limitSafetyMargin: 0.25,
    minimumCpuMilli: 10,
    minimumMemoryBytes: 16_777_216,
    maximumCpuMilli: 1_000_000_000,
    maximumMemoryBytes: 1_099_511_627_776,
    maximumReduction: 0.5,
    minimumSamples: 30,
    highConfidenceSamples: 120,
    cpuPercentile: 0.95,
    memoryPercentile: 0.99,
  },
  createdAt: '2026-11-03T14:00:00Z',
  createdBy: 'platform-engineer',
  source: 'prometheus',
  provenance: {
    workloadUid: 'fd4f3c40-2e49-45d7-bbe8-e9f8c50b2444',
    workloadGeneration: 17,
    workloadResourceVersion: '88210',
    sourceSpecFingerprint: 'a'.repeat(64),
    queryFingerprint: 'b'.repeat(64),
    policyFingerprint: 'c'.repeat(64),
    optimizerVersion: '0.1.0-rc.4',
    observationStart: '2026-10-27T14:00:00Z',
    observationEnd: '2026-11-03T14:00:00Z',
    expiresAt: '2030-11-04T14:00:00Z',
  },
  candidates: [
    { profile: 'conservative', selected: false, cpuRequestMilli: 720, memoryRequestBytes: 536_870_912, cpuLimitMilli: 1_000, memoryLimitBytes: 805_306_368, estimatedCpuChangePercent: -10, estimatedMemoryChangePercent: -33, status: 'recommend', backtest: { cpuCurrent: {}, cpuRecommended: { overRequest: 0 }, memoryCurrent: {}, memoryRecommended: { overRequest: 0 } }, outOfSample: { performed: true, trainSamples: 1_386, testSamples: 594, cpuOverRequest: 0, memoryOverLimit: 0, passed: true, detail: '' } },
    { profile: 'balanced', selected: true, cpuRequestMilli: 360, memoryRequestBytes: 402_653_184, cpuLimitMilli: 700, memoryLimitBytes: 536_870_912, estimatedCpuChangePercent: -55, estimatedMemoryChangePercent: -50, status: 'recommend', backtest: { cpuCurrent: {}, cpuRecommended: { overRequest: 0.01 }, memoryCurrent: {}, memoryRecommended: { overRequest: 0 } }, outOfSample: { performed: true, trainSamples: 1_386, testSamples: 594, cpuOverRequest: 0.012, memoryOverLimit: 0, passed: true, detail: '' } },
    { profile: 'aggressive', selected: false, cpuRequestMilli: 330, memoryRequestBytes: 402_653_184, cpuLimitMilli: 600, memoryLimitBytes: 469_762_048, estimatedCpuChangePercent: -59, estimatedMemoryChangePercent: -50, status: 'hold', backtest: { cpuCurrent: {}, cpuRecommended: { overRequest: 0.06 }, memoryCurrent: {}, memoryRecommended: { overRequest: 0 } }, outOfSample: { performed: true, trainSamples: 1_386, testSamples: 594, cpuOverRequest: 0.071, memoryOverLimit: 0, passed: false, detail: '' } },
  ],
  reviewStatus: 'pending',
} as const

async function mockControlPlane(page: Page) {
  await page.route('**/api/v1/**', async (route) => {
    const url = new URL(route.request().url())
    let body: unknown
    switch (url.pathname) {
      case '/api/v1/version':
        body = { version: '0.1.0-rc.4', mode: 'recommend' }
        break
      case '/api/v1/overview':
        body = {
          clusters: 2,
          workloads: 148,
          mode: 'recommend',
          generatedAt: '2026-11-03T15:00:00Z',
          inventory: { available: true, source: 'kubernetes-api' },
          recommendations: { total: 34, pending: 7, approved: 22, rejected: 5, source: 'postgresql' },
          estimatedMonthlySavings: 2_480,
          currency: 'USD',
          dependencies: [],
          health: {
            available: true, pods: 412, workloadsWithPods: 140, healthyWorkloads: 131, workloadsNeedingAttention: 9, nodesWithProblems: 0,
            findings: { OOMKilled: 3, CrashLoopBackOff: 2, RepeatedRestarts: 4, InsufficientCPU: 1 },
          },
        }
        break
      case '/api/v1/recommendations':
        body = { items: [recommendation], pagination: { page: 1, pageSize: 25, total: 1 }, status: { available: true, source: 'postgresql' } }
        break
      case `/api/v1/recommendations/${recommendationId}`:
        body = recommendation
        break
      case '/api/v1/capacity':
        body = {
          status: { available: true, source: 'kubernetes-api' },
          nodes: { total: 6, schedulable: 6 },
          allocatable: { cpuMilli: 23_520, memoryBytes: 90_194_313_216 },
          current: { nodesNeeded: 6, unplacedPods: 0, cpuRequestedMilli: 18_400, memoryRequestedBytes: 38_654_705_664, noEligibleNodePods: 0, podRulePods: 0, pinnedPods: 2, unplacedWorkloads: [] },
          recommended: { nodesNeeded: 4, unplacedPods: 0, cpuRequestedMilli: 11_200, memoryRequestedBytes: 27_917_287_424, noEligibleNodePods: 0, unplacedWorkloads: [] },
          reclaimableNodes: 2,
          containersWithRecommendations: 22,
          autoscaling: { karpenter: true, clusterAutoscaler: false, nodePools: [{ name: 'default', consolidationPolicy: 'WhenEmptyOrUnderutilized', disruptionBudgets: ['10% nodes'] }], warnings: [] },
          nodeGroups: [
            { name: 'default', provider: 'karpenter', membership: 'verified', evidence: 'label karpenter.sh/nodepool', nodes: 4, schedulableNodes: 4, instanceTypes: ['m6i.xlarge'], capacityTypes: ['spot'], cpuMilli: 15_680, memoryBytes: 60_129_542_144, currentNodesNeeded: 4, recommendedNodesNeeded: 2, reclaimableNodes: 2, realization: 'Karpenter consolidates underutilized nodes in this NodePool within its disruption budgets.' },
            { name: 'shape:3920m-15360Mi', provider: 'none', membership: 'inferred', evidence: 'no node-group label; grouped by node shape', nodes: 2, schedulableNodes: 2, instanceTypes: [], capacityTypes: [], cpuMilli: 7_840, memoryBytes: 30_064_771_072, currentNodesNeeded: 2, recommendedNodesNeeded: 2, reclaimableNodes: 0, realization: 'No node group was identified for these nodes; drain and remove them manually.' },
          ],
          realization: 'Karpenter consolidates underutilized nodes automatically once the lower requests are applied.',
          evictionBlockers: ['PodDisruptionBudget payments/ledger allows no voluntary evictions; 2 pods stay on their nodes'],
          costTiers: {
            available: true, currency: 'USD', priceSource: 'configured',
            requestReduction: { monthly: 524.6, detail: 'Lower requests across every replica, priced at unit prices for 730 hours. Requests alone do not change the bill.' },
            feasibleNodeSavings: { nodes: 2, monthly: 321.2, detail: 'The allocatable CPU and memory of the nodes the packing frees, after node-group minimums.' },
            billing: { measured: false, detail: 'Cloud billing is not ingested.' },
          },
          assumptions: ['Pods are packed by requests with first-fit-decreasing onto existing node shapes, largest first.'],
        }
        break
      case '/api/v1/settings/integrations':
        body = {
          items: [
            { name: 'Kubernetes inventory', configured: true, healthy: true, critical: true, detail: 'reading live workload inventory' },
            { name: 'Recommendation store', configured: true, healthy: true, critical: true, detail: 'in-process store is ready; data is lost on restart and not shared between replicas' },
            { name: 'Prometheus', configured: false, healthy: false, critical: false, detail: 'KUBERIGHT_PROMETHEUS_URL is not set and no cluster monitoring stack was found' },
            { name: 'Forecasting', configured: true, healthy: false, critical: false, state: 'insufficient_data', detail: 'built-in engine is loaded, but there is no usage history to forecast from: Prometheus is disabled' },
            { name: 'Cost model', configured: false, healthy: false, critical: false, detail: 'unit prices are not configured; savings are not estimated' },
            { name: 'GitOps', configured: true, healthy: true, critical: false, detail: 'export approved recommendations as strategic-merge patches for Argo CD, Flux, or kubectl; set gitops.provider to open pull requests' },
            { name: 'Webhooks', configured: false, healthy: false, critical: false, detail: 'KUBERIGHT_WEBHOOK_URL is not set' },
            { name: 'Latency correlation', configured: false, healthy: false, critical: false, detail: 'KUBERIGHT_LATENCY_QUERY is not set' },
            { name: 'Recommendation metrics', configured: false, healthy: false, critical: false, detail: 'KUBERIGHT_EXPORT_RECOMMENDATION_METRICS is not enabled' },
          ],
          status: { available: true, source: 'runtime_configuration' },
        }
        break
      default:
        body = { items: [], pagination: { page: 1, pageSize: 25, total: 0 }, status: { available: true, source: 'browser-smoke' } }
    }
    await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(body) })
  })
}

function captureRuntimeFailures(page: Page) {
  const failures: string[] = []
  page.on('console', (message) => {
    if (message.type() === 'error') failures.push(`console: ${message.text()}`)
  })
  page.on('pageerror', (error) => failures.push(`page: ${error.message}`))
  return failures
}

async function expectNoSeriousAccessibilityViolations(page: Page) {
  const result = await new AxeBuilder({ page })
    .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'])
    .analyze()
  const blocking = result.violations.filter((violation) => ['critical', 'serious'].includes(violation.impact ?? ''))
  expect(blocking, JSON.stringify(blocking, null, 2)).toEqual([])
}

async function expectNoHorizontalOverflow(page: Page) {
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
  expect(overflow, 'page must not scroll horizontally').toBeLessThanOrEqual(1)
}

async function attachScreenshot(page: Page, testInfo: TestInfo, name: string) {
  await testInfo.attach(name, { body: await page.screenshot({ fullPage: true }), contentType: 'image/png' })
}

test.beforeEach(async ({ page }) => {
  await mockControlPlane(page)
})

test('opens on CPU recommendations', async ({ page }) => {
  const failures = captureRuntimeFailures(page)
  await page.goto('/')
  await expect(page).toHaveURL(/\/recommendations\/cpu$/)
  await expect(page.getByRole('heading', { level: 1, name: 'CPU recommendations' })).toBeVisible()
  expect(failures).toEqual([])
})

test('renders verified fleet posture without browser or accessibility failures', async ({ page }, testInfo) => {
  const failures = captureRuntimeFailures(page)
  await page.goto('/overview')
  await expect(page.getByRole('heading', { level: 1, name: 'Rightsize with evidence, not instinct.' })).toBeVisible()
  await expect(page.getByText('148')).toBeVisible()
  await expect(page.getByText('7')).toBeVisible()
  const health = page.getByRole('region', { name: 'Workload health' })
  await expect(health.getByText('131 of 140')).toBeVisible()
  await expect(health.getByText('412')).toBeVisible()
  await expect(health.getByText('6', { exact: true })).toBeVisible()
  await expectNoSeriousAccessibilityViolations(page)
  await attachScreenshot(page, testInfo, 'overview')
  expect(failures).toEqual([])
})

test('opens a recommendation and exposes provenance and uncertainty evidence', async ({ page }, testInfo) => {
  const failures = captureRuntimeFailures(page)
  await page.goto('/recommendations/cpu?scope=all')
  await expect(page.getByRole('heading', { level: 1, name: 'CPU recommendations' })).toBeVisible()
  const workload = page.getByText('checkout', { exact: true })
  await expect(workload).toHaveCount(1)
  await workload.click()
  await expect(page.getByRole('heading', { name: 'Recommendation decision' })).toBeVisible()
  await expect(page.getByRole('dialog').getByText('Evidence valid')).toBeVisible()
  await expect(page.getByText('CPU throttled 2.0% · P95 8.0% · maximum 42.0%')).toBeVisible()
  await expect(page.getByText('CPU waiting 1.0% · P95 3.0%')).toBeVisible()
  await expect(page.getByText('Memory stalled P95 0.2%')).toBeVisible()
  const alternatives = page.getByRole('table', { name: 'Alternative configurations by profile' })
  await expect(alternatives.getByText('Recommended')).toBeVisible()
  await expect(alternatives.getByText('7.1%')).toBeVisible()
  await expect(page.getByText('Rare spikes')).toBeVisible()
  await expectNoSeriousAccessibilityViolations(page)
  await attachScreenshot(page, testInfo, 'recommendation-evidence')
  expect(failures).toEqual([])
})

test('shows node impact per node group with membership evidence', async ({ page }, testInfo) => {
  const failures = captureRuntimeFailures(page)
  await page.goto('/efficiency')
  const groups = page.getByRole('table', { name: 'Node impact by node group' })
  await expect(groups).toBeVisible()
  await expect(groups.getByText('Karpenter NodePool · m6i.xlarge · spot')).toBeVisible()
  await expect(groups.getByText('4 → 2')).toBeVisible()
  await expect(groups.getByText('Inferred')).toBeVisible()
  await expect(page.getByText('2 pods stay on their nodes because a PodDisruptionBudget allows no evictions', { exact: false })).toBeVisible()
  await expect(page.getByText('PodDisruptionBudget payments/ledger allows no voluntary evictions; 2 pods stay on their nodes.')).toBeVisible()
  const tiers = page.getByLabel('Savings by evidence')
  await expect(tiers.getByText('Feasible from removing 2 nodes')).toBeVisible()
  await expect(tiers.getByText('$321.20/month')).toBeVisible()
  await expect(tiers.getByText('Not measured')).toBeVisible()
  await expectNoSeriousAccessibilityViolations(page)
  await attachScreenshot(page, testInfo, 'node-groups')
  expect(failures).toEqual([])
})

test('keeps primary navigation usable at desktop and mobile widths', async ({ page }) => {
  const failures = captureRuntimeFailures(page)
  await page.goto('/')
  const navigation = page.getByRole('navigation', { name: 'Primary navigation' })
  if (!await navigation.isVisible()) {
    await page.getByRole('button', { name: 'Open navigation' }).click()
  }
  await expect(navigation).toBeVisible()
  await page.getByRole('link', { name: 'CPU hotspots' }).click()
  await expect(page.getByRole('heading', { level: 1, name: 'CPU hotspots' })).toBeVisible()
  expect(failures).toEqual([])
})

test('opens every primary navigation item at desktop and mobile widths', async ({ page }) => {
  const failures = captureRuntimeFailures(page)
  const destinations = [
    ['Overview', '/overview'],
    ['Efficiency', '/efficiency'],
    ['CPU hotspots', '/hotspots'],
    ['Workload health', '/health'],
    ['Clusters', '/clusters'],
    ['Namespaces', '/namespaces'],
    ['Workloads', '/workloads'],
    ['Utilization', '/utilization'],
    ['Correlation analysis', '/correlation'],
    ['CPU recommendations', '/recommendations/cpu'],
    ['Memory recommendations', '/recommendations/memory'],
    ['Approvals', '/approvals'],
    ['Fleet operations', '/fleet'],
    ['Savings', '/savings'],
    ['Forecasting', '/forecasting'],
    ['Autoscalers', '/autoscalers'],
    ['Policies', '/policies'],
    ['GitOps changes', '/gitops'],
    ['Audit history', '/audit'],
    ['Integrations', '/settings'],
  ] as const

  await page.goto('/overview')
  const navigation = page.getByRole('navigation', { name: 'Primary navigation' })
  for (const [label, path] of destinations) {
    if (!await navigation.isVisible()) await page.getByRole('button', { name: 'Open navigation' }).click()
    const link = navigation.getByRole('link', { name: label, exact: true })
    await expect(link).toBeVisible()
    await link.click()
    await expect(page).toHaveURL(new RegExp(`${path.replaceAll('/', '\\/')}($|\\?)`))
    await expect(page.getByRole('heading', { level: 1 })).toBeVisible()
  }

  expect(failures).toEqual([])
})

test('queues a fleet scan with the selected evidence window and retry limit', async ({ page }) => {
  let submitted: Record<string, unknown> | undefined
  await page.route('**/api/v1/fleet/scans**', async (route) => {
    if (route.request().method() !== 'POST') {
      await route.fallback()
      return
    }
    submitted = JSON.parse(route.request().postData() ?? '{}') as Record<string, unknown>
    await route.fulfill({ json: {
      id: 'scan_test', scheduledFor: '2026-11-03T15:00:00Z', scope: submitted.scope, windowSeconds: submitted.windowSeconds,
      status: 'queued', expected: 0, processed: 0, succeeded: 0, failed: 0, attempt: 1, maxAttempts: submitted.maxAttempts,
    } })
  })

  await page.goto('/fleet')
  await page.getByRole('button', { name: 'New scan' }).click()
  const dialog = page.getByRole('dialog', { name: 'Queue an evidence scan' })
  await expect(dialog).toBeVisible()
  await dialog.getByRole('combobox', { name: 'Evidence window' }).click()
  await page.getByRole('option', { name: '3 days' }).click()
  await dialog.getByRole('combobox', { name: 'Maximum attempts' }).click()
  await page.getByRole('option', { name: '2', exact: true }).click()
  await dialog.getByRole('button', { name: 'Queue scan' }).click()
  await expect.poll(() => submitted).toBeDefined()
  expect(submitted).toMatchObject({ scope: {}, windowSeconds: 3 * 86_400, maxAttempts: 2 })
  await expect(dialog).toHaveCount(0)
})

test('cancels and resumes a fleet scan through its lifecycle actions', async ({ page }) => {
  let status = 'queued'
  const actions: string[] = []
  const scan = () => ({
    id: 'scan_lifecycle', scheduledFor: '2026-11-03T15:00:00Z', scope: {}, windowSeconds: 86_400,
    status, expected: 1, processed: 0, succeeded: 0, failed: 0, attempt: 1, maxAttempts: 3,
  })
  await page.route('**/api/v1/fleet/scans?*', (route) => route.fulfill({ json: {
    items: [scan()], pagination: { page: 1, pageSize: 100, total: 1 }, status: { available: true },
  } }))
  await page.route('**/api/v1/fleet/scans/scan_lifecycle/*', async (route) => {
    const action = route.request().url().split('/').at(-1) ?? ''
    actions.push(action)
    status = action === 'cancel' ? 'canceled' : 'queued'
    await route.fulfill({ json: scan() })
  })
  await page.goto('/fleet')
  const history = page.getByRole('table', { name: 'Fleet scan history' })
  await expect(history.getByRole('button', { name: 'Cancel' })).toBeVisible()
  await history.getByRole('button', { name: 'Cancel' }).click()
  await expect(history.getByRole('button', { name: 'Resume' })).toBeVisible()
  await history.getByRole('button', { name: 'Resume' }).click()
  await expect(history.getByRole('button', { name: 'Cancel' })).toBeVisible()
  expect(actions).toEqual(['cancel', 'resume'])
})

test('creates, edits, and deletes a persistent policy', async ({ page }) => {
  const policy = {
    cpuSafetyMargin: 0.3, memorySafetyMargin: 0.25, limitSafetyMargin: 0.5, minimumCpuMilli: 50, minimumMemoryBytes: 67_108_864,
    maximumCpuMilli: 1_000_000, maximumMemoryBytes: 1_099_511_627_776, maximumReduction: 0.2, minimumSamples: 30, highConfidenceSamples: 500,
    cpuPercentile: 0.95, memoryPercentile: 0.99, cooldownHours: 24, requiredObservations: 1, minimumChangeRatio: 0.05,
  }
  let saved: Record<string, unknown> | undefined
  const calls: string[] = []
  const builtIn = { name: 'balanced', builtIn: true, default: true, description: 'Default safe profile.', policy }
  await page.route('**/api/v1/policies**', async (route) => {
    const request = route.request()
    const url = new URL(request.url())
    if (request.method() === 'GET' && url.pathname === '/api/v1/policies') {
      await route.fulfill({ json: { items: [builtIn, ...(saved ? [saved] : [])] } })
      return
    }
    if (request.method() === 'POST' && url.pathname === '/api/v1/policies') {
      const body = JSON.parse(request.postData() ?? '{}') as Record<string, unknown>
      calls.push('create')
      saved = { ...body, id: 'pol_browser', builtIn: false, version: 1, updatedAt: '2026-11-03T15:00:00Z', updatedBy: 'tester' }
      await route.fulfill({ json: saved })
      return
    }
    if (request.method() === 'PUT' && url.pathname === '/api/v1/policies/pol_browser') {
      const body = JSON.parse(request.postData() ?? '{}') as Record<string, unknown>
      calls.push('edit')
      saved = { ...saved, ...body, version: 2, updatedAt: '2026-11-03T15:01:00Z', updatedBy: 'tester' }
      await route.fulfill({ json: saved })
      return
    }
    if (request.method() === 'DELETE' && url.pathname === '/api/v1/policies/pol_browser') {
      calls.push('delete')
      saved = undefined
      await route.fulfill({ json: {} })
      return
    }
    await route.fallback()
  })

  await page.goto('/policies')
  await page.getByRole('button', { name: 'New policy' }).click()
  const create = page.getByRole('dialog', { name: 'New policy' })
  await create.getByRole('textbox', { name: 'Name' }).fill('browser-policy')
  await create.getByRole('combobox', { name: 'Applies to' }).click()
  await page.getByRole('option', { name: 'Every workload' }).click()
  await create.getByRole('button', { name: 'Create' }).click()
  const table = page.getByRole('table', { name: 'Policies' })
  const row = table.getByRole('row', { name: /browser-policy/ })
  await expect(row).toBeVisible()

  await row.getByRole('button', { name: 'Edit' }).click()
  const edit = page.getByRole('dialog', { name: 'Edit browser-policy' })
  await edit.getByRole('textbox', { name: 'Description' }).fill('Reviewed from browser coverage.')
  await edit.getByRole('button', { name: 'Save' }).click()
  await expect(table.getByText('Reviewed from browser coverage.')).toBeVisible()

  await row.getByRole('button', { name: 'Delete' }).click()
  const confirmation = page.getByRole('dialog', { name: 'Delete browser-policy?' })
  await confirmation.getByRole('button', { name: 'Delete' }).click()
  await expect(page.getByText(/No persisted policies/)).toBeVisible()
  expect(calls).toEqual(['create', 'edit', 'delete'])
})

test('forecasts the selected resource for a workload container and horizon', async ({ page }) => {
  let submitted: Record<string, unknown> | undefined
  await page.route('**/api/v1/namespaces?*', (route) => route.fulfill({ json: {
    items: [{ name: 'shop' }], pagination: { page: 1, pageSize: 200, total: 1 }, status: { available: true },
  } }))
  await page.route('**/api/v1/workloads?*', (route) => route.fulfill({ json: {
    items: [{ id: 'shop/Deployment/checkout', namespace: 'shop', kind: 'Deployment', name: 'checkout', containers: [{ name: 'api' }, { name: 'sidecar' }] }],
    pagination: { page: 1, pageSize: 200, total: 1 }, status: { available: true },
  } }))
  await page.route('**/api/v1/forecasts', async (route) => {
    submitted = JSON.parse(route.request().postData() ?? '{}') as Record<string, unknown>
    await route.fulfill({ json: {
      resource: 'memory', unit: 'bytes', step: '1h',
      history: [{ timestamp: '2026-11-03T13:00:00Z', value: 64 }, { timestamp: '2026-11-03T14:00:00Z', value: 72 }],
      forecast: [{ timestamp: '2026-11-03T15:00:00Z', value: 80, lower: 70, upper: 90 }],
      confidenceLevel: 0.95, warning: 'Advisory forecast.',
      evidence: { observedPoints: 2, expectedPoints: 336, missingSlots: 334, contiguousPoints: 2,
        minimumSelectionSamples: 216, minimumCalibrationSamples: 576, selectionFolds: 0, calibrationFolds: 0, evaluationFolds: 0 },
      diagnostics: { model: 'fixture-model', modelVersion: 'test', fallbackUsed: false, fallbackReasons: [], confidence: 0.3, warning: '',
        dataQuality: { observed: 56, samples: 60, interpolated: 4, dropped: 0, offGrid: 2, merged: 0 },
        validation: { partialSelectionFolds: 2, selectionTargets: 22 } },
    } })
  })

  await page.goto('/forecasting')
  const forecast = page.getByRole('button', { name: 'Forecast' })
  await expect(forecast).toBeDisabled()
  const namespace = page.getByRole('combobox', { name: 'Namespace' })
  await namespace.click()
  await page.getByRole('option', { name: 'shop' }).click()
  const workload = page.getByRole('combobox', { name: 'Workload' })
  await workload.fill('checkout')
  await page.getByRole('option', { name: 'shop / Deployment / checkout' }).click()
  await page.getByRole('combobox', { name: 'Container' }).click()
  await page.getByRole('option', { name: 'sidecar' }).click()
  await page.getByRole('button', { name: 'Memory' }).click()
  await page.getByRole('combobox', { name: 'Horizon' }).click()
  await page.getByRole('option', { name: '72 hours' }).click()
  await forecast.click()
  await expect.poll(() => submitted).toBeDefined()
  expect(submitted).toMatchObject({ namespace: 'shop', kind: 'Deployment', workload: 'checkout', container: 'sidecar', resource: 'memory', horizon: 72, step: '1h' })
  await expect(page.getByRole('heading', { name: 'Memory forecast' })).toBeVisible()
  await expect(page.getByText('Model: fixture-model')).toBeVisible()
  await expect(page.getByText(/The recent history cannot establish interval calibration/)).toBeVisible()
  await expect(page.getByText(/334 missing/)).toBeVisible()
  await expect(page.getByText('Insufficient evidence for capacity changes')).toBeVisible()
  await expect(page.getByText(/56 of 60 slots measured/)).toBeVisible()
  await expect(page.getByText(/2 incomplete comparison windows/)).toBeVisible()
  await expect(page.getByText('Confidence 30%')).toBeVisible()
  for (const [label, horizon, step] of [['3 minutes (1 min steps)', 3, '1m'], ['10 minutes (1 min steps)', 10, '1m'], ['30 minutes (1 min steps)', 30, '1m'], ['60 minutes (1 min steps)', 60, '1m'], ['6 hours (5 min steps)', 72, '5m'], ['12 hours (5 min steps)', 144, '5m'], ['24 hours (5 min steps)', 288, '5m'], ['15 minutes', 1, '15m'], ['30 minutes', 2, '15m'], ['1 hour', 1, '1h']] as const) {
    await page.getByRole('combobox', { name: 'Horizon' }).click()
    await page.getByRole('option', { name: label, exact: true }).click()
    await forecast.click()
    await expect.poll(() => submitted).toMatchObject({ horizon, step, resource: 'memory' })
    await expect(page.getByRole('heading', { name: 'Memory forecast' })).toBeVisible()
  }
})

test('previews a selected container and saves its recommendation only on confirmation', async ({ page }) => {
  const requests: Array<{ body: Record<string, unknown>; method: string; key?: string }> = []
  const nextPreview = Promise.withResolvers<void>()
  const saved = Promise.withResolvers<void>()
  const sidecar = { ...recommendation, container: 'sidecar', reason: 'Sidecar evidence' }
  await page.route(`**/api/v1/recommendations/${recommendationId}`, (route) => route.fulfill({ json: sidecar }))
  await page.route('**/api/v1/namespaces?*', (route) => route.fulfill({ json: {
    items: [{ name: 'shop' }], pagination: { page: 1, pageSize: 200, total: 1 }, status: { available: true },
  } }))
  await page.route('**/api/v1/workloads?*', (route) => route.fulfill({ json: {
    items: [{ id: 'shop/Deployment/checkout', namespace: 'shop', kind: 'Deployment', name: 'checkout', containers: [{ name: 'api' }, { name: 'sidecar' }] }],
    pagination: { page: 1, pageSize: 200, total: 1 }, status: { available: true },
  } }))
  await page.route('**/api/v1/recommendations:generate', async (route) => {
    const body = JSON.parse(route.request().postData() ?? '{}') as Record<string, unknown>
    requests.push({ body, method: route.request().method(), key: route.request().headers()['idempotency-key'] })
    if (body.dryRun === true) {
      if (body.container === 'sidecar') await nextPreview.promise
      await route.fulfill({ json: {
        dryRun: true, recommendation: body.container === 'sidecar' ? sidecar : recommendation, source: 'prometheus', window: '168h0m0s', step: '5m0s',
        events: { available: true, restarts: 0, oomKills: 0, throttlingAvailable: true, throttlingRatio: 0.02, throttlingPeakRatio: 0.08 },
      } })
      return
    }
    await saved.promise
    await route.fulfill({ json: sidecar })
  })

  await page.goto('/recommendations/cpu')
  await page.getByRole('button', { name: 'Generate' }).click()
  const dialog = page.getByRole('dialog', { name: 'Generate a recommendation' })
  await expect(dialog.getByRole('button', { name: 'Save recommendation' })).toBeDisabled()
  await dialog.getByRole('combobox', { name: 'Namespace' }).click()
  await page.getByRole('option', { name: 'shop' }).click()
  const workload = dialog.getByRole('combobox', { name: 'Workload' })
  await workload.fill('checkout')
  await page.getByRole('option', { name: 'shop / Deployment / checkout' }).click()
  const save = dialog.getByRole('button', { name: 'Save recommendation' })
  await expect(dialog.getByText(/P95 demand plus calibrated/)).toBeVisible()
  await expect(save).toBeEnabled()
  await dialog.getByRole('combobox', { name: 'Container' }).click()
  await page.getByRole('option', { name: 'sidecar' }).click()
  await expect.poll(() => requests.some(({ body }) => body.dryRun === true && body.container === 'sidecar')).toBe(true)
  await expect(save).toBeDisabled()
  await expect(dialog.getByText(/P95 demand plus calibrated/)).toHaveCount(0)
  nextPreview.resolve()
  await expect(dialog.getByText(/Sidecar evidence/)).toBeVisible()
  await expect(save).toBeEnabled()
  expect(requests.filter(({ body }) => body.dryRun !== true)).toHaveLength(0)
  await save.click()
  await expect.poll(() => requests.filter(({ body }) => body.dryRun !== true)).toHaveLength(1)
  expect(requests.at(-1)).toMatchObject({ method: 'POST', body: { namespace: 'shop', kind: 'Deployment', workload: 'checkout', container: 'sidecar', window: '168h', profile: 'balanced' } })
  expect(requests.at(-1)?.key).toMatch(/^ui-/)
  await expect(save).toBeDisabled()
  await expect(dialog.getByRole('button', { name: 'Cancel' })).toBeDisabled()
  await page.keyboard.press('Escape')
  await expect(dialog).toBeVisible()
  saved.resolve()
  await expect(page).toHaveURL(new RegExp(`recommendation=${recommendationId}`))
  await expect(page.getByRole('heading', { name: 'Recommendation decision' })).toBeVisible()
})

test('changes the efficiency usage window and refetches the matching data', async ({ page }) => {
  const requests: URL[] = []
  page.on('request', (request) => {
    const url = new URL(request.url())
    if (url.pathname === '/api/v1/efficiency') requests.push(url)
  })
  await page.goto('/efficiency')
  await expect.poll(() => requests.some((url) => url.searchParams.get('window') === '24h')).toBe(true)
  await page.getByRole('combobox', { name: 'Usage window' }).click()
  await page.getByRole('option', { name: '7 days' }).click()
  await expect.poll(() => requests.some((url) => url.searchParams.get('window') === '168h')).toBe(true)
})

test('applies all-visible scope and hotspot time-window filters', async ({ page }) => {
  const requests: URL[] = []
  page.on('request', (request) => {
    const url = new URL(request.url())
    if (url.pathname === '/api/v1/hotspots') requests.push(url)
  })
  await page.goto('/hotspots')
  await page.getByRole('button', { name: 'All visible' }).click()
  await expect.poll(() => requests.some((url) => url.searchParams.get('window') === '24h' && !url.searchParams.has('namespace'))).toBe(true)
  await expect(page).toHaveURL(/scope=all/)
  await page.getByRole('combobox', { name: 'Window' }).click()
  await page.getByRole('option', { name: '7 days' }).click()
  await expect.poll(() => requests.some((url) => url.searchParams.get('window') === '168h' && !url.searchParams.has('namespace'))).toBe(true)
  await expect(page).toHaveURL(/scope=all.*window=168h/)
})

test('switches every review-status tab and loads the matching approval queue', async ({ page }) => {
  const failures = captureRuntimeFailures(page)
  const requests: URL[] = []
  page.on('request', (request) => {
    const url = new URL(request.url())
    if (url.pathname === '/api/v1/approvals') requests.push(url)
  })

  await page.goto('/approvals?namespace=shop')
  const tabs = [
    ['Awaiting review', 'pending'],
    ['Approved', 'approved'],
    ['Rejected', 'rejected'],
    ['All', 'all'],
  ] as const

  for (const [label, status] of tabs) {
    const tab = page.getByRole('tab', { name: label })
    await tab.click()
    await expect(tab).toHaveAttribute('aria-selected', 'true')
    await expect.poll(() => requests.some((url) => url.searchParams.get('reviewStatus') === status)).toBe(true)
  }

  expect(failures).toEqual([])
})

test('approves selected evidence-backed recommendations without changing workloads', async ({ page }) => {
  const failures = captureRuntimeFailures(page)
  const reviewRequests: Array<{ url: URL; method: string; body: string | null }> = []
  await page.route('**/api/v1/approvals?*', (route) => route.fulfill({
    json: { items: [recommendation], pagination: { page: 1, pageSize: 25, total: 1 }, status: { available: true, source: 'postgresql' } },
  }))
  page.on('request', (request) => {
    const url = new URL(request.url())
    if (url.pathname.includes('/review')) reviewRequests.push({ url, method: request.method(), body: request.postData() })
  })
  await page.route(`**/api/v1/recommendations/${recommendationId}/review`, (route) => route.fulfill({ json: { ...recommendation, reviewStatus: 'approved' } }))

  await page.goto('/approvals?namespace=shop')
  const select = page.getByRole('checkbox', { name: 'Select checkout' })
  await expect(select).toBeEnabled()
  await select.check()
  await page.getByRole('button', { name: 'Approve selected' }).click()
  await expect(page.getByRole('alert').filter({ hasText: '1 recommendation reviewed.' })).toBeVisible()

  expect(reviewRequests).toHaveLength(1)
  expect(reviewRequests[0].method).toBe('POST')
  expect(reviewRequests[0].url.pathname).toBe(`/api/v1/recommendations/${recommendationId}/review`)
  expect(JSON.parse(reviewRequests[0].body ?? '{}')).toEqual({ decision: 'approve', comment: '' })
  expect(reviewRequests.some(({ method }) => ['PATCH', 'PUT', 'DELETE'].includes(method))).toBe(false)
  expect(failures).toEqual([])
})

test('requires a rejection reason and records it in the review action', async ({ page }) => {
  const failures = captureRuntimeFailures(page)
  const reviewRequests: Array<{ url: URL; method: string; body: string | null }> = []
  await page.route('**/api/v1/approvals?*', (route) => route.fulfill({
    json: { items: [recommendation], pagination: { page: 1, pageSize: 25, total: 1 }, status: { available: true, source: 'postgresql' } },
  }))
  page.on('request', (request) => {
    const url = new URL(request.url())
    if (url.pathname.includes('/review')) reviewRequests.push({ url, method: request.method(), body: request.postData() })
  })
  await page.route(`**/api/v1/recommendations/${recommendationId}/review`, (route) => route.fulfill({ json: { ...recommendation, reviewStatus: 'rejected' } }))

  await page.goto('/approvals?namespace=shop')
  await page.getByRole('checkbox', { name: 'Select checkout' }).check()
  await page.getByRole('button', { name: 'Reject selected' }).click()
  const dialog = page.getByRole('dialog')
  const reject = dialog.getByRole('button', { name: 'Reject', exact: true })
  await expect(reject).toBeDisabled()
  await dialog.getByRole('textbox', { name: 'Reason' }).fill('Insufficient owner context')
  await expect(reject).toBeEnabled()
  await reject.click()
  await expect(page.getByRole('alert').filter({ hasText: '1 recommendation reviewed.' })).toBeVisible()

  expect(reviewRequests).toHaveLength(1)
  expect(reviewRequests[0].method).toBe('POST')
  expect(JSON.parse(reviewRequests[0].body ?? '{}')).toEqual({ decision: 'reject', comment: 'Insufficient owner context' })
  expect(failures).toEqual([])
})

test('switches workload container tabs and preserves the active container in the URL', async ({ page }) => {
  const failures = captureRuntimeFailures(page)
  const signalRequests: URL[] = []
  page.on('request', (request) => {
    const url = new URL(request.url())
    if (url.pathname === '/api/v1/metrics/signals') signalRequests.push(url)
  })
  await page.route('**/api/v1/workloads?**', (route) => route.fulfill({
    json: {
      items: [{
        id: 'shop/Deployment/checkout', namespace: 'shop', kind: 'Deployment', name: 'checkout',
        desiredReplicas: 2, readyReplicas: 2, health: 'healthy',
        containers: [
          { name: 'api', cpuRequestMilli: 500, memoryRequestBytes: 268_435_456, cpuLimitMilli: 1_000, memoryLimitBytes: 536_870_912 },
          { name: 'sidecar', cpuRequestMilli: 100, memoryRequestBytes: 67_108_864, cpuLimitMilli: 200, memoryLimitBytes: 134_217_728 },
        ],
      }],
      pagination: { page: 1, pageSize: 200, total: 1 },
      status: { available: true, source: 'kubernetes-api' },
    },
  }))

  await page.goto('/workloads/shop/Deployment/checkout?container=api')
  await expect(page.getByRole('heading', { level: 1, name: 'checkout' })).toBeVisible()
  const apiTab = page.getByRole('tab', { name: 'api' })
  const sidecarTab = page.getByRole('tab', { name: 'sidecar' })
  await expect(apiTab).toHaveAttribute('aria-selected', 'true')
  await sidecarTab.click()
  await expect(sidecarTab).toHaveAttribute('aria-selected', 'true')
  await expect(page).toHaveURL(/container=sidecar/)
  await expect.poll(() => signalRequests.some((url) => url.searchParams.get('container') === 'sidecar')).toBe(true)
  await page.reload()
  await expect(page.getByRole('tab', { name: 'sidecar' })).toHaveAttribute('aria-selected', 'true')
  expect(failures).toEqual([])
})

// Every primary view, audited against WCAG 2.0/2.1 A and AA at desktop and
// mobile widths with the mocked control plane.
const auditedRoutes = ['/overview', '/efficiency', '/hotspots', '/health', '/clusters', '/namespaces', '/workloads', '/utilization', '/correlation',
  '/recommendations/cpu', '/recommendations/memory', '/approvals', '/fleet', '/savings', '/forecasting',
  '/autoscalers', '/policies', '/gitops', '/audit', '/settings']

for (const route of auditedRoutes) {
  test(`has no serious accessibility violations on ${route}`, async ({ page }, testInfo) => {
    const failures = captureRuntimeFailures(page)
    await page.goto(route)
    await expect(page.getByRole('heading', { level: 1 })).toBeVisible()
    await page.waitForLoadState('networkidle')
    await expectNoHorizontalOverflow(page)
    await expectNoSeriousAccessibilityViolations(page)
    await attachScreenshot(page, testInfo, `route-${route.slice(1).replaceAll('/', '-')}`)
    expect(failures).toEqual([])
  })
}
