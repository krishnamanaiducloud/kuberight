import { render, screen } from '@testing-library/react'
import { EvidenceStatusChip, RecommendationEvidence } from './RecommendationEvidence'
import { recommendationEvidenceState, type EvidenceRecord } from './recommendationEvidenceState'

const now = Date.parse('2026-11-01T12:00:00Z')
const live: EvidenceRecord = {
  source: 'prometheus',
  cluster: 'prod-us',
  createdAt: '2026-11-01T11:05:00Z',
  dataQuality: {
    cpuSampleCount: 1900, memorySampleCount: 1898, minimumRequired: 30, sufficient: true, issues: [],
    replicaCoverage: {
      expectedReplicas: 3, discoveredReplicas: 3, observedReplicas: 3, missingReplicas: 0,
      activeReplicas: 3, terminatedReplicas: 0, cpuObservedReplicas: 3, memoryObservedReplicas: 3,
      cpuReplicaCoverage: 1, memoryReplicaCoverage: 1, cpuTemporalCoverage: 0.99, memoryTemporalCoverage: 0.98,
      cpuImbalanceRatio: 1.2, memoryImbalanceRatio: 1.1, complete: true,
    },
  },
  provenance: {
    workloadUid: '6b4f8c9a', workloadGeneration: 14, workloadResourceVersion: '8821',
    sourceSpecFingerprint: 'a'.repeat(64), queryFingerprint: 'b'.repeat(64), policyFingerprint: 'c'.repeat(64),
    optimizerVersion: '2.0.0', observationStart: '2026-10-25T12:00:00Z', observationEnd: '2026-11-01T11:00:00Z',
    expiresAt: '2026-11-02T11:00:00Z',
  },
}

describe('recommendation evidence', () => {
  it('shows a live workload-bound observation window and audit identifiers', () => {
    render(<RecommendationEvidence record={live} now={now} />)
    expect(screen.getByText('Evidence valid')).toBeInTheDocument()
    expect(screen.getByText(/Generation 14 · prod-us/)).toBeInTheDocument()
    expect(screen.getByText('CPU 1,900 · memory 1,898')).toBeInTheDocument()
    expect(screen.getByText('3 of 3 attributed pods observed · complete')).toBeInTheDocument()
    expect(screen.getByRole('group', { name: 'Replica completeness' })).toHaveTextContent('All expected replicas covered')
    expect(screen.getByText('Optimizer')).toBeInTheDocument()
    expect(screen.getByRole('group', { name: 'Technical provenance' })).toHaveTextContent('Spec aaaaaaaaaaaa…')
  })

  it('blocks expired Prometheus evidence but keeps caller evidence explicitly manual', () => {
    const expired = recommendationEvidenceState({ ...live, provenance: { ...live.provenance, expiresAt: '2026-11-01T11:59:59Z' } }, now)
    expect(expired).toMatchObject({ kind: 'expired', canApprove: false })
    expect(recommendationEvidenceState({ source: 'request' }, now)).toMatchObject({ kind: 'caller', canApprove: true })
  })

  it('renders a compact expired status for review tables', () => {
    render(<EvidenceStatusChip record={{ ...live, provenance: { ...live.provenance, expiresAt: '2026-11-01T11:59:59Z' } }} now={now} />)
    expect(screen.getByText('Evidence expired').closest('.MuiChip-root')).toHaveClass('MuiChip-colorError')
  })

  it('explains historical attribution, scaling, and when replicas went unobserved', () => {
    const coverage = live.dataQuality!.replicaCoverage!
    const historical: EvidenceRecord = {
      ...live,
      dataQuality: {
        ...live.dataQuality!,
        replicaCoverage: {
          ...coverage, attribution: 'historical', discoveredReplicas: 8, observedReplicas: 7, revisions: 2, peakExpectedReplicas: 6, minimumExpectedReplicas: 2,
          scalingEvents: 3, identityCoverage: 0.97, cpuReplicaCoverage: 0.874, complete: false, missingReplicas: 1,
          timeline: [
            { start: '2026-10-30T00:00:00Z', end: '2026-10-30T02:00:00Z', expectedReplicas: 3, cpuObservedReplicas: 3, memoryObservedReplicas: 3, populationKnown: 1, activeSteps: 24 },
            { start: '2026-10-30T02:00:00Z', end: '2026-10-30T04:00:00Z', expectedReplicas: 3, cpuObservedReplicas: 1, memoryObservedReplicas: 2, populationKnown: 1, activeSteps: 24 },
            { start: '2026-10-30T04:00:00Z', end: '2026-10-30T06:00:00Z', expectedReplicas: 3, cpuObservedReplicas: 2, memoryObservedReplicas: 3, populationKnown: 1, activeSteps: 24 },
          ],
        },
      },
    }
    render(<RecommendationEvidence record={historical} now={now} />)
    expect(screen.getByText(/Every pod in the window, including replaced ones · 2 revisions/)).toBeInTheDocument()
    expect(screen.getByText('2–6 · 3 scaling changes')).toBeInTheDocument()
    expect(screen.getByRole('group', { name: 'Replica completeness' })).toHaveTextContent('CPU replica-time 87%')
    const gaps = screen.getByLabelText('Coverage gaps')
    // The two adjacent low buckets merge into one range at their lowest share.
    expect(gaps.querySelectorAll('li')).toHaveLength(1)
    expect(gaps).toHaveTextContent('CPU 33%, memory 66%')
  })
})
