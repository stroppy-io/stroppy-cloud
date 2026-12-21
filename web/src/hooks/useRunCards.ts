import { packRunQueries } from '@api/queries/pack-runs'
import type { Run, Schemas } from '@api/types'
import { packRowBatches } from '@helpers/pack-rows'
import { noRunCards, type RunCards, runCardsOf } from '@helpers/run-card'
import { isTerminal } from '@helpers/run-status'
import { useQueries } from '@tanstack/react-query'
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

// How often the card of a live run is read again: its score's series grows.
const liveRefresh = 10_000

function combine(queries: readonly { data?: Schemas['PackRunCards'] }[]): RunCards {
  return runCardsOf(...queries.map(({ data }) => data))
}

// The cards of a list's package runs. A finished run's card does not
// change, so the live interval reads only the live runs; `refresh` is the
// list's own interval for the rest. A list that changes its runs keeps the
// cards it had until the new ones are read.
export function useRunCards(
  slug: string,
  runs: readonly Pick<Run, 'id' | 'status' | 'pack'>[],
  refresh: false | number
): RunCards {
  const { i18n } = useTranslation()
  const locale = i18n.language.split('-')[0] === 'ru' ? 'ru' : 'en'
  const groups = useMemo(() => {
    const pack = runs.filter((r) => r.pack)
    return [
      [true, pack.filter((r) => !isTerminal(r.status)).map((r) => r.id)],
      [false, pack.filter((r) => isTerminal(r.status)).map((r) => r.id)],
    ] as const
  }, [runs])
  const loaded = useQueries({
    queries: groups.flatMap(([live, ids]) =>
      packRowBatches(ids).map((batch) => ({
        ...packRunQueries.cards(slug, batch, locale, live),
        refetchInterval: live ? liveRefresh : refresh,
      }))
    ),
    combine,
  })
  const [last, setLast] = useState({ slug, cards: noRunCards })
  useEffect(() => {
    if (loaded.tests.size > 0) setLast({ slug, cards: loaded })
  }, [loaded, slug])
  if (loaded.tests.size > 0) return loaded
  return last.slug === slug ? last.cards : noRunCards
}
