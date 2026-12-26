import { settingsQueries } from '@api/queries/settings'
import { QueueSettingsPage } from '@components/settings/QueueSettingsPage'
import { createFileRoute } from '@tanstack/react-router'

export const Route = createFileRoute('/t/$slug/settings/queue')({
  staticData: { crumb: 'settings.tabs.queue' },
  loader: ({ context, params }) =>
    context.queryClient.ensureQueryData(settingsQueries.settings(params.slug)),
  component: QueueSettingsPage,
})
