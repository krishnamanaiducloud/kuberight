import { useContext } from 'react'
import { SessionContext } from '../session'
import { useLayoutEffect, useRef, useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { useQueryClient } from '@tanstack/react-query'
import {
  Alert, Box, Button, CircularProgress, Dialog, DialogActions, DialogContent, DialogTitle, Stack, Tab, Tabs, TextField, Typography,
} from '@mui/material'
import FileDownloadOutlined from '@mui/icons-material/FileDownloadOutlined'
import { api, ApiError, type RecommendationRecord } from '../api'
import { DataPage } from '../components/DataPage'
import { RecommendationDrawer } from '../components/RecommendationDrawer'
import { EvidenceStatusChip } from '../components/RecommendationEvidence'
import { evidenceRecordFromRow, recommendationEvidenceState } from '../components/recommendationEvidenceState'
import { downloadText, yamlPatch } from '../format'

const statuses = [
  { value: 'pending', label: 'Awaiting review' },
  { value: 'approved', label: 'Approved' },
  { value: 'rejected', label: 'Rejected' },
  { value: 'all', label: 'All' },
] as const

const columns = ['namespace', 'workload', 'container', 'cpuRequestMilli', 'memoryRequestBytes', 'risk', 'evidence', 'reviewStatus', 'createdBy', 'reviewedBy', 'createdAt'] as const
const evidenceColumns = {
  evidence: { label: 'Evidence', render: (item: Record<string, unknown>) => <EvidenceStatusChip record={evidenceRecordFromRow(item)} /> },
}

type Outcome = { succeeded: number; failures: string[] }

/** Fetch only complete, approved results for the chosen namespace and search. */
async function approvedRecommendations(namespace: string, filter: string, signal: AbortSignal): Promise<RecommendationRecord[]> {
  const params = new URLSearchParams({ reviewStatus: 'approved', latest: 'true', pageSize: '200' })
  if (namespace) params.set('namespace', namespace)
  if (filter) params.set('filter', filter)
  const records: RecommendationRecord[] = []
  let total: number | undefined
  for (let page = 1; page <= 50; page++) {
    params.set('page', String(page))
    const result = await api.get<{ items: RecommendationRecord[]; pagination: { total: number }; status?: { available: boolean } }>(
      `/api/v1/recommendations?${params}`, { signal },
    )
    total ??= result.pagination.total
    if (result.status?.available === false || result.pagination.total !== total ||
        result.items.some((item) => item.reviewStatus !== 'approved' || (namespace && item.namespace !== namespace))) {
      throw new Error('Approved results changed or do not match the requested scope. Refresh and retry.')
    }
    records.push(...result.items)
    if (records.length === total && new Set(records.map((item) => item.id)).size === total) return records
    if (records.length >= total || result.items.length === 0) break
  }
  throw new Error('The approved export is incomplete. Narrow the search and retry.')
}

type ApprovalsProps = { title: string; description: string }
type ReviewStatus = (typeof statuses)[number]['value']

export function Approvals(props: ApprovalsProps) {
  const [params] = useSearchParams()
  const namespace = params.get('namespace')?.trim() ?? ''
  const scopeReady = Boolean(namespace) || params.get('scope') === 'all'
  const status = statuses.find(({ value }) => value === params.get('reviewStatus'))?.value ?? 'pending'
  // Drawers, rejection drafts and in-flight results belong to just one queue.
  return <ReviewQueue key={`${status}:${namespace}:${scopeReady}`} {...props} namespace={namespace} scopeReady={scopeReady} status={status} />
}

function ReviewQueue({ title, description, namespace, scopeReady, status }: ApprovalsProps & {
  namespace: string; scopeReady: boolean; status: ReviewStatus
}) {
  const client = useQueryClient()
  const [params, setParams] = useSearchParams()
  const filter = params.get('q') ?? ''
  const [selected, setSelected] = useState<string>()
  const [checked, setChecked] = useState<Set<string>>(new Set())
  const session = useContext(SessionContext)
  const viewer = session?.role === "viewer"
  const [reason,setReason] = useState('')
  const [rejecting, setRejecting] = useState(false)
  const [comment, setComment] = useState('')
  const [busy, setBusy] = useState(false)
  const [outcome, setOutcome] = useState<Outcome>()
  const [exportError, setExportError] = useState<string>()
  const [exporting, setExporting] = useState(false)
  const activeExport = useRef<AbortController | null>(null)
  useLayoutEffect(() => () => activeExport.current?.abort(), [namespace, filter, scopeReady])

  const cancelRejection = () => {
    if (busy) return
    setRejecting(false)
    setComment('')
  }

  const review = async (decision: 'approve' | 'reject') => {
    setBusy(true)
    setOutcome(undefined)
    const result: Outcome = { succeeded: 0, failures: [] }
    for (const id of checked) {
      try {
        await api.post(`/api/v1/recommendations/${id}/review`, { decision, comment: decision === 'reject' ? comment.trim() : reason.trim() })
        void client.invalidateQueries({ queryKey: ['recommendation', id] })
        result.succeeded++
      } catch (error) {
        result.failures.push(error instanceof ApiError ? error.message : `${id}: request failed`)
      }
    }
    setBusy(false)
    setRejecting(false)
    setComment('')
    setChecked(new Set())
    setOutcome(result)
    void client.invalidateQueries({ queryKey: ['resource'] })
    void client.invalidateQueries({ queryKey: ['overview'] })
  }

  const exportApproved = async () => {
    if (!scopeReady || exporting) return
    const controller = new AbortController()
    activeExport.current = controller
    setExporting(true)
    setExportError(undefined)
    try {
      const records = await approvedRecommendations(namespace, filter, controller.signal)
      if (controller.signal.aborted) return
      if (records.length === 0) {
        setExportError('There are no approved recommendations to export.')
        return
      }
      const patches = yamlPatch(records)
      if (!patches) {
        setExportError('None of the approved workloads support YAML patch export.')
        return
      }
      downloadText('kuberight-approved-patches.yaml', patches)
    } catch (error) {
      if (!controller.signal.aborted) setExportError(error instanceof Error ? error.message : 'Approved recommendations could not be exported.')
    } finally {
      activeExport.current = null
      setExporting(false)
    }
  }

  const uniqueFailures = outcome ? [...new Set(outcome.failures)] : []

  return (
    <>
      <DataPage
        title={title}
        description={description}
        endpoint={`/api/v1/approvals?reviewStatus=${status}`}
        columnKeys={columns}
        customColumns={evidenceColumns}
        namespaceScope="required"
        onRowClick={(item) => setSelected(String(item.id))}
        selection={!viewer && status === 'pending' ? {
          selected: checked,
          disabled: busy,
          onChange: (next) => {
            if (!next.size) cancelRejection()
            setChecked(next)
          },
          isSelectable: (item) => {
            const assessment = item.assessment as RecommendationRecord['assessment']
            return item.reviewStatus === 'pending' && (!namespace || item.namespace === namespace) &&
              (!assessment || assessment.status === 'recommend') &&
              recommendationEvidenceState(evidenceRecordFromRow(item)).canApprove
          },
        } : undefined}
        actions={<Button disabled={!scopeReady || exporting || busy} startIcon={<FileDownloadOutlined />} onClick={() => void exportApproved()}>Export approved</Button>}
      >
        <Box sx={{ mb: 2, borderBottom: 1, borderColor: 'divider' }}>
          <Tabs value={status} onChange={(_, next) => {
            const firstPage = new URLSearchParams(params)
            firstPage.delete('page')
            if (next === 'pending') firstPage.delete('reviewStatus')
            else firstPage.set('reviewStatus', next)
            setParams(firstPage, { replace: true })
          }} variant="scrollable" allowScrollButtonsMobile aria-label="Review status">
            {statuses.map((item) => <Tab key={item.value} value={item.value} label={item.label} />)}
          </Tabs>
        </Box>
        {viewer && <Alert severity="info">Viewing only. An operator or administrator can review recommendations.</Alert>}
        {exportError && <Alert severity="info" sx={{ mb: 2 }} onClose={() => setExportError(undefined)}>{exportError}</Alert>}
        {outcome && (
          <Alert severity={uniqueFailures.length ? 'warning' : 'success'} sx={{ mb: 2 }} onClose={() => setOutcome(undefined)}>
            {outcome.succeeded} recommendation{outcome.succeeded === 1 ? '' : 's'} reviewed.
            {uniqueFailures.length > 0 && ` ${outcome.failures.length} could not be reviewed: ${uniqueFailures.join('; ')}`}
          </Alert>
        )}
        {status === 'pending' && checked.size > 0 && (
          <Stack direction={{ xs: 'column', sm: 'row' }} sx={{ gap: 1, alignItems: { sm: 'center' }, mb: 2, p: 1.5, border: '1px solid', borderColor: 'divider', borderRadius: 2 }}>
            <Typography sx={{ flexGrow: 1 }}>{checked.size} selected</Typography>
            {session?.protected && <TextField size="small" label="Approval reason" value={reason} onChange={e=>setReason(e.target.value)} required/>}
            <Button variant="contained" color="success" disabled={busy || (session?.protected && !reason.trim())} onClick={() => void review('approve')} startIcon={busy ? <CircularProgress size={16} /> : undefined}>Approve selected</Button>
            <Button variant="outlined" color="error" disabled={busy} onClick={() => setRejecting(true)}>Reject selected</Button>
            <Button disabled={busy} onClick={() => setChecked(new Set())}>Clear</Button>
          </Stack>
        )}
        {status === 'pending' && <Alert severity="info" variant="outlined" sx={{ mb: 2 }}>Expired or unverifiable Prometheus recommendations cannot be selected for approval. Assessments must also allow approval. Open a row to inspect its evidence and regenerate it.</Alert>}
      </DataPage>
      <Dialog open={rejecting} onClose={cancelRejection} fullWidth maxWidth="sm">
        <DialogTitle>Reject {checked.size} recommendation{checked.size === 1 ? '' : 's'}</DialogTitle>
        <DialogContent>
          <TextField autoFocus fullWidth multiline minRows={3} label="Reason" helperText="Recorded with each rejection in the audit trail" value={comment} onChange={(event) => setComment(event.target.value)} slotProps={{ htmlInput: { maxLength: 1024 } }} sx={{ mt: 1 }} />
        </DialogContent>
        <DialogActions>
          <Button disabled={busy} onClick={cancelRejection}>Cancel</Button>
          <Button color="error" variant="contained" disabled={busy || comment.trim() === ''} onClick={() => void review('reject')}>Reject</Button>
        </DialogActions>
      </Dialog>
      <RecommendationDrawer id={selected} onClose={() => setSelected(undefined)} />
    </>
  )
}
