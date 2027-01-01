import { formatBytes, formatMillicores } from '../format'
import { Stack, Chip, Box, Typography } from '@mui/material'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { DataPage } from '../components/DataPage'

const columns = [
  'name',
  'namespace',
  'kind',
  'health',
  'readyReplicas',
  'desiredReplicas',
  'cpuRequestMilli',
  'memoryRequestBytes',
  'containers',
] as const

export function Workloads({ title, description }: { title: string; description: string }) {
  const navigate = useNavigate()
  const [query, change] = useSearchParams()
  const shape = query.get('shape') ?? ''
  return (
    <>
      {' '}
      <Stack direction="row" sx={{ flexWrap: 'wrap', gap: 1, px: 3, pt: 2 }}>
        {Object.entries({
          '': 'All templates',
          multiContainer: 'Multi-container',
          initHeavy: 'Init drives scheduling',
          sidecars: 'Native sidecars',
        }).map(([key, label]) => (
          <Chip
            key={key}
            label={label}
            color={key === shape ? 'primary' : 'default'}
            aria-pressed={shape === key}
            onClick={() =>
              change((prev) => {
                const next = new URLSearchParams(prev)
                next.delete('page')
                if (key) next.set('shape', key)
                else next.delete('shape')
                return next
              })
            }
          />
        ))}
      </Stack>
      <DataPage
        title={title}
        description={description}
        endpoint={'/api/v1/workloads' + (shape ? '?shape=' + encodeURIComponent(shape) : '')}
        columnKeys={columns}
        namespaceScope="required"
        onRowClick={(item) =>
          navigate(
            `/workloads/${encodeURIComponent(String(item.namespace))}/${encodeURIComponent(String(item.kind))}/${encodeURIComponent(String(item.name))}`,
          )
        }
      >
        {(data) =>
          data?.reservations?.length ? (
            <Box component="details" sx={{ my: 2, overflowWrap: 'anywhere' }}>
              <summary>Reserved capacity by cluster, namespace and team</summary>
              <Typography variant="body2">
                All matching templates in the permitted scope, across pages. Includes startup and overhead. Excludes
                Jobs and CronJobs.
              </Typography>
              {data.reservations.map((g) => (
                <Typography key={g.scope + '/' + g.name}>
                  {g.scope} · {g.name || 'unassigned'} · {g.pods} desired pods · {formatMillicores(g.cpuMilli)} ·{' '}
                  {formatBytes(g.memoryBytes)}
                </Typography>
              ))}
            </Box>
          ) : null
        }
      </DataPage>
    </>
  )
}
