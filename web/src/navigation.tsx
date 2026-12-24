import type { ReactElement } from 'react'
import { Button } from '@mui/material'
import { Link } from 'react-router-dom'
import { DataPage } from './components/DataPage'
import DashboardOutlined from '@mui/icons-material/DashboardOutlined'
import LanOutlined from '@mui/icons-material/LanOutlined'
import FolderOutlined from '@mui/icons-material/FolderOutlined'
import WorkspacesOutlined from '@mui/icons-material/WorkspacesOutlined'
import QueryStatsOutlined from '@mui/icons-material/QueryStatsOutlined'
import MemoryOutlined from '@mui/icons-material/MemoryOutlined'
import SavingsOutlined from '@mui/icons-material/SavingsOutlined'
import AutoGraphOutlined from '@mui/icons-material/AutoGraphOutlined'
import TuneOutlined from '@mui/icons-material/TuneOutlined'
import ApprovalOutlined from '@mui/icons-material/ApprovalOutlined'
import AccountTreeOutlined from '@mui/icons-material/AccountTreeOutlined'
import HistoryOutlined from '@mui/icons-material/HistoryOutlined'
import SettingsOutlined from '@mui/icons-material/SettingsOutlined'
import SpeedOutlined from '@mui/icons-material/SpeedOutlined'
import MonitorHeartOutlined from '@mui/icons-material/MonitorHeartOutlined'
import LocalFireDepartmentOutlined from '@mui/icons-material/LocalFireDepartmentOutlined'
import PlaylistAddCheckCircleOutlined from '@mui/icons-material/PlaylistAddCheckCircleOutlined'
import InsightsOutlined from '@mui/icons-material/InsightsOutlined'

import {
  Approvals,
  Correlation,
  Efficiency,
  Fleet,
  Forecasting,
  Hotspots,
  Integrations,
  Policies,
  Recommendations,
  Savings,
  Utilization,
  Workloads,
} from './pages/lazyPages'

export type NavItem = {
  label: string
  path: string
  endpoint?: string
  description: string
  icon: ReactElement
  columnKeys?: readonly string[]
  /** A dedicated page; items without one render the generic DataPage. */
  render?: (item: NavItem) => ReactElement
}

const cpuRecommendationColumns = ['namespace', 'workload', 'container', 'currentCpuRequestMilli', 'cpuRequestMilli', 'currentCpuLimitMilli', 'cpuLimitMilli', 'confidence', 'risk', 'reviewStatus', 'createdAt'] as const
const memoryRecommendationColumns = ['namespace', 'workload', 'container', 'currentMemoryRequestBytes', 'memoryRequestBytes', 'currentMemoryLimitBytes', 'memoryLimitBytes', 'confidence', 'risk', 'reviewStatus', 'createdAt'] as const

export const navigation: NavItem[] = [
  { label: 'Overview', path: '/overview', endpoint: '/api/v1/overview', description: 'Verified fleet posture and optimization status', icon: <DashboardOutlined /> },
  { label: 'Efficiency', path: '/efficiency', endpoint: '/api/v1/efficiency', description: 'Requested versus used CPU and memory per namespace, reclaimable capacity, and containers without requests', icon: <SpeedOutlined />, render: (item) => <Efficiency title={item.label} description={item.description} /> },
  { label: 'CPU hotspots', path: '/hotspots', endpoint: '/api/v1/hotspots', description: 'Containers ranked by CPU throttling, usage capped at the limit, and frequent spikes', icon: <LocalFireDepartmentOutlined />, render: (item) => <Hotspots title={item.label} description={item.description} /> },
  { label: 'Workload health', path: '/health', endpoint: '/api/v1/diagnostics', description: 'Observed OOM kills, crash loops, image pull failures, unschedulable pods, evictions, failing readiness, and node problems, most severe first, from live Kubernetes status', icon: <MonitorHeartOutlined />, columnKeys: ['severity', 'category', 'namespace', 'kind', 'workload', 'pod', 'container', 'message', 'restarts', 'since'] },
  { label: 'Clusters', path: '/clusters', endpoint: '/api/v1/clusters', description: 'Registered cluster inventory and scope', icon: <LanOutlined /> },
  { label: 'Namespaces', path: '/namespaces', endpoint: '/api/v1/namespaces', description: 'Namespace inventory confirmed by the Kubernetes API', icon: <FolderOutlined /> },
  { label: 'Workloads', path: '/workloads', endpoint: '/api/v1/workloads', description: 'Deployments, StatefulSets, DaemonSets, ReplicaSets, Jobs, and CronJobs. Select a workload for its containers, usage, and recommendations.', icon: <WorkspacesOutlined />, render: (item) => <Workloads title={item.label} description={item.description} /> },
  { label: 'Utilization', path: '/utilization', endpoint: '/api/v1/metrics/history', description: 'CPU and memory usage from Prometheus against current requests and limits', icon: <QueryStatsOutlined />, render: (item) => <Utilization title={item.label} description={item.description} /> },
  { label: 'Correlation analysis', path: '/correlation', endpoint: '/api/v1/correlation', description: 'How CPU, memory, throttling, latency, traffic, and replicas move together, with rollout and scaling events, forecast accuracy, and the evidence behind each recommendation. Correlation is association, not causation.', icon: <InsightsOutlined />, render: (item) => <Correlation title={item.label} description={item.description} /> },
  { label: 'CPU recommendations', path: '/recommendations/cpu', endpoint: '/api/v1/recommendations', description: 'Explainable CPU requests and limits. Select a row for details and review.', icon: <MemoryOutlined />, columnKeys: cpuRecommendationColumns, render: (item) => <Recommendations title={item.label} description={item.description} columnKeys={item.columnKeys!} /> },
  { label: 'Memory recommendations', path: '/recommendations/memory', endpoint: '/api/v1/recommendations', description: 'Memory sizing with OOM and peak safeguards. Select a row for details and review.', icon: <MemoryOutlined />, columnKeys: memoryRecommendationColumns, render: (item) => <Recommendations title={item.label} description={item.description} columnKeys={item.columnKeys!} /> },
  { label: 'Approvals', path: '/approvals', endpoint: '/api/v1/approvals', description: 'Review queue. Approval records a decision; KubeRight never changes workloads. Apply approved values through GitOps or your deployment process.', icon: <ApprovalOutlined />, render: (item) => <Approvals title={item.label} description={item.description} /> },
  { label: 'Fleet operations', path: '/fleet', endpoint: '/api/v1/fleet/scans', description: 'Schedule and inspect durable, retryable recommendation scans across explicit Kubernetes scopes', icon: <PlaylistAddCheckCircleOutlined />, render: (item) => <Fleet title={item.label} description={item.description} /> },
  { label: 'Savings', path: '/savings', endpoint: '/api/v1/savings', description: 'Request-based cost estimates priced per namespace from OpenCost or operator-configured unit prices; not billing data', icon: <SavingsOutlined />, render: (item) => <Savings title={item.label} description={item.description} /> },
  { label: 'Forecasting', path: '/forecasting', endpoint: '/api/v1/forecasts', description: 'Usage forecasts with validated prediction intervals from the built-in engine', icon: <AutoGraphOutlined />, render: (item) => <Forecasting title={item.label} description={item.description} /> },
  { label: 'Autoscalers', path: '/autoscalers', endpoint: '/api/v1/autoscalers', description: 'HPA, KEDA, and VPA interaction awareness', icon: <TuneOutlined /> },
  { label: 'Policies', path: '/policies', endpoint: '/api/v1/policies', description: 'Scoped recommendation policies: where each applies, its precedence, sizing and stability tuning, and the effective policy for any container', icon: <TuneOutlined />, render: (item) => <Policies title={item.label} description={item.description} /> },
  {
    label: 'GitOps changes', path: '/gitops', endpoint: '/api/v1/gitops/changes', icon: <AccountTreeOutlined />,
    description: 'View changes reported by the inventory provider. Open an approved recommendation to create a pull request or export approved changes from the review queue.',
    render: (item) => (
      <DataPage title={item.label} description={item.description} endpoint={item.endpoint!} actions={
        <>
          <Button component={Link} to="/approvals?reviewStatus=approved">Approved recommendations</Button>
          <Button component={Link} to="/audit?q=gitops.pull_request">Pull request history</Button>
        </>
      } />
    ),
  },
  {
    label: 'Audit history', path: '/audit', endpoint: '/api/v1/audit', icon: <HistoryOutlined />,
    description: 'Security and operational events, newest first. Search by actor, action, resource, namespace, outcome, event ID or request ID.',
    render: (item) => <DataPage title={item.label} description={item.description} endpoint={item.endpoint!} hideSort columnKeys={['timestamp', 'actor', 'action', 'namespace', 'resource', 'outcome', 'requestId', 'id']} />,
  },
  { label: 'Integrations', path: '/settings', endpoint: '/api/v1/settings/integrations', description: 'Live health of every configured and pending integration', icon: <SettingsOutlined />, render: (item) => <Integrations title={item.label} description={item.description} /> },
]
