import { createFileRoute, Outlet } from '@tanstack/react-router'

// Layout route: contributes the breadcrumb of one matrix run.
export const Route = createFileRoute('/t/$slug/matrix-runs')({
  staticData: { crumb: 'nav.matrixRuns' },
  component: Outlet,
})
