import type { ReactNode } from 'react'
import { Alert, AlertTitle, Box, Chip, Stack, Table, TableBody, TableCell, TableHead, TableRow, Tooltip, Typography } from '@mui/material'
import CheckCircleOutline from '@mui/icons-material/CheckCircleOutlineOutlined'
import ErrorOutline from '@mui/icons-material/ErrorOutlineOutlined'
import HelpOutline from '@mui/icons-material/HelpOutlineOutlined'
import TuneOutlined from '@mui/icons-material/TuneOutlined'
import RemoveCircleOutline from '@mui/icons-material/RemoveCircleOutlineOutlined'
import type { Assessment, AssessmentStatus, CheckStatus } from '../api'
import { statusColors } from '../chartColors'
import { formatBytes, formatMillicores } from '../format'

const statusText: Record<AssessmentStatus, { label: string; severity: 'success' | 'warning' | 'info' | 'error'; detail: string }> = {
  recommend: { label: 'Recommended', severity: 'success', detail: 'Every validation passed. The change can be reviewed.' },
  hold: { label: 'Hold', severity: 'warning', detail: 'Keep the current settings until the failed checks are resolved.' },
  insufficient_data: { label: 'Insufficient data', severity: 'info', detail: 'There is not enough reliable history for a safe change yet.' },
  unsupported: { label: 'Unsupported', severity: 'error', detail: 'Another controller manages these resources, so KubeRight does not size them.' },
  no_change: { label: 'Right-sized', severity: 'success', detail: 'The current requests and limits are within the minimum meaningful change. No action is needed.' },
}

const checkIcon: Record<CheckStatus, ReactNode> = {
  pass: <CheckCircleOutline fontSize="small" color="success" aria-hidden />,
  fail: <ErrorOutline fontSize="small" sx={{ color: statusColors.critical }} aria-hidden />,
  adjusted: <TuneOutlined fontSize="small" sx={{ color: statusColors.warning }} aria-hidden />,
  unknown: <HelpOutline fontSize="small" sx={{ color: statusColors.neutral }} aria-hidden />,
  not_applicable: <RemoveCircleOutline fontSize="small" sx={{ color: statusColors.neutral }} aria-hidden />,
}

const checkLabel: Record<CheckStatus, string> = { pass: 'Pass', fail: 'Fail', adjusted: 'Adjusted', unknown: 'Unknown', not_applicable: 'Not applicable' }

const share = (value?: number) => (value === undefined ? '—' : `${(value * 100).toFixed(value < 0.1 ? 1 : 0)}%`)
const margin = (value: number) => `${Math.round(value * 100)}%`
const duration = (seconds?: number) => {
  if (seconds === undefined || !Number.isFinite(seconds)) return 'unavailable'
  const hours = seconds / 3600
  return hours >= 48 ? `${(hours / 24).toFixed(1)} days` : `${hours.toFixed(1)} hours`
}
// Long evidence chips wrap on narrow screens instead of being cut off with an ellipsis.
const wrappingChip = { height: 'auto', maxWidth: '100%', '& .MuiChip-label': { whiteSpace: 'normal', overflowWrap: 'anywhere', py: 0.25 } }

/** A pill that names the verdict; used in tables and headers. */
export function AssessmentStatusChip({ status }: { status: AssessmentStatus }) {
  const text = statusText[status]
  return <Chip size="small" color={text.severity} variant={status === 'recommend' ? 'filled' : 'outlined'} label={text.label} />
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <Box>
      <Typography variant="subtitle2" sx={{ mb: 0.75 }}>{title}</Typography>
      {children}
    </Box>
  )
}

/**
 * The verdict and every piece of evidence behind it: quantities, dynamic
 * margins, validation replays, the held-back test, admission and scheduling
 * checks, autoscaler impact, QoS, workload totals, forecast, and validity.
 */
export function AssessmentPanel({ assessment }: { assessment: Assessment }) {
  const text = statusText[assessment.status]
  const savings = assessment.expectedSavings
  const forecast = assessment.forecast
  const cpuConstraint: NonNullable<Assessment['cpuConstraint']> = assessment.cpuConstraint ?? {
    status: 'unknown', signals: [], throttlingAvailable: false, throttlingRatio: 0, throttlingPeakRatio: 0,
    pressureAvailable: false, pressureRatio: 0, pressurePeakRatio: 0, limitSaturationKnown: false, limitPinned: false,
  }
  const memoryRisk = assessment.memoryRisk
  const memoryRiskTone = memoryRisk.limitSeverity === 'critical' ? 'error' : memoryRisk.growthClassification === 'suspicious_growth' || memoryRisk.limitSeverity === 'high' ? 'warning' : 'info'
  return (
    <Stack sx={{ gap: 2 }}>
      <Alert severity={text.severity} variant="outlined">
        <AlertTitle>{text.label} · risk {Math.round(assessment.riskScore * 100)}/100 · valid for {assessment.validFor}</AlertTitle>
        {text.detail}
        {assessment.statusReasons.length > 0 && (
          <Box component="ul" sx={{ m: 0, mt: 0.5, pl: 2.5 }}>
            {assessment.statusReasons.map((reason) => <li key={reason}><Typography variant="body2">{reason}</Typography></li>)}
          </Box>
        )}
      </Alert>

      <Section title="Kubernetes quantities">
        <Box sx={{ overflowX: 'auto' }}>
          <Table size="small" aria-label="Current and recommended quantities" sx={{ '& th, & td': { px: { xs: 0.5, sm: 2 }, fontSize: { xs: '0.8rem', sm: '0.875rem' } } }}>
            <TableHead><TableRow><TableCell /><TableCell>CPU request</TableCell><TableCell>CPU limit</TableCell><TableCell>Memory request</TableCell><TableCell>Memory limit</TableCell></TableRow></TableHead>
            <TableBody>
              {([['Current', assessment.current], ['Recommended', assessment.recommended]] as const).map(([label, values]) => (
                <TableRow key={label}>
                  <TableCell component="th" scope="row">{label}</TableCell>
                  <TableCell><code>{values.cpuRequest}</code></TableCell>
                  <TableCell><code>{values.cpuLimit ?? 'none'}</code></TableCell>
                  <TableCell><code>{values.memoryRequest}</code></TableCell>
                  <TableCell><code>{values.memoryLimit ?? 'none'}</code></TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </Box>
        <Stack direction="row" sx={{ gap: 1, flexWrap: 'wrap', mt: 1 }}>
          <Chip size="small" variant="outlined" label={`Requested CPU ${savings.cpuMilli >= 0 ? 'down' : 'up'} ${formatMillicores(Math.abs(savings.cpuMilli))}, memory ${savings.memoryBytes >= 0 ? 'down' : 'up'} ${formatBytes(Math.abs(savings.memoryBytes))} across replicas; billing changes only when nodes are removed`} color={savings.cpuMilli < 0 || savings.memoryBytes < 0 ? 'warning' : 'default'} sx={wrappingChip} />
          <Chip size="small" variant="outlined" label={`QoS ${assessment.qos.current} → ${assessment.qos.recommended}${assessment.qos.protected ? ' (protected)' : ''}`} />
          {assessment.workload && (
            <Tooltip title="Effective pod requests: init containers by their maximum, sidecars and application containers summed, overhead added, times replicas.">
              <Chip size="small" variant="outlined" label={`Workload ${formatMillicores(assessment.workload.totalCurrentCpuMilli)} → ${formatMillicores(assessment.workload.totalRecommendedCpuMilli)} CPU${assessment.workload.approximate ? ' (container only)' : ''}`} sx={wrappingChip} />
            </Tooltip>
          )}
        </Stack>
      </Section>

      <Section title="Safety margins">
        <Stack direction="row" sx={{ gap: 1, flexWrap: 'wrap' }}>
          {(['cpu', 'memory'] as const).map((resource) => {
            const breakdown = assessment.safetyMargins[resource]
            return (
              <Tooltip key={resource} title={`Base ${margin(breakdown.base)}, variability +${margin(breakdown.variability)}, bursts +${margin(breakdown.burst)}, forecast uncertainty +${margin(breakdown.uncertainty)}, criticality +${margin(breakdown.criticality)}`}>
                <Chip size="small" variant="outlined" label={`${resource === 'cpu' ? 'CPU' : 'Memory'} margin ${margin(breakdown.total)}`} />
              </Tooltip>
            )
          })}
          {forecast && (
            <Chip size="small" variant="outlined" color={forecast.calibrated ? 'default' : 'warning'} sx={wrappingChip}
              label={`${forecast.source === 'ml' ? 'ML' : 'Trend'} forecast ${formatMillicores(forecast.cpuMilli)} CPU${forecast.cpuUpperMilli ? ` (≤ ${formatMillicores(forecast.cpuUpperMilli)})` : ''} over ${forecast.horizon}${forecast.empiricalCoverage !== undefined ? `, ${share(forecast.empiricalCoverage)} held-out coverage` : ''}${forecast.usedForSizing ? ' · used for sizing' : ''}`} />
          )}
        </Stack>
      </Section>

      <Section title="CPU constraint evidence">
        <Alert severity={cpuConstraint.status === 'constrained' ? 'warning' : cpuConstraint.status === 'unknown' ? 'info' : 'success'} variant="outlined">
          <AlertTitle>{cpuConstraint.status === 'constrained' ? 'CPU constraint signals observed' : cpuConstraint.status === 'unknown' ? 'CPU constraint status unknown' : 'No CPU constraint signals observed'}</AlertTitle>
          {cpuConstraint.status === 'unknown'
            ? 'Throttling, CPU pressure, and a configured CPU limit were not available for this assessment.'
            : cpuConstraint.status === 'not_observed'
              ? 'Available signals did not cross the assessment thresholds during this observation window.'
              : 'Observed CPU can understate demand while these signals are present. Signals indicate symptoms and do not establish a root cause.'}
        </Alert>
        <Stack direction="row" sx={{ mt: 1, gap: 1, flexWrap: 'wrap' }}>
          <Chip size="small" variant="outlined" sx={wrappingChip} label={cpuConstraint.throttlingAvailable
            ? `Quota throttling ${share(cpuConstraint.throttlingRatio)} mean · ${share(cpuConstraint.throttlingPeakRatio)} P95 · ${share(cpuConstraint.throttlingMaxRatio)} maximum`
            : 'Quota throttling unavailable'} />
          <Chip size="small" variant="outlined" sx={wrappingChip} label={cpuConstraint.pressureAvailable
            ? `CPU wait pressure ${share(cpuConstraint.pressureRatio)} mean · ${share(cpuConstraint.pressurePeakRatio)} peak`
            : 'CPU wait pressure unavailable'} />
          <Chip size="small" variant="outlined" sx={wrappingChip} label={!cpuConstraint.limitSaturationKnown
            ? 'CPU limit saturation unavailable'
            : cpuConstraint.limitPinned ? 'CPU limit saturation observed' : 'CPU limit saturation not observed'} />
        </Stack>
      </Section>

      <Section title="Memory growth and limit risk">
        <Alert severity={memoryRiskTone} variant="outlined">
          <AlertTitle>
            {memoryRisk.growthClassification === 'suspicious_growth' ? 'Sustained memory growth detected' : memoryRisk.growthClassification === 'stable_or_unconfirmed' ? 'No significant growth trend detected' : 'Memory growth evidence is insufficient'}
            {' · '}limit status: {memoryRisk.limitStatus.replaceAll('_', ' ')}
          </AlertTitle>
          {memoryRisk.timeToLimitSeconds !== undefined
            ? `Linear estimate: about ${duration(memoryRisk.timeToLimitSeconds)} to the configured limit; approximate slope range ${duration(memoryRisk.fastBoundSeconds)} to ${duration(memoryRisk.slowBoundSeconds)}.`
            : memoryRisk.limitStatus === 'no_limit_configured'
              ? 'No memory limit is configured, so time-to-limit cannot be estimated.'
              : memoryRisk.limitStatus === 'sample_at_or_above_limit'
                ? 'The latest working-set sample reached or exceeded the configured limit.'
                : 'No defensible time-to-limit estimate is available from this history.'}
          {' '}Growth confidence: {memoryRisk.growthConfidence}; limit estimate confidence: {memoryRisk.limitConfidence}.
          {' '}This trend may indicate a leak but cannot confirm one. A linear crossing is not a guaranteed OOM time.
        </Alert>
        <Stack direction="row" sx={{ mt: 1, gap: 1, flexWrap: 'wrap' }}>
          <Chip size="small" variant="outlined" label={`Growth ${formatBytes(Math.abs(memoryRisk.growthBytesPerDay))}/day${memoryRisk.growthBytesPerDay < 0 ? ' decrease' : ' increase'}`} />
          <Chip size="small" variant="outlined" label={`Current ${formatBytes(memoryRisk.currentBytes)}`} />
          <Chip size="small" variant="outlined" label={`Peak ${formatBytes(memoryRisk.peakBytes)}`} />
          <Chip size="small" variant="outlined" label={`Limit ${memoryRisk.limitBytes > 0 ? formatBytes(memoryRisk.limitBytes) : 'not set'}`} />
          <Chip size="small" variant="outlined" label={`Headroom ${formatBytes(memoryRisk.headroomBytes)}`} />
          <Chip size="small" variant="outlined" label={memoryRisk.oomHistoryAvailable ? `Containers with OOM termination ${memoryRisk.oomKills}` : 'OOM history unavailable'} />
          <Chip size="small" variant="outlined" label={`Memory PSI ${memoryRisk.memoryPressureAvailable ? `${share(memoryRisk.memoryPressurePeakRatio)} peak reclaim stall` : 'unavailable'}`} />
          <Chip size="small" variant="outlined" label={`Trend R² ${memoryRisk.trendRSquared.toFixed(2)} · ${duration(memoryRisk.observationSeconds)} observed`} />
        </Stack>
        {(memoryRisk.supportingEvidence.length > 0 || memoryRisk.contradictoryEvidence.length > 0) && (
          <Box component="ul" sx={{ mt: 1, mb: 0, pl: 2.5 }}>
            {memoryRisk.supportingEvidence.map((item) => <li key={`support-${item}`}><Typography variant="body2">Evidence: {item}</Typography></li>)}
            {memoryRisk.contradictoryEvidence.map((item) => <li key={`limit-${item}`}><Typography variant="body2" color="text.secondary">Limitation: {item}</Typography></li>)}
          </Box>
        )}
      </Section>

      <Section title="Compatibility checks">
        <Stack sx={{ gap: 0.75 }}>
          {assessment.checks.map((check) => (
            <Stack key={check.name} direction="row" sx={{ gap: 1, alignItems: 'flex-start' }}>
              {checkIcon[check.status]}
              <Box sx={{ minWidth: 0 }}>
                <Typography variant="body2" sx={{ fontWeight: 650 }}>{check.name} · {checkLabel[check.status]}</Typography>
                <Typography variant="body2" color="text.secondary" sx={{ overflowWrap: 'anywhere' }}>{check.detail}</Typography>
              </Box>
            </Stack>
          ))}
          {assessment.autoscaling.hpa && <Typography variant="body2" color="text.secondary">HPA: {assessment.autoscaling.hpa.detail}</Typography>}
          {assessment.autoscaling.keda && <Typography variant="body2" color="text.secondary">KEDA: {assessment.autoscaling.keda}</Typography>}
          {assessment.autoscaling.vpa && <Typography variant="body2" color="text.secondary">VPA: {assessment.autoscaling.vpa}</Typography>}
        </Stack>
      </Section>

      <Section title="Backtests">
        <Box sx={{ overflowX: 'auto' }}>
          <Table size="small" aria-label="Validation replays">
            <TableHead><TableRow><TableCell>Window</TableCell><TableCell>Samples</TableCell><TableCell>CPU above request</TableCell><TableCell>Memory above request</TableCell><TableCell>Memory above limit</TableCell><TableCell>Result</TableCell></TableRow></TableHead>
            <TableBody>
              {assessment.validation.map((window) => (
                <TableRow key={window.window}>
                  <TableCell>{window.window}</TableCell>
                  <TableCell>{window.samples.toLocaleString()}</TableCell>
                  <TableCell>{share(window.cpuOverRequest)}</TableCell>
                  <TableCell>{share(window.memoryOverRequest)}</TableCell>
                  <TableCell>{share(window.memoryOverLimit)}</TableCell>
                  <TableCell>{window.passed ? 'Pass' : <Tooltip title={window.detail ?? ''}><span>Fail</span></Tooltip>}</TableCell>
                </TableRow>
              ))}
              <TableRow>
                <TableCell>Held-back {assessment.outOfSample.performed ? `${assessment.outOfSample.testSamples.toLocaleString()} samples` : 'test'}</TableCell>
                <TableCell>{assessment.outOfSample.performed ? `${assessment.outOfSample.trainSamples.toLocaleString()} to size` : '—'}</TableCell>
                <TableCell>{share(assessment.outOfSample.cpuOverRequest)}</TableCell>
                <TableCell>{share(assessment.outOfSample.memoryOverRequest)}</TableCell>
                <TableCell>{share(assessment.outOfSample.memoryOverLimit)}</TableCell>
                <TableCell>{assessment.outOfSample.performed ? (assessment.outOfSample.passed ? 'Pass' : 'Fail') : 'Not run'}</TableCell>
              </TableRow>
            </TableBody>
          </Table>
        </Box>
        <Typography variant="caption" color="text.secondary">{assessment.outOfSample.detail}</Typography>
      </Section>

      <Section title="Why">
        <Box component="ul" sx={{ m: 0, pl: 2.5 }}>
          {assessment.explanation.map((line) => <li key={line}><Typography variant="body2">{line}</Typography></li>)}
        </Box>
      </Section>
    </Stack>
  )
}
