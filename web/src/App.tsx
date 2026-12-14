import { Suspense } from 'react'
import { Navigate, Route, Routes, useLocation } from 'react-router-dom'
import { Box, CircularProgress } from '@mui/material'
import { Shell } from './components/Shell'
import { DataPage } from './components/DataPage'
import { RouteErrorBoundary } from './components/RouteErrorBoundary'
import { navigation } from './navigation'
import { Overview, WorkloadDetail } from './pages/lazyPages'

export function App() {
  const location = useLocation()
  return (
    <Shell>
      <RouteErrorBoundary resetKey={location.pathname}>
        <Suspense fallback={<Box role="status" aria-label="Loading page" sx={{ display: 'grid', placeItems: 'center', minHeight: 240 }}><CircularProgress /></Box>}>
          <Routes>
            {/* Recommendations are the landing view; the overview has its own route. */}
            <Route path="/" element={<Navigate to="/recommendations/cpu" replace />} />
            <Route path="/recommendations" element={<Navigate to="/recommendations/cpu" replace />} />
            <Route path="/overview" element={<Overview />} />
            {navigation.filter((item) => item.path !== '/overview').map((item) => (
              <Route key={item.path} path={item.path} element={item.render ? item.render(item) : <DataPage key={item.path} title={item.label} description={item.description} endpoint={item.endpoint!} columnKeys={item.columnKeys} />} />
            ))}
            <Route path="/workloads/:namespace/:kind/:name" element={<WorkloadDetail />} />
            <Route path="/history" element={<Navigate to="/utilization" replace />} />
            <Route path="/connections" element={<Navigate to="/settings" replace />} />
            <Route path="*" element={<Navigate to="/" replace />} />
          </Routes>
        </Suspense>
      </RouteErrorBoundary>
    </Shell>
  )
}
