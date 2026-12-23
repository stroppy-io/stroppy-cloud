import { createFileRoute, Outlet } from '@tanstack/react-router'

// Layout route: contributes the section breadcrumb for the list, a test and its editor.
export const Route = createFileRoute('/t/$slug/tests')({
  staticData: { crumb: 'nav.tests' },
  component: Outlet,
})
