import type { ContainerSpec, RecommendationRecord, WorkloadRecord } from '../api'
import { recommendationEvidenceState } from '../components/recommendationEvidenceState'

export type Row = ContainerSpec & { role: 'regular' | 'sidecar' | 'init' }
export type Rates = { cpu: number; memory: number; hours: number; currency: string; source: string }
type Node = {
  name: string
  cpu: number
  memory: number
  reservedCpu: number
  reservedMemory: number
  daemonCpu: number
  daemonMemory: number
  maxPods: number
  pods: number
  pressure: string[]
  available: boolean
}
type Pod = {
  name: string
  node: string
  phase: string
  reason?: string
  qos: string
  cpu: number
  memory: number
  containers: Array<{
    name: string
    role: string
    cpu: number
    memory: number
    cpuLimit: number
    memoryLimit: number
    ready: boolean
    restarts: number
    reason?: string
    seconds?: number
  }>
}
export type Inventory = WorkloadRecord & {
  uid?: string
  generation?: number
  sourceSpecFingerprint?: string
  desiredReplicas?: number
  cluster?: string
  team?: string
  initContainers?: Array<ContainerSpec & { sidecar?: boolean }> | null
  overheadCpuMilli?: number
  overheadMemoryBytes?: number
  podBudget?: boolean
  effectiveCpuMilli?: number
  effectiveMemoryBytes?: number
  rates?: Rates
  pods?: Pod[]
  nodeDemand?: Record<string, { cpu?: number; memory?: number }>
  nodes?: Node[]
  resizeApi?: boolean
  serverVersion?: string
  schedule?: string
  durationSeconds?: number
}

export const rowsFor = (w: Inventory): Row[] => [
  ...(w.containers ?? []).map((c) => ({ ...c, role: 'regular' as const })),
  ...(w.initContainers ?? []).map((c) => ({ ...c, role: c.sidecar ? ('sidecar' as const) : ('init' as const) })),
]

export function eligible(w: Inventory, c: Row, r: RecommendationRecord | undefined, now: number) {
  if (
    !r ||
    w.podBudget ||
    r.source !== 'prometheus' ||
    r.reviewStatus === 'rejected' ||
    r.assessment?.status !== 'recommend' ||
    !r.dataQuality.sufficient ||
    !recommendationEvidenceState(r, now).canApprove
  )
    return false
  return (
    r.namespace === w.namespace &&
    r.kind === w.kind &&
    r.workload === w.name &&
    r.container === c.name &&
    (!w.cluster || r.cluster === w.cluster) &&
    r.provenance?.workloadUid === w.uid &&
    r.provenance?.workloadGeneration === w.generation &&
    r.provenance?.sourceSpecFingerprint === w.sourceSpecFingerprint &&
    c.role !== 'init' &&
    Boolean(r.nativeSidecar) === (c.role === 'sidecar') &&
    c.cpuRequestMilli === r.currentCpuRequestMilli &&
    c.cpuLimitMilli === r.currentCpuLimitMilli &&
    c.memoryRequestBytes === r.currentMemoryRequestBytes &&
    c.memoryLimitBytes === r.currentMemoryLimitBytes &&
    (!r.memoryLimitBytes || r.memoryLimitBytes >= r.memoryStatisticsBytes.max)
  )
}

export function combine(w: Inventory, rows: Row[], latest: Map<string, RecommendationRecord>, now: number) {
  const proposed = rows.map((c) => {
    const r = latest.get(c.name)
    return r && eligible(w, c, r, now)
      ? {
          ...c,
          cpuRequestMilli: r.cpuRequestMilli,
          memoryRequestBytes: r.memoryRequestBytes,
          cpuLimitMilli: r.cpuLimitMilli,
          memoryLimitBytes: r.memoryLimitBytes,
        }
      : c
  })
  const blocked = totals(w, rows).qos !== totals(w, proposed).qos
  return { blocked, proposed: blocked ? rows : proposed }
}

// Kubernetes scheduling uses independent maxima. Only native sidecars that
// started earlier overlap each one-shot init container.
export function totals(w: Inventory, rows: Row[]) {
  function phase(
    field: 'cpuRequestMilli' | 'memoryRequestBytes' | 'cpuLimitMilli' | 'memoryLimitBytes',
    overhead: number,
  ) {
    let steady = 0,
      started = 0,
      peak = 0,
      driver = ''
    for (const c of rows) {
      const value = c[field]
      if (c.role !== 'init') steady += value
      if (c.role === 'sidecar') started += value
      if (c.role === 'init' && value + started > peak) {
        peak = value + started
        driver = c.name
      }
    }
    return { steady, effective: Math.max(steady, peak) + overhead, driver: peak > steady ? driver : '' }
  }
  const cpu = phase('cpuRequestMilli', w.overheadCpuMilli ?? 0)
  const memory = phase('memoryRequestBytes', w.overheadMemoryBytes ?? 0)
  if (w.podBudget) {
    cpu.effective = w.effectiveCpuMilli ?? cpu.effective
    memory.effective = w.effectiveMemoryBytes ?? memory.effective
  }
  const cpuCap = rows.every((c) => c.cpuLimitMilli > 0)
    ? phase('cpuLimitMilli', w.overheadCpuMilli ?? 0).effective
    : null
  const memCap = rows.every((c) => c.memoryLimitBytes > 0)
    ? phase('memoryLimitBytes', w.overheadMemoryBytes ?? 0).effective
    : null
  const guaranteed = rows.every(
    (c) =>
      c.cpuRequestMilli > 0 &&
      c.memoryRequestBytes > 0 &&
      c.cpuRequestMilli === c.cpuLimitMilli &&
      c.memoryRequestBytes === c.memoryLimitBytes,
  )
  const empty = rows.every(
    (c) => !c.cpuRequestMilli && !c.cpuLimitMilli && !c.memoryRequestBytes && !c.memoryLimitBytes,
  )
  const qos = w.podBudget ? 'Check admitted pod' : empty ? 'BestEffort' : guaranteed ? 'Guaranteed' : 'Burstable'
  return { cpu, memory, cpuCap, memCap, qos }
}
export function monthly(t: ReturnType<typeof totals>, replicas: number, rates?: Rates) {
  if (!rates || rates.cpu <= 0 || rates.memory <= 0 || rates.hours <= 0) return undefined
  return ((t.cpu.effective / 1000) * rates.cpu + (t.memory.effective / 2 ** 30) * rates.memory) * rates.hours * replicas
}
export function fit(w: Inventory, t: ReturnType<typeof totals>) {
  if (!w.nodes?.length) return undefined
  return w.nodes.filter(
    (n) =>
      n.available &&
      !n.pressure.length &&
      n.pods < n.maxPods &&
      n.cpu - n.reservedCpu >= t.cpu.effective &&
      n.memory - n.reservedMemory >= t.memory.effective,
  ).length
}
export function stats(values: number[]) {
  const s = values.filter((n) => Number.isFinite(n) && n >= 0).sort((a, b) => a - b)
  if (!s.length) return undefined
  const q = (p: number) => s[Math.ceil(p * s.length) - 1]
  return { p50: q(0.5), p90: q(0.9), p95: q(0.95), p99: q(0.99), max: q(1) }
}

// One-shot init history cannot establish a sustained demand percentile.
// This is an upward-only operator scenario and never enters an export.
export function startupPlan(c: ContainerSpec, cpu: number, memory: number) {
  const propose = (request: number, limit: number, peak: number) => {
    const planned = Math.max(request, Math.ceil(peak * 1.2))
    if (!request || !limit || !(peak > 0) || !Number.isFinite(peak)) return { request, limit, held: true }
    return { request: planned, limit: Math.max(limit, planned), held: false }
  }
  return {
    cpu: propose(c.cpuRequestMilli, c.cpuLimitMilli, cpu),
    memory: propose(c.memoryRequestBytes, c.memoryLimitBytes, memory),
  }
}
