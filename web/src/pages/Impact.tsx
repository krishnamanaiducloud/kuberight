import { useState } from 'react'
import { Alert, Box, Button, Card, CardContent, Chip, Stack, TextField, Typography } from '@mui/material'
import type { RecommendationRecord } from '../api'
import { formatBytes, formatCurrency, formatMillicores } from '../format'
import { combine, fit, monthly, totals, type Row, type Inventory } from './sizing'

function request(c: number, m: number) {
  return formatMillicores(c) + ' · ' + formatBytes(m)
}
function cap(c: number | null, m: number | null) {
  return (c ? formatMillicores(c) : 'CPU uncapped') + ' · ' + (m ? formatBytes(m) : 'memory uncapped')
}
function ratio(demand: number | undefined, request: number) {
  return demand === undefined || request <= 0 ? 'unknown' : ((100 * demand) / request).toFixed(1) + '%'
}
type Props = { w: Inventory; rows: Row[]; latest: Map<string, RecommendationRecord>; selected: string; now: number }
export function Impact({ w, rows, latest, selected, now }: Props) {
  const { proposed, blocked } = combine(w, rows, latest, now)
  const current = totals(w, rows),
    next = totals(w, proposed)
  const r = w.desiredReplicas ?? 1
  const rates = w.rates
  const price = (t: typeof current) => {
    const v = monthly(t, r, rates)
    return v === undefined ? 'Rates unavailable' : formatCurrency(v, rates?.currency)
  }
  const changed = rows.filter((c, i) => c !== proposed[i]).length
  const selectedRow = proposed.find((c) => c.name === selected)
  const driver = [
    next.cpu.driver && 'CPU · ' + next.cpu.driver,
    next.memory.driver && 'Memory · ' + next.memory.driver,
  ].filter(Boolean)
  const grid = { display: 'grid', gridTemplateColumns: { xs: '1fr', md: '1fr 1fr' }, gap: 2 }
  return (
    <Stack spacing={2} sx={{ mb: 2 }}>
      <Box sx={grid}>
        <Card>
          <CardContent>
            <Typography variant="overline">02 / Pod · {next.qos}</Typography>
            <Typography variant="h6">Scheduling request</Typography>
            <Typography sx={{ fontWeight: 700 }}>
              {request(current.cpu.effective, current.memory.effective)} →{' '}
              {request(next.cpu.effective, next.memory.effective)}
            </Typography>
            <Typography variant="body2">Running sum · {request(next.cpu.steady, next.memory.steady)}</Typography>
            <Typography variant="body2">Init drives · {driver.join(', ') || 'neither resource'}</Typography>
            <Typography variant="body2">
              Overhead · {request(w.overheadCpuMilli ?? 0, w.overheadMemoryBytes ?? 0)}
            </Typography>
            <Typography variant="body2">
              Peak phase limits · {w.podBudget ? 'check pod budget' : cap(next.cpuCap, next.memCap)}
            </Typography>
          </CardContent>
        </Card>
        <Card>
          <CardContent>
            <Typography variant="overline">
              03 / Workload · {r} desired {w.kind.includes('Job') ? 'parallel tasks' : 'replicas'}
            </Typography>
            <Typography variant="h6">Reserved capacity</Typography>
            <Typography sx={{ fontWeight: 700 }}>
              {request(current.cpu.effective * r, current.memory.effective * r)} →{' '}
              {request(next.cpu.effective * r, next.memory.effective * r)}
            </Typography>
            <Typography variant="body2">
              {w.kind.includes('Job') ? 'Continuous-run equivalent per month' : 'Monthly estimate'} · {price(current)} → {price(next)}
            </Typography>
            <Typography variant="body2">
              {w.kind.includes('Job') && 'Actual costs depend on completed runs and durations. '}
              {rates?.hours ?? '—'} hours · {rates?.source || 'no price source'} · excludes billing and bin-packing
              savings
            </Typography>
            <Typography variant="body2">
              Team · {w.team || 'unassigned'} {w.schedule && ' · Schedule ' + w.schedule}{' '}
              {w.durationSeconds !== undefined && ' · Job duration ' + w.durationSeconds + ' s'}
            </Typography>
          </CardContent>
        </Card>
      </Box>
      <Alert severity={blocked || w.podBudget ? 'warning' : 'info'}>
        {blocked
          ? 'Combined changes would alter QoS. All values held.'
          : w.podBudget
            ? 'Pod-level budget detected. Container-only projection withheld.'
            : `${changed} of ${rows.length} containers have usable proposals. Others retain their configured values. Only current, matching live evidence enters totals.`}{' '}
        {w.kind.includes('Job') &&
          'Parallelism is a capacity ceiling. Monthly cost assumes continuous operation. Verify run duration and completion deadlines.'}
      </Alert>
      {selectedRow && !w.podBudget && (
        <Scenario
          key={selected + JSON.stringify(proposed)}
          w={w}
          rows={proposed}
          active={selectedRow}
          advice={latest.get(selected)}
          original={current}
        />
      )}
      <Card>
        <CardContent>
          <Typography variant="h6">Admitted pods</Typography>
          <Typography variant="body2">
            Template estimates may differ from a running replica during rollout, admission or a startup boost. Debug
            containers never enter sizing.
          </Typography>
          {!w.pods?.length && <Typography>No matching pod snapshot available.</Typography>}
          {w.pods?.map((p) => (
            <Box key={p.name} sx={{ overflowWrap: 'anywhere', mt: 1 }} component="details">
              <summary>
                {p.name} · {p.phase} {p.reason} · {p.qos} · {request(p.cpu, p.memory)} · {p.node || 'unscheduled'}
              </summary>
              {p.containers.map((c) => (
                <Typography key={c.name} variant="body2" sx={{ pl: 2 }}>
                  {c.name} · {c.role} · {request(c.cpu, c.memory)} · {cap(c.cpuLimit, c.memoryLimit)} ·{' '}
                  {c.ready ? 'ready' : c.reason || 'not ready'} · {c.restarts} restarts {c.ready && c.reason}{' '}
                  {c.seconds !== undefined && ' · ' + c.seconds + ' s'}
                </Typography>
              ))}
            </Box>
          ))}
          <Box component="details" sx={{ mt: 2 }}>
            <summary>Node capacity and resize support</summary>
            <Typography>
              {w.serverVersion || 'Kubernetes version unavailable'} · pods/resize{' '}
              {w.resizeApi === undefined ? 'unknown' : w.resizeApi ? 'advertised' : 'not advertised'}. Mutations
              disabled. Use a reviewed rolling change through GitOps.
            </Typography>
            <Typography variant="body2">
              Free capacity fits an additional pod on {fit(w, current) ?? 'unknown'} → {fit(w, next) ?? 'unknown'}{' '}
              nodes. This upper bound excludes affinity, taints, topology and disruption checks.
            </Typography>
            {w.nodes?.map((n) => (
              <Typography variant="body2" key={n.name}>
                {n.name} · {n.pods}/{n.maxPods} pods · reserved {request(n.reservedCpu, n.reservedMemory)} of{' '}
                {request(n.cpu, n.memory)} · DaemonSets {request(n.daemonCpu, n.daemonMemory)} ·{' '}
                {n.pressure.join(', ') || (n.available ? 'ready' : 'unavailable')} · Reporting containers ·{' '}
                {w.nodeDemand?.[n.name]?.cpu != null ? formatMillicores(w.nodeDemand[n.name].cpu!) : 'CPU unavailable'}{' '}
                /{' '}
                {w.nodeDemand?.[n.name]?.memory != null
                  ? formatBytes(w.nodeDemand[n.name].memory!)
                  : 'memory unavailable'}
              </Typography>
            ))}
          </Box>
        </CardContent>
      </Card>
    </Stack>
  )
}

const labels = {
  cpu: 'CPU request (m)',
  limit: 'CPU limit (m)',
  memory: 'Memory request (MiB)',
  cap: 'Memory limit (MiB)',
  replicas: 'Replicas',
  headroom: 'Extra request (%)',
  cpuRate: 'Price per core-hour',
  memRate: 'Price per GiB-hour',
}
type Key = keyof typeof labels
function Scenario({
  w,
  rows,
  active,
  advice,
  original,
}: {
  w: Inventory
  rows: Row[]
  active: Row
  advice?: RecommendationRecord
  original: ReturnType<typeof totals>
}) {
  const initial = {
    cpu: String(active.cpuRequestMilli),
    limit: String(active.cpuLimitMilli),
    memory: String(active.memoryRequestBytes / 2 ** 20),
    cap: String(active.memoryLimitBytes / 2 ** 20),
    replicas: String(w.desiredReplicas ?? 1),
    headroom: '0',
    cpuRate: String(w.rates?.cpu ?? 0),
    memRate: String(w.rates?.memory ?? 0),
  }
  const [input, set] = useState(initial)
  const keys = Object.keys(labels) as Key[]
  const n = (key: Key) => Number(input[key])
  const factor = 1 + n('headroom') / 100
  const changed = {
    ...active,
    cpuRequestMilli: Math.ceil(n('cpu') * factor),
    cpuLimitMilli: n('limit'),
    memoryRequestBytes: Math.ceil(n('memory') * factor * 2 ** 20),
    memoryLimitBytes: Math.ceil(n('cap') * 2 ** 20),
  }
  const invalid =
    keys.some((k) => !input[k].trim() || !Number.isFinite(n(k)) || n(k) < 0 || n(k) > 1e9) ||
    !Number.isInteger(n('replicas')) ||
    !Number.isInteger(n('limit')) ||
    n('headroom') > 500 ||
    (n('limit') > 0 && changed.cpuLimitMilli < changed.cpuRequestMilli) ||
    (n('cap') > 0 && changed.memoryLimitBytes < changed.memoryRequestBytes)
  const projected = totals(
    w,
    rows.map((c) => (c.name === active.name ? changed : c)),
  )
  const rates = {
    hours: w.rates?.hours ?? 720,
    currency: w.rates?.currency ?? 'USD',
    source: 'scenario',
    cpu: n('cpuRate'),
    memory: n('memRate'),
  }
  const cost = monthly(projected, n('replicas'), rates)
  const cpu = advice?.assessment?.forecast?.cpuUpperMilli ?? advice?.cpuStatisticsMilli?.max
  const mem = advice?.assessment?.forecast?.memoryUpperBytes ?? advice?.memoryStatisticsBytes?.max
  return (
    <Card>
      <CardContent>
        <Box component="details">
          <summary>What if I change {active.name}?</summary>
          <Typography variant="body2" sx={{ mt: 1 }}>
            Local calculation only. {rates.hours} hours in {rates.currency}. Extra headroom increases requests before
            the limit check. Zero limit means no cap. Keep CPU uncapped only where policy permits and isolation allows
            bursts.
          </Typography>
          <Box
            sx={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit,minmax(min(100%,190px),1fr))', gap: 2, my: 2 }}
          >
            {keys.map((k) => (
              <TextField
                key={k}
                label={labels[k]}
                size="small"
                type="number"
                value={input[k]}
                onChange={(e) => set({ ...input, [k]: e.target.value })}
              />
            ))}
          </Box>
          {invalid ? (
            <Alert severity="warning">
              Use nonnegative inputs, whole replicas and CPU limits, 0–500% headroom and limits at least as large as
              requests.
            </Alert>
          ) : (
            <>
              <Typography role="status" sx={{ fontWeight: 700 }}>
                Pod {request(projected.cpu.effective, projected.memory.effective)} · {projected.qos} ·{' '}
                {cost === undefined ? 'Enter positive rates' : formatCurrency(cost, rates?.currency) + ' / month'} ·{' '}
                {fit(w, projected) ?? 'unknown'} candidate nodes
              </Typography>
              <Typography variant="body2">
                Workload ·{' '}
                {request(projected.cpu.effective * n('replicas'), projected.memory.effective * n('replicas'))}. Changing
                requests changes utilization-based HPA percentages at equal usage.
              </Typography>
              <Typography variant="body2">
                Latest advice scenario · upper forecast when available, otherwise observed peak. CPU vs request{' '}
                {ratio(cpu, changed.cpuRequestMilli)} · vs limit {ratio(cpu, changed.cpuLimitMilli)}. Memory vs request{' '}
                {ratio(mem, changed.memoryRequestBytes)} · vs limit {ratio(mem, changed.memoryLimitBytes)}. Unknown
                means missing evidence or denominator.
              </Typography>
              {cpu !== undefined && changed.cpuLimitMilli > 0 && cpu >= changed.cpuLimitMilli && (
                <Chip label="Throttling risk" color="warning" />
              )}
              {mem !== undefined && changed.memoryLimitBytes > 0 && mem >= changed.memoryLimitBytes && (
                <Chip label="OOM risk" color="error" />
              )}
              {original.qos !== projected.qos && (
                <Alert severity="warning">QoS would change from {original.qos}. This scenario cannot be applied.</Alert>
              )}
            </>
          )}
          <Button onClick={() => set(initial)}>Reset container</Button>
        </Box>
      </CardContent>
    </Card>
  )
}
