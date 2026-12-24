import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Alert, Box, Button, Chip, CircularProgress, Dialog, DialogActions, DialogContent, DialogTitle, Divider,
  LinearProgress, MenuItem, Stack, TextField, Typography, useMediaQuery,
} from '@mui/material'
import { useTheme } from '@mui/material/styles'
import { api, ApiError, newIdempotencyKey, type Policy, type PolicyListItem, type RecommendationPreview, type RecommendationRecord, type Subject } from '../api'
import { formatBytes, formatMillicores } from '../format'
import { useDebounced } from '../hooks'
import { PolicyTuner } from './PolicyTuner'
import { ResourceTable } from './ResourceTable'
import { BacktestTable, CpuBehaviorChips, TrendChips } from './Backtest'
import { RecommendationEvidence } from './RecommendationEvidence'
import { WorkloadPicker } from './WorkloadPicker'

const windows = [
  { value: '24h', label: 'Last 24 hours' },
  { value: '72h', label: 'Last 3 days' },
  { value: '168h', label: 'Last 7 days' },
  { value: '336h', label: 'Last 14 days' },
  { value: '720h', label: 'Last 30 days' },
]

const riskColor = { low: 'success', medium: 'warning', high: 'error' } as const

type GenerateDialogProps = {
  open: boolean
  onClose: () => void
  onCreated: (record: RecommendationRecord) => void
  /** Preselects a container, for example from a workload page. */
  initialSubject?: Subject
}

function PreviewPanel({ preview }: { preview: RecommendationPreview }) {
  const { recommendation, events } = preview
  return (
    <Stack sx={{ gap: 1.5 }}>
      <Stack direction="row" sx={{ gap: 1, flexWrap: 'wrap' }}>
        <Chip size="small" variant="outlined" color={riskColor[recommendation.risk]} label={`Risk: ${recommendation.risk}`} />
        <Chip size="small" variant="outlined" label={`Confidence: ${recommendation.confidence} (${Math.round(recommendation.confidenceScore * 100)}%)`} />
        {events.oomKills > 0 && <Chip size="small" variant="outlined" color="error" label={`${events.oomKills} container${events.oomKills === 1 ? '' : 's'} with OOM termination`} />}
        {events.oomAvailable === false && <Chip size="small" variant="outlined" color="warning" label="OOM history unavailable for restarted containers" />}
      </Stack>
      {!events.available && <Alert severity="warning">Restart history is incomplete.{events.restarts > 0 && ` At least ${events.restarts} restart${events.restarts === 1 ? '' : 's'} observed.`}</Alert>}
      {!events.throttlingAvailable && (
        <Alert severity="warning">
          CPU throttling history is incomplete.
          {events.throttlingRatio > 0 && ` Observed throttling: ${(events.throttlingRatio * 100).toFixed(1)}%.`}
          {events.throttlingMaxRatio !== undefined && ` Observed maximum ${(events.throttlingMaxRatio * 100).toFixed(1)}%.`}
          {events.throttlingPeakRatio > 0 && ` Observed P95: ${(events.throttlingPeakRatio * 100).toFixed(1)}%.`}
        </Alert>
      )}
      <CpuBehaviorChips
        throttling={events.throttlingAvailable ? events.throttlingRatio : undefined}
        throttlingMax={events.throttlingAvailable ? events.throttlingMaxRatio : undefined}
        throttlingPeak={events.throttlingAvailable ? events.throttlingPeakRatio : undefined}
        cpuPressure={(events.cpuPressureAvailable ?? events.pressureAvailable) ? events.cpuPressureRatio : undefined}
        cpuPressurePeak={(events.cpuPressureAvailable ?? events.pressureAvailable) ? events.cpuPressurePeakRatio : undefined}
        memoryPressurePeak={(events.memoryPressureAvailable ?? events.pressureAvailable) ? events.memoryPressurePeakRatio : undefined}
        pinned={recommendation.cpuLimitPinned}
        spikes={recommendation.spikes}
      />
      <RecommendationEvidence record={recommendation} source={preview.source ?? 'prometheus'} compact />
      <ResourceTable record={recommendation} />
      <TrendChips trends={recommendation.trends} />
      {recommendation.backtest && <BacktestTable backtest={recommendation.backtest} />}
      <Typography variant="caption" color="text.secondary">
        {recommendation.reason}. Observed P95 CPU {formatMillicores(recommendation.cpuStatisticsMilli.p95)}, peak memory {formatBytes(recommendation.memoryStatisticsBytes.max)},
        from {recommendation.dataQuality.cpuSampleCount} samples over {preview.window.replace(/0m0s$/, '').replace(/h$/, ' h')}.
      </Typography>
      {(recommendation.dataQuality.issues ?? []).map((issue) => <Alert key={issue} severity="warning" variant="outlined">{issue}</Alert>)}
      {(recommendation.warnings ?? []).length > 0 && (
        <Box component="ul" sx={{ m: 0, pl: 2.5, color: 'text.secondary', fontSize: 13 }}>
          {(recommendation.warnings ?? []).map((warning) => <li key={warning}>{warning}</li>)}
        </Box>
      )}
    </Stack>
  )
}

/**
 * Generates a recommendation server-side from live inventory and Prometheus.
 * Every change to the inputs refreshes a dry-run preview, so the policy can be
 * tuned against real usage before anything is stored.
 */
export function GenerateDialog({ open, onClose, onCreated, initialSubject }: GenerateDialogProps) {
  if (!open) return null
  const key = initialSubject && [initialSubject.namespace, initialSubject.kind, initialSubject.workload, initialSubject.container].join('/')
  return <GenerationForm key={key} initialSubject={initialSubject} onClose={onClose} onCreated={onCreated} />
}

function GenerationForm({ onClose, onCreated, initialSubject }: Omit<GenerateDialogProps, 'open'>) {
  const client = useQueryClient()
  const theme = useTheme()
  const fullScreen = useMediaQuery(theme.breakpoints.down('sm'))
  const [subject, setSubject] = useState<Subject | undefined>(initialSubject)
  const [usageWindow, setUsageWindow] = useState('168h')
  const [criticality, setCriticality] = useState('')
  const [profile, setProfile] = useState('balanced')
  const [policy, setPolicy] = useState<Policy>()
  const [customized, setCustomized] = useState(false)
  const [idempotencyKey, setIdempotencyKey] = useState(newIdempotencyKey)

  const profiles = useQuery({
    queryKey: ['policies'],
    queryFn: ({ signal }) => api.get<{ items: PolicyListItem[] }>('/api/v1/policies', { signal }),
    // The endpoint also returns scoped records. Only built-in names are valid as "profile".
    select: ({ items }) => items.filter((item) => item.builtIn),
    staleTime: Infinity,
  })
  const activePolicy = policy ?? profiles.data?.find((item) => item.name === profile)?.policy
  const body = useMemo(() => subject && {
    ...subject, window: usageWindow, profile,
    ...(criticality ? { criticality } : {}),
    ...(customized && policy ? { policy } : {}),
  }, [subject, usageWindow, profile, criticality, customized, policy])
  const debouncedBody = useDebounced(body, 400)
  // Invalidate the decision immediately, even before the next dry run starts.
  const settled = body !== undefined && body === debouncedBody
  const preview = useQuery({
    queryKey: ['generate-preview', debouncedBody],
    enabled: settled,
    queryFn: ({ signal }) => api.post<RecommendationPreview>('/api/v1/recommendations:generate', { ...debouncedBody, dryRun: true }, undefined, signal),
    retry: false,
    staleTime: 0,
  })
  const result = settled && preview.isSuccess && preview.fetchStatus === 'idle' ? preview.data : undefined
  const target = result?.recommendation
  const matches = result?.dryRun === true && body && target && target.namespace === body.namespace && target.kind === body.kind
    && target.workload === body.workload && target.container === body.container
    && (result.window === body.window || result.window === body.window + '0m0s')
  const save = useMutation({
    mutationFn: (request: NonNullable<typeof body>) => api.post<RecommendationRecord>('/api/v1/recommendations:generate', request, idempotencyKey),
    onSuccess: (record) => {
      void client.invalidateQueries({ queryKey: ['resource'] })
      void client.invalidateQueries({ queryKey: ['overview'] })
      void client.invalidateQueries({ queryKey: ['workload-recommendations'] })
      setIdempotencyKey(newIdempotencyKey())
      onCreated(record)
    },
  })
  // Any input change is a different request, so it needs a new key.
  const changed = () => { setIdempotencyKey(newIdempotencyKey()); save.reset() }
  const errorText = (error: unknown, fallback: string) => error instanceof ApiError ? error.message : error ? fallback : undefined
  const previewError = result && !matches
    ? 'The preview does not match the selected container or usage window. Refresh the preview before saving.'
    : settled && errorText(preview.error, 'The preview could not be calculated.')
  const saveError = errorText(save.error, 'The recommendation could not be saved.')

  return (
    <Dialog open onClose={save.isPending ? undefined : onClose} fullWidth maxWidth="lg" fullScreen={fullScreen}>
      <DialogTitle>Generate a recommendation</DialogTitle>
      <DialogContent dividers>
        <Box sx={{ display: 'grid', gridTemplateColumns: { xs: '1fr', md: '5fr 6fr' }, gap: 3 }}>
          <Stack inert={save.isPending} sx={{ gap: 2, minWidth: 0 }}>
            <Typography variant="body2" color="text.secondary">
              KubeRight reads the container's current requests, limits, replicas, and autoscalers from Kubernetes, and its CPU, memory, throttling, restart, and OOM history from Prometheus.
            </Typography>
            {initialSubject
              ? <Typography sx={{ fontWeight: 700 }}>{initialSubject.namespace} / {initialSubject.kind} / {initialSubject.workload} · {initialSubject.container}</Typography>
              : <WorkloadPicker value={subject} onChange={(next) => { setSubject(next); changed() }} />}
            <Stack direction={{ xs: 'column', sm: 'row' }} sx={{ gap: 1.5 }}>
              <TextField select size="small" label="Usage window" value={usageWindow} onChange={(event) => { setUsageWindow(event.target.value); changed() }} sx={{ flex: 1 }}>
                {windows.map((option) => <MenuItem key={option.value} value={option.value}>{option.label}</MenuItem>)}
              </TextField>
              <TextField select size="small" label="Criticality" value={criticality} onChange={(event) => { setCriticality(event.target.value); changed() }} sx={{ flex: 1 }} helperText="High limits reductions to 10%">
                <MenuItem value="">Not specified</MenuItem>
                <MenuItem value="low">Low</MenuItem>
                <MenuItem value="medium">Medium</MenuItem>
                <MenuItem value="high">High</MenuItem>
              </TextField>
            </Stack>
            {profiles.data && activePolicy && (
              <PolicyTuner
                profiles={profiles.data}
                profile={profile}
                policy={activePolicy}
                customized={customized}
                onChange={(nextProfile, nextPolicy, isCustom) => { setProfile(nextProfile); setPolicy(nextPolicy); setCustomized(isCustom); changed() }}
              />
            )}
          </Stack>
          <Box sx={{ minWidth: 0 }}>
            <Stack direction="row" sx={{ alignItems: 'center', justifyContent: 'space-between', mb: 1 }}>
              <Typography variant="h6">Live preview</Typography>
              {matches && <Typography variant="caption" color="text.secondary">Not saved until you choose Save</Typography>}
            </Stack>
            <Divider sx={{ mb: 1.5 }} />
            {subject && (!settled || preview.isFetching) && <LinearProgress sx={{ mb: 1.5 }} aria-label="Calculating preview" />}
            {settled && preview.isPaused && <Alert severity="warning">Waiting for a connection to refresh the preview.</Alert>}
            {!subject && <Typography color="text.secondary">Choose a workload container to see its recommendation.</Typography>}
            {subject && previewError && <Alert severity="error" action={<Button onClick={() => void preview.refetch()}>Retry</Button>}>{previewError}</Alert>}
            {matches && <Box sx={{ overflowX: 'auto' }}><PreviewPanel preview={result} /></Box>}
          </Box>
        </Box>
        {saveError && <Alert severity="error" sx={{ mt: 2 }}>{saveError}</Alert>}
      </DialogContent>
      <DialogActions>
        <Button disabled={save.isPending} onClick={onClose}>Cancel</Button>
        <Button variant="contained" disabled={!matches || save.isPending} onClick={() => { if (matches && body) save.mutate(body) }} startIcon={save.isPending ? <CircularProgress size={16} /> : undefined}>
          Save recommendation
        </Button>
      </DialogActions>
    </Dialog>
  )
}
