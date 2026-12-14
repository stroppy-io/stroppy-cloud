import { type PackRunSurface, packRunQueries } from '@api/queries/pack-runs'
import { runQueries } from '@api/queries/runs'
import type { Artifact } from '@api/types'
import { ErrorState } from '@app/ErrorState'
import type { PageTabs } from '@components/pack-pages/layout'
import { RenderedPackPage } from '@components/pack-pages/RenderedPackPage'
import { type PackRunLinks, packRunFiles } from '@components/pack-pages/run-links'
import { LoadingPlaceholder, Stack } from '@grafana/ui'
import { isTerminal } from '@helpers/run-status'
import { useRun } from '@hooks/useRun'
import { useQuery } from '@tanstack/react-query'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { PackRunTimeline, type PackStepWindowSearch } from './PackRunTimeline'
import { type PackRenderRange, packRenderRequest, packRenderWindow } from './pack-run-view'

export { type PackResultsSearch, packResultsSearchSchema } from './pack-run-view'

const liveRefresh = 10_000
const artifactRefresh = 60_000

// Where the run's test steps go relative to the page.
export type PackRunTimelinePlacement = 'none' | 'widget' | 'below'

const noSelect = () => undefined
const noArtifacts: Artifact[] = []

// One surface of a pack run's pinned pages, read by the server together
// with its visible sources and checks. The page refreshes while the run is
// live; its window is the one the telemetry tabs share.
export function usePackRunPage(
  slug: string,
  id: string,
  surface: PackRunSurface,
  selection: PageTabs | undefined,
  range: PackRenderRange | undefined,
  enabled = true
) {
  const { i18n } = useTranslation()
  const terminal = isTerminal(useRun(slug, id).data?.status)
  return useQuery({
    ...packRunQueries.page(
      slug,
      id,
      surface,
      {
        ...packRenderRequest(surface, selection, i18n.language),
        ...packRenderWindow(range),
      },
      terminal
    ),
    enabled,
    refetchInterval: terminal ? false : liveRefresh,
  })
}

// One surface of a pack run's pinned pages, rendered by the server together
// with its visible sources and checks. The page refreshes while the run is
// live; its window is the one the telemetry tabs share.
export function PackRunPage({
  slug,
  id,
  surface,
  selection,
  onSelect = noSelect,
  range,
  height,
  timeline = 'none',
  onStepWindow,
}: {
  slug: string
  id: string
  surface: PackRunSurface
  selection?: PageTabs
  onSelect?: (next: PageTabs) => void
  // The shared telemetry window; absent or default leaves it to the server.
  range?: PackRenderRange
  height: number
  // `widget`: the steps render where the page declares a `steps` widget;
  // `below`: the timeline follows the page whatever it declares.
  timeline?: PackRunTimelinePlacement
  onStepWindow?: (window: PackStepWindowSearch) => void
}) {
  const { t } = useTranslation()
  const terminal = isTerminal(useRun(slug, id).data?.status)
  const page = usePackRunPage(slug, id, surface, selection, range)
  // A declared file links to its artifact once the run has saved it.
  const artifactQuery = runQueries.artifacts(slug, id)
  const artifacts = useQuery({
    ...artifactQuery,
    queryKey: [...artifactQuery.queryKey, terminal ? 'completed' : 'live'],
    staleTime: artifactRefresh,
    refetchInterval: terminal ? false : artifactRefresh,
  })
  const links = useMemo<PackRunLinks>(
    () => ({ slug, id, files: packRunFiles(id, artifacts.data?.data ?? noArtifacts) }),
    [slug, id, artifacts.data]
  )
  if (page.isPending) return <LoadingPlaceholder text={t('common.misc.loading')} />
  if (page.isError)
    return <ErrorState error={page.error} onRetry={() => void page.refetch()} compact />
  const data = page.data
  if (!data.widget) return null
  const stepTimeline = (
    <PackRunTimeline
      slug={slug}
      id={id}
      terminal={terminal}
      texts={data.texts}
      phases={timeline === 'below'}
      onWindow={onStepWindow}
    />
  )
  return (
    <Stack direction="column" gap={2}>
      <RenderedPackPage
        page={data}
        path={surface}
        selection={selection}
        onSelect={onSelect}
        run={links}
        steps={timeline === 'widget' ? stepTimeline : undefined}
        height={height}
      />
      {timeline === 'below' && stepTimeline}
    </Stack>
  )
}
