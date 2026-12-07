import { createFileRoute, Outlet } from '@tanstack/react-router'

// Layout route: contributes the section breadcrumb for the list and one matrix.
export const Route = createFileRoute('/t/$slug/matrices')({
  staticData: { crumb: 'nav.matrices' },
  component: Outlet,
})
