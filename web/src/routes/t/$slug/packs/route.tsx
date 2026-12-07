import { createFileRoute, Outlet } from '@tanstack/react-router'

// Layout route: contributes the section breadcrumb for the list and the editor.
export const Route = createFileRoute('/t/$slug/packs')({
  staticData: { crumb: 'nav.packs' },
  component: Outlet,
})
