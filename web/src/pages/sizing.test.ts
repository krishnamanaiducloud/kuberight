import { describe, expect, it } from 'vitest'
import { startupPlan, combine, eligible, fit, monthly, stats, totals, type Inventory, type Row } from './sizing'
import { yamlPatch, rollbackPatch } from '../format'
import type { RecommendationRecord } from '../api'

const row = (name: string, cpu: number, memory: number, role: Row['role'] = 'regular'): Row => ({
  name,
  role,
  cpuRequestMilli: cpu,
  cpuLimitMilli: cpu * 2,
  memoryRequestBytes: memory * 2 ** 20,
  memoryLimitBytes: memory * 2 ** 21,
})
const w: Inventory = {
  id: '1',
  name: 'orders',
  namespace: 'demo',
  uid: 'uid',
  generation: 2,
  sourceSpecFingerprint: 'abc',
  kind: 'Deployment',
}
const api = row('api', 500, 512)
const side = row('log', 50, 16, 'sidecar')
const rates = { cpu: 0.045, memory: 0.006, hours: 720, currency: 'USD', source: 'manual' }
const advice = {
  kind: 'Deployment',
  workload: 'orders',
  namespace: 'demo',
  source: 'prometheus',
  container: 'api',
  currentCpuRequestMilli: 500,
  currentMemoryRequestBytes: 512 * 2 ** 20,
  currentCpuLimitMilli: 1000,
  currentMemoryLimitBytes: 1024 * 2 ** 20,
  cpuRequestMilli: 300,
  cpuLimitMilli: 700,
  memoryRequestBytes: 350 * 2 ** 20,
  memoryLimitBytes: 512 * 2 ** 20,
  assessment: { status: 'recommend' },
  dataQuality: { sufficient: true },
  memoryStatisticsBytes: { max: 400 * 2 ** 20 },
  provenance: {
    workloadUid: 'uid',
    workloadGeneration: 2,
    sourceSpecFingerprint: 'abc',
    expiresAt: '2030-01-01T00:00:00Z',
  },
} as RecommendationRecord
describe('container-first projections', () => {
  it('does not add later sidecars to earlier stages', () => {
    const x = totals({ ...w, overheadCpuMilli: 10 }, [
      api,
      row('early', 2000, 128, 'init'),
      side,
      row('late', 750, 800, 'init'),
    ])
    expect(x.cpu).toEqual({ steady: 550, effective: 2010, driver: 'early' })
    expect(x.memory.effective).toBe(816 * 2 ** 20)
    expect(x.cpuCap).toBe(4010)
  })
  it('keeps missing limits uncapped and QoS separate', () => {
    expect(totals(w, [row('idle', 0, 0)]).qos).toBe('BestEffort')
    const g = { ...api, cpuLimitMilli: 500, memoryLimitBytes: 512 * 2 ** 20 }
    expect(totals(w, [g]).qos).toBe('Guaranteed')
    expect(totals(w, [g, { ...side, cpuLimitMilli: 0 }])).toMatchObject({ cpuCap: null, qos: 'Burstable' })
  })
  it('calculates workload charge only once and keeps scaled zero', () => {
    expect(monthly(totals(w, [api]), 2, rates)).toBeCloseTo(36.72)
    expect(monthly(totals(w, [api]), 0, rates)).toBe(0)
    expect(monthly(totals(w, [api]), 1)).toBeUndefined()
  })
  it('keeps stale, changed, unsafe and unbound proposals out of totals', () => {
    expect(eligible(w, api, advice, 0)).toBe(true)
    expect(eligible(w, api, advice, Date.parse('2031-01-01'))).toBe(false)
    expect(eligible({ ...w, uid: 'new' }, api, advice, 0)).toBe(false)
    expect(eligible(w, api, { ...advice, memoryLimitBytes: 1 }, 0)).toBe(false)
    expect(eligible(w, api, { ...advice, source: 'request' }, 0)).toBe(false)
    const t = combine(w, [api, side], new Map([['api', advice]]), 0)
    expect(totals(w, t.proposed).cpu.effective).toBe(350)
    expect(t.proposed[1]).toBe(side)
  })
  it('keeps native sidecar patches in initContainers and restores removed limits', () => {
    const r = { ...advice, nativeSidecar: true, cpuLimitMilli: 0, container: 'log' }
    expect(yamlPatch([r, advice])).toContain('initContainers:')
    expect(yamlPatch([r])).toContain('cpu: null')
    expect(rollbackPatch(r)).toContain('cpu: "1"')
  })
  it('uses nearest ranks and ignores empty samples', () => {
    expect(stats([])).toBeUndefined()
    expect(stats(Array.from({ length: 100 }, (_, i) => i + 1))).toEqual({
      p50: 50,
      p90: 90,
      p95: 95,
      p99: 99,
      max: 100,
    })
  })
  it('excludes pressured and full nodes', () => {
    const n = {
      name: 'node',
      cpu: 2000,
      memory: 2 ** 32,
      pods: 3,
      maxPods: 20,
      reservedCpu: 100,
      reservedMemory: 1,
      daemonCpu: 10,
      daemonMemory: 1,
      pressure: [],
      available: true,
    }
    expect(
      fit({ ...w, nodes: [n, { ...n, pressure: ['MemoryPressure'] }, { ...n, pods: 20 }] }, totals(w, [api])),
    ).toBe(1)
  })
})

it('holds missing startup signals and preserves guaranteed pairs', () => {
  const c = { ...api, cpuLimitMilli: api.cpuRequestMilli }
  expect(startupPlan(c, 700, 0).cpu).toEqual({ request: 840, limit: 840, held: false })
  expect(startupPlan(c, 700, 0).memory.held).toBe(true)
  expect(startupPlan({ ...c, cpuLimitMilli: 0 }, 900, 0).cpu).toEqual({ request: 500, limit: 0, held: true })
  expect(startupPlan(c, 12, 100).memory.request).toBe(api.memoryRequestBytes)
})
