import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { vi } from 'vitest'
import { GenerateDialog } from './GenerateDialog'

const subject = { namespace: 'shop', kind: 'Deployment', workload: 'checkout', container: 'api' }
const recommendation = {
  ...subject, confidence: 'high', confidenceScore: 0.87, risk: 'low', reason: 'API demand',
  cpuStatisticsMilli: { p95: 300 }, memoryStatisticsBytes: { max: 4e8 },
  dataQuality: { cpuSampleCount: 600, memorySampleCount: 600, sufficient: true, issues: [] },
  cpuRequestMilli: 400, cpuLimitMilli: 800, memoryRequestBytes: 5e8, memoryLimitBytes: 1e9,
  currentCpuRequestMilli: 600, currentCpuLimitMilli: 900, currentMemoryRequestBytes: 8e8, currentMemoryLimitBytes: 1e9,
}
const preview = { dryRun: true, window: '168h0m0s', events: { available: false }, recommendation }

function renderDialog(generate: (init: RequestInit) => Response) {
  vi.stubGlobal('fetch', async (url: string, init: RequestInit) =>
    url.endsWith('/api/v1/policies') ? Response.json({ items: [] }) : generate(init))
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const onCreated = vi.fn()
  render(<QueryClientProvider client={client}>
    <GenerateDialog open initialSubject={subject} onClose={vi.fn()} onCreated={onCreated} />
  </QueryClientProvider>)
  return { onCreated, save: screen.getByRole('button', { name: 'Save recommendation' }) }
}

describe('GenerateDialog', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('shows observed restart, OOM and throttling evidence even with incomplete replica coverage', async () => {
    renderDialog(() => Response.json({
      ...preview,
      events: { available: false, restarts: 3, oomKills: 1, throttlingAvailable: false, throttlingRatio: 0.15, throttlingPeakRatio: 0.32 },
    }))
    expect(await screen.findByText(/At least 3 restarts observed/, {}, { timeout: 5000 })).toBeInTheDocument()
    expect(screen.getByText('1 container with OOM termination')).toBeInTheDocument()
    expect(screen.getByText(/CPU throttling history is incomplete/)).toHaveTextContent('Observed throttling: 15.0%. Observed P95: 32.0%.')
    expect(screen.queryByText(/CPU throttled 0/)).not.toBeInTheDocument()
  })

  it('removes the old preview and blocks saving immediately, before the debounce expires', async () => {
    const calls: unknown[] = []
    const { save } = renderDialog((init) => {
      const body = JSON.parse(String(init.body))
      calls.push(body)
      return Response.json({ ...preview, window: body.window + '0m0s' })
    })
    await screen.findByText(/over 168 h/, {}, { timeout: 5000 })
    expect(save).toBeEnabled()
    fireEvent.mouseDown(screen.getByRole('combobox', { name: 'Usage window' }))
    fireEvent.click(screen.getByRole('option', { name: 'Last 3 days' }))
    expect(save).toBeDisabled()
    expect(screen.queryByText(/over 168 h/)).not.toBeInTheDocument()
    fireEvent.click(save)
    expect(calls).toEqual([{ ...subject, window: '168h', profile: 'balanced', dryRun: true }])
    await screen.findByText(/over 72 h/, {}, { timeout: 5000 })
    expect(save).toBeEnabled()
    expect(calls[1]).toEqual({ ...subject, window: '72h', profile: 'balanced', dryRun: true })
  })

  it.each([
    { ...preview, recommendation: { ...recommendation, container: 'sidecar' } },
    { ...preview, window: '24h0m0s' },
  ])('rejects a mismatched preview and lets the operator refresh it (%#)', async (mismatched) => {
    let attempts = 0
    const { save } = renderDialog(() => Response.json(++attempts === 1 ? mismatched : preview))
    await screen.findByText(/does not match the selected container or usage window/, {}, { timeout: 5000 })
    expect(save).toBeDisabled()
    expect(screen.queryByText(/API demand/)).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    await screen.findByText(/API demand/, {}, { timeout: 5000 })
    expect(save).toBeEnabled()
  })

  it('retries a failed save with the same idempotency key and confirmed inputs', async () => {
    const writes: RequestInit[] = []
    const { save, onCreated } = renderDialog((init) => {
      if (JSON.parse(String(init.body)).dryRun) return Response.json(preview)
      writes.push(init)
      return writes.length === 1
        ? Response.json({ error: { message: 'Temporarily unavailable' } }, { status: 503 })
        : Response.json(recommendation)
    })
    await screen.findByText(/API demand/, {}, { timeout: 5000 })
    fireEvent.click(save)
    await screen.findByText('Temporarily unavailable', {}, { timeout: 5000 })
    expect(onCreated).not.toHaveBeenCalled()
    fireEvent.click(save)
    await waitFor(() => expect(onCreated).toHaveBeenCalledWith(recommendation))
    expect(writes).toHaveLength(2)
    const key = new Headers(writes[0].headers).get('Idempotency-Key')
    expect(key).toMatch(/^ui-/)
    expect(new Headers(writes[1].headers).get('Idempotency-Key')).toBe(key)
    expect(writes[1].body).toBe(writes[0].body)
    expect(JSON.parse(String(writes[1].body))).toEqual({ ...subject, window: '168h', profile: 'balanced' })
  })
})
