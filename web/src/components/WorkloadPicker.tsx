import { useDeferredValue, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Alert, Autocomplete, MenuItem, Stack, TextField } from '@mui/material'
import { api, type CollectionEnvelope, type Subject, type WorkloadRecord } from '../api'
import { NamespaceSelect } from './NamespaceSelect'
import { RequestAlert } from './RequestAlert'

type WorkloadPickerProps = {
  value: Subject | undefined
  onChange: (subject: Subject | undefined) => void
}

/**
 * Selects a workload container from live inventory. The selection is only
 * ever names returned by the API; free text is used solely as a search filter.
 */
export function WorkloadPicker({ value, onChange }: WorkloadPickerProps) {
  const [namespace, setNamespace] = useState(value?.namespace ?? '')
  const selectedNamespace = value?.namespace ?? namespace
  const [search, setSearch] = useState(value?.workload ?? '')
  const deferredSearch = useDeferredValue(search)
  const query = useQuery({
    queryKey: ['workload-picker', selectedNamespace, deferredSearch],
    queryFn: ({ signal }) => api.get<CollectionEnvelope>(`/api/v1/workloads?page=1&pageSize=200&sort=name&namespace=${encodeURIComponent(selectedNamespace)}&filter=${encodeURIComponent(deferredSearch)}`, { signal }),
    enabled: selectedNamespace !== '',
    retry: false,
  })
  const options = (deferredSearch === search && query.data?.status?.available !== false
    ? query.data?.items ?? [] : []) as WorkloadRecord[]
  const workload = options.find((option) => option.namespace === value?.namespace
    && option.kind === value.kind && option.name === value.workload) ?? null
  const containers = workload?.containers ?? []

  const selectWorkload = (next: WorkloadRecord | null) => {
    if (!next) setSearch('')
    const first = next?.containers?.[0]?.name
    onChange(next && first ? { namespace: next.namespace, kind: next.kind, workload: next.name, container: first } : undefined)
  }

  return (
    <Stack sx={{ gap: 1.5 }}>
      {query.error && <RequestAlert error={query.error} resource="workloads" namespaceScoped onRetry={() => void query.refetch()} />}
      {query.data?.status?.available === false && (
        <Alert severity="info">{query.data.status.reason ?? 'Workload inventory is unavailable.'}</Alert>
      )}
      <Stack direction={{ xs: 'column', md: 'row' }} sx={{ gap: 1.5 }}>
        <NamespaceSelect
          value={selectedNamespace}
          onChange={(nextNamespace) => {
            setNamespace(nextNamespace)
            setSearch('')
            onChange(undefined)
          }}
          helperText={selectedNamespace === '' ? 'Select a namespace first' : 'Namespace-scoped inventory'}
          sx={{ flex: 1, minWidth: 180 }}
        />
        <Autocomplete
          key={selectedNamespace}
          sx={{ flex: 2, minWidth: 0 }}
          size="small"
          options={options}
          loading={query.isFetching || deferredSearch !== search}
          clearOnBlur={false}
          disabled={selectedNamespace === ''}
          value={workload}
          onChange={(_, next) => selectWorkload(next)}
          onInputChange={(_, text, reason) => {
            if (reason === 'clear') setSearch('')
            if (reason !== 'input') return
            setSearch(text)
            // A filter is not a selection. MUI already clears the value for empty input.
            if (value && text) onChange(undefined)
          }}
          filterOptions={(items) => items}
          isOptionEqualToValue={(option, selected) => option.id === selected.id}
          getOptionDisabled={(option) => !option.containers?.length}
          getOptionLabel={(option) => `${option.namespace} / ${option.kind} / ${option.name}`}
          renderInput={(params) => <TextField {...params} label="Workload" placeholder="Search namespace or name" />}
          noOptionsText={selectedNamespace === '' ? 'Select a namespace first' : query.isError ? 'Inventory could not be loaded' : 'No matching workloads'}
        />
        <TextField
          select
          size="small"
          label="Container"
          sx={{ flex: 1, minWidth: 160 }}
          value={containers.some((container) => container.name === value?.container) ? value?.container ?? '' : ''}
          disabled={!workload || containers.length === 0}
          onChange={(event) => workload && onChange({ namespace: workload.namespace, kind: workload.kind, workload: workload.name, container: event.target.value })}
        >
          {containers.map((container) => <MenuItem key={container.name} value={container.name}>{container.name}</MenuItem>)}
        </TextField>
      </Stack>
    </Stack>
  )
}
