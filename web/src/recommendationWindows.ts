import { useState } from 'react'
import { useQuery, skipToken } from '@tanstack/react-query'

const windows = [
  { value: '1h', label: 'Last hour' },
  { value: '24h', label: 'Last 24 hours' },
  { value: '72h', label: 'Last 3 days' },
  { value: '168h', label: 'Last 7 days' },
  { value: '336h', label: 'Last 14 days' },
  { value: '720h', label: 'Last 30 days' },
]

type Limits = { recommendationStepSeconds?: number; maxQueryPoints?: number }

// Use the same inclusive point count as parseWindow on the server.
export function recommendationWindows(limits?: Limits) {
  const step = limits?.recommendationStepSeconds || 300
  const points = limits?.maxQueryPoints || 11000
  return windows.filter(({ value }) => {
    const seconds = Number.parseInt(value, 10) * 3600
    return seconds > step && Math.floor(seconds / step) + 1 <= points
  })
}

export function useRecommendationWindow() {
  // The application shell owns the version request.
  const { data } = useQuery<Limits>({ queryKey: ['version'], queryFn: skipToken })
  const choices = recommendationWindows(data)
  const [selection, setUsageWindow] = useState('')
  const fallback = choices.find((x) => x.value === '168h') ?? choices[0]
  const usageWindow = choices.some((x) => x.value === selection) ? selection : fallback.value
  return { windows: choices, usageWindow, setUsageWindow }
}
