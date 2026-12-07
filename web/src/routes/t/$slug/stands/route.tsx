import { createFileRoute, Outlet } from '@tanstack/react-router'

// Layout route: contributes the section breadcrumb for the list and one stand.
export const Route = createFileRoute('/t/$slug/stands')({
  staticData: { crumb: 'nav.stands' },
  component: Outlet,
})
