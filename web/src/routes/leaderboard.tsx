import { LeaderboardPage } from '@components/leaderboard/LeaderboardPage'
import {
  PACK_RATING_DEFAULTS,
  packRatingSearchSchema,
} from '@components/leaderboard/PackLeaderboard'
import { createFileRoute, stripSearchParams } from '@tanstack/react-router'

// The public rating (no sign-in); the package line, its window and the
// hardware origin live in the URL.
export const Route = createFileRoute('/leaderboard')({
  staticData: { bare: true },
  validateSearch: packRatingSearchSchema,
  search: { middlewares: [stripSearchParams(PACK_RATING_DEFAULTS)] },
  component: () => {
    const search = Route.useSearch()
    const navigate = Route.useNavigate()
    return (
      <LeaderboardPage
        search={search}
        onSearchChange={(next) =>
          void navigate({ search: (prev) => ({ ...prev, ...next }), replace: true })
        }
      />
    )
  },
})
