import { publicQueries } from '@api/queries/results'
import type { SharedRun } from '@api/types'
import {
  type ExplorerSearch,
  explorerSearchOf,
  explorerStateOf,
} from '@components/metrics/explorer-search'
import { type ExplorerSeriesQuery, MetricExplorer } from '@components/metrics/MetricExplorer'
import { ReportSection } from '@components/report/ReportPrimitives'
import { dateTime, type TimeRange } from '@grafana/data'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

// The report's window: the run's own span, bounded at now while it is live.
function runRange(run: SharedRun): TimeRange {
  const from = dateTime(run.started_at ?? run.finished_at ?? new Date().toISOString())
  const to = dateTime(run.finished_at ?? new Date())
  return { from, to, raw: { from, to } }
}

// Every series the run collected, searchable — the run page's explorer over
// the share token. The one results view a publication of the old path still
// carries: its segment report and snapshot metrics are gone with the model.
export function ReportExplorer({
  run,
  token,
  index,
  tabbed,
  search,
  onSearchChange,
}: {
  run: SharedRun
  token: string
  index: number
  tabbed?: boolean
  search: ExplorerSearch
  onSearchChange: (next: Partial<ExplorerSearch>) => void
}) {
  const { t } = useTranslation()
  const source = useMemo(
    () => ({
      names: publicQueries.shareMetricNames(token),
      series: (q: ExplorerSeriesQuery) => publicQueries.shareMetricSeries(token, q),
    }),
    [token]
  )
  return (
    <ReportSection
      id="explorer"
      index={index}
      title={t('public.explorer.title')}
      hint={t('public.explorer.hint')}
      tabbed={tabbed}
    >
      <MetricExplorer
        source={source}
        state={explorerStateOf(search)}
        onChange={(next) => onSearchChange(explorerSearchOf(next))}
        range={runRange(run)}
        chartHeight={220}
        height={720}
      />
    </ReportSection>
  )
}
