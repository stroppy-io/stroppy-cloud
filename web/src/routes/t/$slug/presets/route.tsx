import { createFileRoute, Outlet } from '@tanstack/react-router'

// Layout route: contributes the section breadcrumb for the list and one preset.
export const Route = createFileRoute('/t/$slug/presets')({
  staticData: { crumb: 'nav.presets' },
  component: Outlet,
})
