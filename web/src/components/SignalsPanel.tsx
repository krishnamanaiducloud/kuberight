import { stats, startupPlan } from '../pages/sizing'
import type { ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import {
  Alert,
  Box,
  Card,
  CardContent,
  Chip,
  LinearProgress,
  Stack,
  Table,
  TableContainer,
  TableBody,
  TableCell,
  TableHead,
  TableRow,
  Tooltip,
  Typography,
} from '@mui/material'
import ErrorOutline from '@mui/icons-material/ErrorOutlineOutlined'
import InfoOutlined from '@mui/icons-material/InfoOutlined'
import WarningAmberOutlined from '@mui/icons-material/WarningAmberOutlined'
import { api, ApiError, type SignalEvent, type SignalsResponse, type Subject, type UsageSeries } from '../api'
import { seriesColors, statusColors } from '../chartColors'
import { formatBytes, formatDate, formatMillicores, spikeLabel } from '../format'
import { LineChart, type ChartMarker, type ChartReference } from './LineChart'
import type { CustomRange } from '../timeRange'

const eventStyle: Record<SignalEvent['kind'], { tone: ChartMarker['tone']; label: string }> = {
  oom_kill: { tone: 'critical', label: 'OOM kill' },
  restart: { tone: 'warning', label: 'Restart' },
  rollout: { tone: 'neutral', label: 'Rollout' },
}

const insightIcon = {
  critical: <ErrorOutline sx={{ color: statusColors.critical }} aria-hidden />,
  warning: <WarningAmberOutlined sx={{ color: statusColors.warning }} aria-hidden />,
  info: <InfoOutlined color="info" aria-hidden />,
}

const correlationLabels: Array<[keyof NonNullable<SignalsResponse['correlations']>, string]> = [
  ['cpuThrottling', 'CPU ↔ throttling'],
  ['throttlingLatency', 'Throttling ↔ latency'],
  ['cpuLatency', 'CPU ↔ latency'],
  ['memoryLatency', 'Memory ↔ latency'],
  ['cpuReplicas', 'CPU ↔ replicas'],
]

const points = (series?: UsageSeries, scale = 1) =>
  series?.points.map((point) => ({ time: Date.parse(point.timestamp), value: point.value * scale })) ?? []
const percent = (value: number) => `${value.toFixed(value < 10 ? 1 : 0)}%`
const seconds = (value: number) => (value < 1 ? `${Math.round(value * 1000)} ms` : `${value.toFixed(2)} s`)
const count = (value: number) => value.toFixed(value % 1 === 0 ? 0 : 1)

function SignalChart({ title, caption, children }: { title: string; caption?: string; children: ReactNode }) {
  return (
    <Card>
      <CardContent>
        <Typography variant="subtitle1" sx={{ fontWeight: 750 }}>
          {title}
        </Typography>
        {caption && (
          <Typography variant="caption" color="text.secondary">
            {caption}
          </Typography>
        )}
        {children}
      </CardContent>
    </Card>
  )
}

/**
 * Correlated signals for one container: usage, throttling, replicas, and
 * optional latency on one time axis, with restarts, OOM kills, and rollouts
 * marked on every chart, plus the findings derived from them.
 */
export function SignalsPanel({
  subject,
  usageWindow,
  range,
  init,
}: {
  init?: boolean
  subject: Subject
  usageWindow: string
  range?: CustomRange
}) {
  const query = useQuery({
    queryKey: ['signals', subject, usageWindow, range],
    queryFn: ({ signal }) =>
      api.get<SignalsResponse>(
        `/api/v1/metrics/signals?allowEmpty=true&${new URLSearchParams(range ? { ...subject, start: range.start, end: range.end } : { ...subject, window: usageWindow })}`,
        { signal },
      ),
  })
  const data = query.data
  const signals = data?.signals
  if (query.isLoading) return <LinearProgress aria-label="Loading signals" />
  if (query.error)
    return (
      <Alert severity="error">
        {query.error instanceof ApiError ? query.error.message : 'Signals could not be loaded.'}
      </Alert>
    )
  if (!data || !signals) return <Alert severity="info">{data?.status.reason ?? 'No signals are available.'}</Alert>

  const cpu = stats(signals.cpu.points.map((p) => p.value))
  const memory = stats(signals.memory.points.map((p) => p.value))
  const peak = (k: string) => stats(signals.diagnostics?.[k]?.points.map((p) => p.value) ?? [])?.max
  const display = (k: string, format: (n: number) => string) => {
    const value = peak(k)
    return value === undefined ? 'unavailable' : format(value)
  }
  const ratio = (v: number | undefined, d?: number) => (v === undefined || !d ? '—' : percent((100 * v) / d))
  const domain: [number, number] = [Date.parse(signals.start), Date.parse(signals.end)]
  const markers: ChartMarker[] = signals.events.map((event) => ({
    time: Date.parse(event.timestamp),
    tone: eventStyle[event.kind].tone,
    label: `${eventStyle[event.kind].label}${event.count && event.count > 1 ? ` ×${event.count}` : ''} at ${formatDate(event.timestamp)}`,
  }))
  const current = data.current
  const kills = signals.events.reduce((n, event) => n + (event.kind === 'oom_kill' ? (event.count ?? 1) : 0), 0)
  const throttled = stats(signals.throttling?.points.map((p) => p.value) ?? [])?.max
  const lastCPU = signals.cpu.points.at(-1)?.timestamp
  const lastMemory = signals.memory.points.at(-1)?.timestamp
  const plan = init && current ? startupPlan(current, cpu?.max ?? 0, memory?.max ?? 0) : undefined
  const cpuReferences: ChartReference[] = [
    ...(current?.cpuRequestMilli ? [{ label: 'Request', value: current.cpuRequestMilli }] : []),
    ...(current?.cpuLimitMilli ? [{ label: 'Limit', value: current.cpuLimitMilli }] : []),
  ]
  const memoryReferences: ChartReference[] = [
    ...(current?.memoryRequestBytes ? [{ label: 'Request', value: current.memoryRequestBytes }] : []),
    ...(current?.memoryLimitBytes ? [{ label: 'Limit', value: current.memoryLimitBytes }] : []),
  ]
  const correlations = correlationLabels.filter(([key]) => data.correlations?.[key] !== undefined)
  const shared = { domain, markers, height: 200 }

  return (
    <Stack sx={{ gap: 2 }}>
      <Card>
        <CardContent>
          <Typography variant="h6">Demand and saturation · {subject.container}</Typography>
          <Typography variant="caption">
            {formatDate(signals.start)} – {formatDate(signals.end)} · {signals.step} steps · busiest matching replica
            per interval. Diagnostic selectors may include prior rollouts.
          </Typography>
          <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: 'wrap', my: 1 }}>
            {kills > 0 && <Chip color="error" size="small" label={`OOM kills in range · ${kills}`} />}
            {memory && current && current.memoryLimitBytes > 0 && memory.max >= current.memoryLimitBytes * 0.85 && (
              <Chip color="warning" size="small" label={`High memory peak · ${ratio(memory.max, current.memoryLimitBytes)} of limit`} />
            )}
            <Chip
              color={throttled !== undefined && throttled >= 0.05 ? 'warning' : 'default'}
              size="small"
              label={throttled === undefined ? 'CFS data unavailable' : `Peak throttled periods · ${percent(100 * throttled)}`}
            />
          </Stack>
          <Typography variant="body2">
            Last CPU sample · {lastCPU ? formatDate(lastCPU) : 'unavailable'} · Last working set ·{' '}
            {lastMemory ? formatDate(lastMemory) : 'unavailable'}
          </Typography>
          <TableContainer>
            <Table size="small" aria-label="Demand percentiles">
              <TableHead>
                <TableRow>
                  {['Signal', 'p50', 'p90', 'p95', 'p99', 'Peak', 'Peak / request', 'Peak / limit'].map((k) => (
                    <TableCell key={k}>{k}</TableCell>
                  ))}
                </TableRow>
              </TableHead>
              <TableBody>
                {[
                  {
                    label: 'CPU',
                    s: cpu,
                    format: formatMillicores,
                    req: current?.cpuRequestMilli,
                    lim: current?.cpuLimitMilli,
                  },
                  {
                    label: 'Working set',
                    s: memory,
                    format: formatBytes,
                    req: current?.memoryRequestBytes,
                    lim: current?.memoryLimitBytes,
                  },
                ].map((x) => (
                  <TableRow key={x.label}>
                    <TableCell>{x.label}</TableCell>
                    {(['p50', 'p90', 'p95', 'p99', 'max'] as const).map((k) => (
                      <TableCell key={k}>{x.s ? x.format(x.s[k]) : '—'}</TableCell>
                    ))}
                    <TableCell>{ratio(x.s?.max, x.req)}</TableCell>
                    <TableCell>{ratio(x.s?.max, x.lim)}</TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </TableContainer>
          <Typography variant="body2">
            First 120 seconds · {display('startupCpu', formatMillicores)} / {display('startupMemory', formatBytes)}.
            Later · {display('steadyCpu', formatMillicores)} / {display('steadyMemory', formatBytes)}. CPU rate windows
            may straddle startup. Short starts can escape scraping.
          </Typography>
          <Typography variant="body2">
            Peak RSS {display('rss', formatBytes)} · cache {display('cache', formatBytes)} · swap{' '}
            {display('swap', formatBytes)}. These maxima may be from different replicas.
          </Typography>
          <Typography variant="body2">
            Peak CFS periods/s {display('periods', count)} · throttled periods/s {display('throttledPeriods', count)} ·
            throttled seconds/s {display('throttledSeconds', count)} · runnable wait seconds/s{' '}
            {display('runnable', count)}. Check the paired ratio below before changing quota.
          </Typography>
          {init && (
            <Alert severity="warning">
              {plan ? (
                <>
                  <strong>Startup review · request / limit</strong>
                  <br />
                  CPU · {plan.cpu.request ? formatMillicores(plan.cpu.request) : 'unset'} /{' '}
                  {plan.cpu.limit ? formatMillicores(plan.cpu.limit) : 'uncapped'} {plan.cpu.held ? '(held)' : ''} ·
                  Memory · {plan.memory.request ? formatBytes(plan.memory.request) : 'unset'} /{' '}
                  {plan.memory.limit ? formatBytes(plan.memory.limit) : 'uncapped'} {plan.memory.held ? '(held)' : ''}
                  .{' '}
                </>
              ) : (
                'Startup proposal unavailable. '
              )}
              The planning scenario adds 20% to observed peaks and never reduces existing values. Missing samples or an
              unset request or limit keep that resource unchanged. Check several complete starts and policy constraints
              before changing the template. These diagnostic samples can include previous rollouts and cannot be
              exported.
            </Alert>
          )}
        </CardContent>
      </Card>
      {data.range?.note && (
        <Alert severity="info" variant="outlined">
          {data.range.note}.
        </Alert>
      )}
      {(data.insights ?? []).length > 0 && (
        <Box sx={{ display: 'grid', gridTemplateColumns: { xs: '1fr', md: 'repeat(2, 1fr)' }, gap: 1.5 }}>
          {data.insights!.map((insight) => (
            <Card
              key={insight.title}
              sx={{
                borderLeft: '3px solid',
                borderLeftColor: insight.severity === 'info' ? 'info.main' : statusColors[insight.severity],
              }}
            >
              <CardContent sx={{ py: 1.5, '&:last-child': { pb: 1.5 } }}>
                <Stack direction="row" sx={{ gap: 1, alignItems: 'center' }}>
                  {insightIcon[insight.severity]}
                  <Typography sx={{ fontWeight: 750 }}>{insight.title}</Typography>
                </Stack>
                <Typography variant="body2" color="text.secondary" sx={{ mt: 0.5 }}>
                  {insight.detail}
                </Typography>
              </CardContent>
            </Card>
          ))}
        </Box>
      )}

      <Stack direction="row" sx={{ gap: 1, flexWrap: 'wrap', alignItems: 'center' }}>
        {correlations.map(([key, label]) => (
          <Tooltip
            key={key}
            title="Pearson correlation over shared timestamps: 1 moves together, −1 moves opposite, 0 unrelated"
          >
            <Chip
              size="small"
              variant="outlined"
              label={`${label}: r = ${data.correlations![key]!.toFixed(2)}`}
              color={Math.abs(data.correlations![key]!) >= 0.5 ? 'warning' : 'default'}
            />
          </Tooltip>
        ))}
        {data.spikes && spikeLabel(data.spikes) && (
          <Chip
            size="small"
            variant="outlined"
            color={data.spikes.classification === 'rare' ? 'default' : 'warning'}
            label={spikeLabel(data.spikes)}
          />
        )}
        {!data.latencyConfigured && (
          <Typography variant="caption" color="text.secondary">
            Set KUBERIGHT_LATENCY_QUERY to correlate application latency.
          </Typography>
        )}
        <Box sx={{ flexGrow: 1 }} />
        <Stack role="group" direction="row" sx={{ gap: 1.5 }} aria-label="Event legend">
          {Object.values(eventStyle).map((style) => (
            <Stack key={style.label} direction="row" sx={{ gap: 0.5, alignItems: 'center' }}>
              <Box sx={{ width: 3, height: 14, bgcolor: statusColors[style.tone], borderRadius: 1 }} />
              <Typography variant="caption" color="text.secondary">
                {style.label}
              </Typography>
            </Stack>
          ))}
        </Stack>
      </Stack>

      <SignalChart title="CPU" caption="Busiest replica, millicores">
        <LineChart
          title="CPU"
          series={[{ name: 'CPU', color: seriesColors[0], points: points(signals.cpu) }]}
          references={cpuReferences}
          format={formatMillicores}
          {...shared}
        />
      </SignalChart>
      {signals.throttling && (
        <SignalChart title="CPU throttling" caption="Share of CFS periods throttled">
          <LineChart
            title="CPU throttling"
            series={[{ name: 'Throttled', color: seriesColors[0], points: points(signals.throttling, 100) }]}
            references={[{ label: '5% threshold', value: 5 }]}
            format={percent}
            {...shared}
          />
        </SignalChart>
      )}
      <SignalChart title="Memory working set" caption="Busiest replica">
        <LineChart
          title="Memory working set"
          series={[{ name: 'Memory', color: seriesColors[0], points: points(signals.memory) }]}
          references={memoryReferences}
          format={formatBytes}
          {...shared}
        />
      </SignalChart>
      {signals.replicas && (
        <SignalChart title="Replicas" caption="Pods reporting usage">
          <LineChart
            title="Replicas"
            series={[{ name: 'Replicas', color: seriesColors[0], points: points(signals.replicas) }]}
            format={count}
            {...shared}
          />
        </SignalChart>
      )}
      {signals.latency && (
        <SignalChart title="Latency" caption="From KUBERIGHT_LATENCY_QUERY">
          <LineChart
            title="Latency"
            series={[{ name: 'Latency', color: seriesColors[0], points: points(signals.latency) }]}
            format={seconds}
            {...shared}
          />
        </SignalChart>
      )}

      {signals.events.length > 0 && (
        <Card>
          <CardContent>
            <Typography variant="subtitle1" sx={{ fontWeight: 750, mb: 1 }}>
              Events
            </Typography>
            <Table size="small" aria-label="Container events">
              <TableHead>
                <TableRow>
                  <TableCell>Time</TableCell>
                  <TableCell>Event</TableCell>
                  <TableCell>Detail</TableCell>
                </TableRow>
              </TableHead>
              <TableBody>
                {signals.events.map((event) => (
                  <TableRow key={`${event.timestamp}-${event.kind}`}>
                    <TableCell>{formatDate(event.timestamp)}</TableCell>
                    <TableCell>
                      <Stack direction="row" sx={{ gap: 0.75, alignItems: 'center' }}>
                        <Box
                          sx={{
                            width: 3,
                            height: 14,
                            bgcolor: statusColors[eventStyle[event.kind].tone],
                            borderRadius: 1,
                          }}
                        />
                        {eventStyle[event.kind].label}
                        {event.count && event.count > 1 ? ` ×${event.count}` : ''}
                      </Stack>
                    </TableCell>
                    <TableCell>{event.detail ?? '—'}</TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </CardContent>
        </Card>
      )}
      {signals.warnings.length > 0 && (
        <Typography variant="caption" color="text.secondary">
          {signals.warnings.join(' · ')}
        </Typography>
      )}
    </Stack>
  )
}
