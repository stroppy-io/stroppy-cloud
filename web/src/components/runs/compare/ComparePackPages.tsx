import { packRunQueries } from '@api/queries/pack-runs'
import type { Schemas } from '@api/types'
import { ErrorState } from '@app/ErrorState'
import { SectionTitle } from '@app/PageHeader'
import {
  type CompareRun,
  compareLabels,
  mergedWindow,
  type PackCompare,
} from '@components/pack-pages/compare-model'
import { RenderedPackPage } from '@components/pack-pages/RenderedPackPage'
import { renderedPageData } from '@components/pack-pages/rendered-page'
import { Stack, Text } from '@grafana/ui'
import { packRowsOf } from '@helpers/pack-rows'
import { useRunTitle } from '@hooks/useRunTitle'
import { useQuery } from '@tanstack/react-query'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

type Column = Schemas['Comparison']['columns'][number]

const noSelect = () => undefined

// The compare pages of the package runs of a comparison: for each pinned
// test among them its page read over every run of that test — a chart
// overlays the runs' series, a stat and the checks are a table by run.
export function ComparePackPages({
  slug,
  columns,
  baseline,
  metrics,
  deadbandPct,
}: {
  slug: string
  columns: readonly Column[]
  baseline: string
  metrics: Schemas['Comparison']['metrics']
  deadbandPct: number
}) {
  const { t, i18n } = useTranslation()
  const runTitle = useRunTitle()
  const pack = useMemo(() => columns.filter((column) => column.pack), [columns])
  const ids = useMemo(() => pack.map((column) => column.run_id), [pack])
  const set = useQuery({
    ...packRunQueries.compare(slug, ids, i18n.language.split('-')[0] === 'ru' ? 'ru' : 'en'),
    enabled: ids.length >= 2,
  })

  if (ids.length < 2 || set.isPending) return null
  if (set.isError || !set.data) {
    return <ErrorState error={set.error} onRetry={() => void set.refetch()} compact />
  }

  const rows = packRowsOf(set.data)
  const labels = compareLabels(
    columns.map((column) => ({
      run_id: column.run_id,
      name: runTitle({ id: column.run_id, pack: column.pack }),
    }))
  )
  const higherIsBetter = (measure: string) =>
    metrics.find((metric) => metric.key === measure)?.higher_is_better

  return (
    <Stack direction="column" gap={2}>
      <SectionTitle>{t('runs.compare.pages')}</SectionTitle>
      <Text color="secondary" variant="bodySmall">
        {t('runs.compare.pagesHint')}
      </Text>
      {[...rows.pages].map(([test, page]) => {
        // The runs of this test that could be read, in the order of the
        // comparison's columns.
        const runs: CompareRun[] = pack.flatMap((column) => {
          const one = rows.runs.get(column.run_id)
          if (!one || one.unavailable || one.test !== test) return []
          const data = renderedPageData({
            widget: undefined,
            frames: one.frames ?? [],
            checks: one.checks ?? [],
            texts: {},
            locals: one.locals,
          })
          return [
            {
              id: column.run_id,
              label: labels.get(column.run_id) ?? column.run_id,
              batch: data.frames,
              checks: (path: string) => data.checks.get(path),
            },
          ]
        })
        const first = runs[0]
        if (!first) return null

        const windows = pack.flatMap((column) => rows.runs.get(column.run_id)?.range ?? [])
        const compare: PackCompare = { runs, baselineId: baseline, deadbandPct, higherIsBetter }

        return (
          <Stack key={test} direction="column" gap={1}>
            <Text weight="medium">{page.texts.title ?? test}</Text>
            <Text color="secondary" variant="bodySmall">
              {test}
            </Text>
            <RenderedPackPage
              page={{
                widget: page.widget,
                frames: [],
                checks: [],
                texts: page.texts,
                locals: rows.runs.get(baseline)?.locals ?? rows.runs.get(runs[0].id)?.locals ?? {},
                range: mergedWindow(windows),
              }}
              path="compare"
              selection={{}}
              onSelect={noSelect}
              height={280}
              // One column: a table by run needs the width.
              compact
              compare={compare}
            />
          </Stack>
        )
      })}
    </Stack>
  )
}
