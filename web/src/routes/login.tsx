import { LoginPage } from '@components/auth/LoginPage'
import { loadPublicConfig } from '@lib/config'
import { createFileRoute } from '@tanstack/react-router'
import { z } from 'zod'

// No auth, no AppShell. The mode decides: the Kratos form, the dev token
// card, or both when development tokens are accepted beside Kratos.
const search = z.object({
  next: z.string().optional().catch(undefined),
  // A login flow Kratos sent the browser back to (provider error, account link).
  flow: z.string().optional().catch(undefined),
})
export const Route = createFileRoute('/login')({
  validateSearch: search,
  staticData: { bare: true },
  loader: async () => {
    const { auth } = await loadPublicConfig()
    return { mode: auth.mode, devUsers: auth.dev_users }
  },
  component: () => {
    const { mode, devUsers } = Route.useLoaderData()
    const { next, flow } = Route.useSearch()
    return <LoginPage mode={mode} devUsers={devUsers} next={next} flow={flow} />
  },
})
