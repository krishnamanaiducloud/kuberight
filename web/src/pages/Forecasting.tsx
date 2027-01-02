import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import {
  Alert,
  Box,
  Button,
  Card,
  CardContent,
  Chip,
  CircularProgress,
  MenuItem,
  Stack,
  TextField,
  ToggleButton,
  ToggleButtonGroup,
  Typography,
} from '@mui/material'
import { api, ApiError, type ForecastResponse, type Subject } from '../api'
import { seriesColors } from '../chartColors'
import { LineChart } from '../components/LineChart'
import { WorkloadPicker } from '../components/WorkloadPicker'
import { formatBytes, formatMillicores } from '../format'
import { PageHeader } from './PageHeader'

// Hourly horizons up to a week; daily horizons reach 30 and 90 days and need
// at least as many days of Prometheus history (48 at minimum).
const defaultHorizon = { label: '24 hours', horizon: 24, step: '1h' }
const horizons = [
  ...[3, 10, 30, 60].map((minutes) => ({ label: String(minutes) + ' minutes (1 min steps)', horizon: minutes, step: '1m' })),
  { label: '15 minutes', horizon: 1, step: '15m' },
  { label: '30 minutes', horizon: 2, step: '15m' },
  { label: '1 hour', horizon: 1, step: '1h' },
  { label: '6 hours', horizon: 6, step: '1h' },
  { label: '12 hours', horizon: 12, step: '1h' },
  ...[6, 12, 24].map((hours) => ({ label: `${hours} hours (5 min steps)`, horizon: hours * 12, step: '5m' })),
  defaultHorizon,
  { label: '48 hours', horizon: 48, step: '1h' },
  { label: '72 hours', horizon: 72, step: '1h' },
  { label: '7 days', horizon: 168, step: '1h' },
  { label: '30 days', horizon: 30, step: '24h' },
  { label: '90 days', horizon: 90, step: '24h' },
]

export function Forecasting({ title, description }: { title: string; description: string }) {
  const [subject, setSubject] = useState<Subject | undefined>(() => {
    const q = new URLSearchParams(window.location.search)
    const v = {
      namespace: q.get('namespace') ?? '',
      kind: q.get('kind') ?? '',
      workload: q.get('workload') ?? '',
      container: q.get('container') ?? '',
    }
    return Object.values(v).every(Boolean) ? v : undefined
  })
  const [resource, setResource] = useState<'cpu' | 'memory'>('cpu')
  const [scope, setScope] = useState('container')
  const [choice, setChoice] = useState('24 hours')
  const selected = horizons.find((item) => item.label === choice) ?? defaultHorizon
  const mutation = useMutation({
    mutationFn: () =>
      api.post<ForecastResponse>('/api/v1/forecasts', {
        ...subject,
        ...(scope === 'container' ? {} : { scope }),
        resource,
        horizon: selected.horizon,
        step: selected.step,
      }),
  })
  const result = mutation.data
  const current = result?.outlook?.current
  const request = result?.resource === 'cpu' ? current?.cpuRequestMilli : current?.memoryRequestBytes
  const limit = result?.resource === 'cpu' ? current?.cpuLimitMilli : current?.memoryLimitBytes
  const upper = Math.max(...(result?.forecast.map((p) => p.upper) ?? [0]))
  const quality = result?.diagnostics.dataQuality
  const partial = result?.diagnostics.validation?.partialSelectionFolds ?? 0
  const holdout = result?.diagnostics.validation?.holdout
  const limited = result && (result.diagnostics.confidence <= 0.3 || !holdout || result.diagnostics.fallbackUsed)
  const format = result?.unit === 'bytes' ? formatBytes : formatMillicores
  const forecastPoints =
    result?.forecast.map((point) => ({ time: Date.parse(point.timestamp), value: point.value })) ?? []
  // Show recent history at three times the horizon so the forecast stays
  // legible; the full series is still sent to the model.
  const recentHistory = result?.history.slice(-Math.max(48, result.forecast.length * 3)) ?? []
  // Start the forecast line at the last observation so the two series join.
  const lastObserved = result?.history.at(-1)
  const forecastSeries = lastObserved
    ? [{ time: Date.parse(lastObserved.timestamp), value: lastObserved.value }, ...forecastPoints]
    : forecastPoints

  return (
    <Box sx={{ p: { xs: 2, md: 4 }, maxWidth: 1500, mx: 'auto' }}>
      <PageHeader eyebrow="EXPERIMENTAL" title={title} description={description} />
      <Card sx={{ mb: 2 }}>
        <CardContent>
          <Stack sx={{ gap: 1.5 }}>
            <TextField
              select
              label="Forecast scope"
              value={scope}
              onChange={(e) => {
                setScope(e.target.value)
                mutation.reset()
              }}
              size="small"
            >
              <MenuItem value="container">Container</MenuItem>
              <MenuItem value="workload">Workload · conservative envelope</MenuItem>
              <MenuItem value="namespace">Namespace · concurrent demand</MenuItem>
            </TextField>
            <Typography variant="caption">
              Select a live container to identify the scope. Workload forecasts combine aligned container peaks at
              current replicas. Namespace forecasts sum reporting containers. Neither changes individual sizing.
            </Typography>
            <WorkloadPicker
              value={subject}
              onChange={(next) => {
                setSubject(next)
                mutation.reset()
              }}
            />
            <Stack direction={{ xs: 'column', sm: 'row' }} sx={{ gap: 1.5, alignItems: { sm: 'center' } }}>
              <ToggleButtonGroup
                size="small"
                exclusive
                value={resource}
                onChange={(_, next) => {
                  if (next) {
                    setResource(next)
                    mutation.reset()
                  }
                }}
                aria-label="Resource"
              >
                <ToggleButton value="cpu">CPU</ToggleButton>
                <ToggleButton value="memory">Memory</ToggleButton>
              </ToggleButtonGroup>
              <TextField
                select
                size="small"
                label="Horizon"
                value={choice}
                onChange={(event) => {
                  setChoice(event.target.value)
                  mutation.reset()
                }}
                sx={{ minWidth: 160 }}
              >
                {horizons.map((item) => (
                  <MenuItem key={item.label} value={item.label}>
                    {item.label}
                  </MenuItem>
                ))}
              </TextField>
              <Box sx={{ flexGrow: 1 }} />
              <Button
                variant="contained"
                disabled={!subject || mutation.isPending}
                onClick={() => mutation.mutate()}
                startIcon={mutation.isPending ? <CircularProgress size={16} /> : undefined}
              >
                Forecast
              </Button>
            </Stack>
          </Stack>
        </CardContent>
      </Card>
      {mutation.error && (
        <Alert severity="error" sx={{ mb: 2 }}>
          {mutation.error instanceof ApiError ? mutation.error.message : 'The forecast could not be produced.'}
        </Alert>
      )}
      {!result && !mutation.error && (
        <Alert severity="info">
          Choose one-minute steps for the next 3, 10, 30 or 60 minutes. At least 48 measured points are required. Hourly forecasts reach a week.
          Daily forecasts require at least 48 days of history. KubeRight holds out recent observations when evaluating
          forecasts. Forecasts are advisory and never change recommendations or workloads.
        </Alert>
      )}
      {result && (
        <Stack sx={{ gap: 2 }}>
          <Card>
            <CardContent>
              <Stack direction={{ xs: 'column', sm: 'row' }} sx={{ justifyContent: 'space-between', gap: 1, mb: 2 }}>
                <Typography variant="h6">{result.resource === 'cpu' ? 'CPU' : 'Memory'} forecast</Typography>
                <Stack direction="row" sx={{ gap: 1, flexWrap: 'wrap' }}>
                  <Chip size="small" variant="outlined" label={`Model: ${result.diagnostics.model}`} />
                  <Chip
                    size="small"
                    variant="outlined"
                    label={`Confidence ${Math.round(result.diagnostics.confidence * 100)}%`}
                  />
                  {result.diagnostics.fallbackUsed && (
                    <Chip size="small" variant="outlined" color="warning" label="Fallback model" />
                  )}
                </Stack>
              </Stack>
              <Typography variant="body2" color="text.secondary" sx={{ my: 1 }}>
                Horizon {choice} · {result.history.length} observations ·{' '}
                {holdout?.wape == null
                  ? 'Held-out forecast error unavailable'
                  : `Held-out WAPE ${(holdout.wape * 100).toFixed(1)}% over ${holdout.samples} observations`}
                . Confidence describes the strength of the evidence. WAPE measures error relative to total observed
                usage.
              </Typography>
              {result.outlook && (
                <Typography variant="body2" sx={{ mb: 1 }}>
                  {result.outlook.trend?.significant
                    ? 'Fitted growth per day · ' + result.outlook.trend.growthPerDayPercent.toFixed(2) + '%'
                    : 'No reliable growth estimate'}{' '}
                  ·{' '}
                  {result.outlook.seasonality?.detected
                    ? 'Repeated cycle every ' +
                      result.outlook.seasonality.periodSteps +
                      ' steps at ' +
                      result.step +
                      ' per step'
                    : 'No supported daily or weekly cycle'}
                  .
                </Typography>
              )}
              {quality && (
                <Alert severity={limited ? 'warning' : 'info'} sx={{ mb: 2 }}>
                  <strong>{limited ? 'Insufficient evidence for capacity changes' : 'Sampling quality'}</strong>
                  <Typography variant="body2">
                    {quality.observed} of {quality.samples} slots measured in the retained history.{' '}
                    {quality.interpolated} missing, {quality.offGrid} off-grid timestamps, {quality.merged} same-slot merges
                    and {quality.dropped} earlier slots discarded. Gaps are filled for training only.
                  </Typography>
                  {partial > 0 && <Typography variant="body2">
                    {partial} incomplete comparison windows contributed measured targets only. They cannot establish calibration.
                  </Typography>}
                  {!holdout && <Typography variant="body2">No complete independent evaluation window is available.</Typography>}
                </Alert>
              )}
              {current && (
                <Alert
                  sx={{ mb: 1 }}
                  severity={(limit && upper >= limit) || (request && upper >= request) ? 'warning' : 'info'}
                >
                  Highest upper estimate · {format(upper)}.{' '}
                  {request
                    ? 'Request utilization up to ' + ((100 * upper) / request).toFixed(1) + '%.'
                    : 'Request unset.'}{' '}
                  {limit
                    ? upper >= limit
                      ? result.resource === 'cpu'
                        ? 'CPU quota could throttle demand.'
                        : 'Memory could reach the limit. Inspect OOM history.'
                      : 'Upper estimate below the configured limit.'
                    : 'No container limit.'}{' '}
                  The interval is an estimate. Short bursts can escape sampling.
                </Alert>
              )}
              {result.evidence && (
                <Alert
                  severity={
                    result.evidence.minimumCalibrationSamples > 0 &&
                    result.evidence.contiguousPoints >= result.evidence.minimumCalibrationSamples
                      ? 'info'
                      : 'warning'
                  }
                  sx={{ mb: 2 }}
                >
                  {result.evidence.observedPoints} of {result.evidence.expectedPoints} observations present,{' '}
                  {result.evidence.missingSlots} missing. The latest uninterrupted history has{' '}
                  {result.evidence.contiguousPoints} observations. It can support {result.evidence.selectionFolds}{' '}
                  complete selection, {result.evidence.calibrationFolds} calibration and {result.evidence.evaluationFolds}{' '}
                  evaluation periods.
                  {(!result.evidence.minimumCalibrationSamples ||
                    result.evidence.contiguousPoints < result.evidence.minimumCalibrationSamples) && (
                    <Typography variant="body2">
                      The recent history cannot establish interval calibration.
                      {result.evidence.firstCalibratedScore
                        ? ` With continuous data, the earliest independent check is ${new Date(result.evidence.firstCalibratedScore).toUTCString()}.`
                        : ' This history window cannot fit an independent calibration check.'}
                    </Typography>
                  )}
                </Alert>
              )}
              <LineChart
                title={result.resource === 'cpu' ? 'CPU' : 'Memory'}
                series={[
                  {
                    name: 'Observed',
                    color: seriesColors[0],
                    points: recentHistory.map((point) => ({ time: Date.parse(point.timestamp), value: point.value })),
                  },
                  { name: 'Forecast', color: seriesColors[1], points: forecastSeries },
                ]}
                band={{
                  color: seriesColors[1],
                  points: result.forecast.map((point) => ({
                    time: Date.parse(point.timestamp),
                    lower: point.lower,
                    upper: point.upper,
                  })),
                }}
                format={format}
                height={300}
              />
            </CardContent>
          </Card>
          {result.diagnostics.fallbackReasons.length > 0 && (
            <Alert severity="info" variant="outlined">
              <strong>Why a fallback was used:</strong> {result.diagnostics.fallbackReasons.join('; ')}
            </Alert>
          )}
          <Typography variant="caption" color="text.secondary">
            {result.warning} Nominal interval target {Math.round(result.confidenceLevel * 100)}%. Model version{' '}
            {result.diagnostics.modelVersion}.
          </Typography>
        </Stack>
      )}
    </Box>
  )
}
