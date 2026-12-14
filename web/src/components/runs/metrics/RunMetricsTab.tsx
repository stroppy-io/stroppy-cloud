import { keys } from '@api/queries/keys'
import { metricExplorerKey, runQueries } from '@api/queries/runs'
import {
  explorerSearchOf,
  explorerSearchSchema,
  explorerStateOf,
} from '@components/metrics/explorer-search'
import {
  type ExplorerSeriesQuery,
  type ExplorerState,
  MetricExplorer,
} from '@components/metrics/MetricExplorer'
import { PackRunPage, usePackRunPage } from '@components/runs/detail/PackRunPage'
import { TelemetryLayout } from '@components/runs/detail/TelemetryLayout'
import { TelemetryToolbar } from '@components/runs/detail/TelemetryToolbar'
import { telemetrySearchSchema } from '@components/runs/detail/telemetry-search'
import { RadioButtonGroup, ToolbarButton } from '@grafana/ui'
import { useRun } from '@hooks/useRun'
import { useTelemetryRange } from '@hooks/useTelemetryRange'
import { useTenant } from '@hooks/useTenant'
import { useIsFetching, useQueryClient } from '@tanstack/react-query'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'
import { MetricsRawDrawer } from './MetricsRawDrawer'
import { liveMetricRefresh, metricReadPolicy } from './metric-read'
import { type MetricsView, metricsViewOf, metricsViewSearch } from './metrics-view'

// The telemetry window, the explorer controls, the view and the page tabs live in the URL.
export const runMetricsSearchSchema = telemetrySearchSchema.extend({
  layout: z.enum(['grid', 'list']).default('grid').catch('grid'),
  ...explorerSearchSchema.shape,
  ...metricsViewSearch.shape,
})
export type RunMetricsSearch = z.infer<typeof runMetricsSearchSchema>

const PANEL_HEIGHT = { grid: 240, list: 320 } as const
const KEY_SURFACE = 'metrics'

export function RunMetricsTab({
  id,
  search,
  onSearchChange,
}: {
  id: string
  search: RunMetricsSearch
  onSearchChange: (next: Partial<RunMetricsSearch>) => void
}) {
  const { t } = useTranslation()
  const { slug } = useTenant()
  const range = useTelemetryRange(slug, id, search, onSearchChange)
  const {
    window: { start, end },
    interval,
  } = metricReadPolicy(range)
  const window = useMemo(() => ({ start, end }), [start, end])
  const [raw, setRaw] = useState(false)
  const isPackRun = !!useRun(slug, id).data?.pack
  // The test's own page of the metrics that matter; a package that declares none has no widget here.
  const page = usePackRunPage(slug, id, KEY_SURFACE, search.pageTabs, range, isPackRun)
  const hasPage = !!page.data?.widget
  const view = metricsViewOf(search.view, hasPage)
  const explorerState = explorerStateOf(search)
  const onExplorerChange = (next: Partial<ExplorerState>) => onSearchChange(explorerSearchOf(next))
  const explorerSource = useMemo(
    () => ({
      names: { ...runQueries.metricNames(slug, id, window), refetchInterval: interval },
      series: (q: ExplorerSeriesQuery) => ({
        ...runQueries.metricSeries(slug, id, { ...q, ...window }),
        refetchInterval: interval,
      }),
    }),
    [slug, id, window, interval]
  )
  const client = useQueryClient()
  const explorerKey = metricExplorerKey(slug, id)
  const pageKey = [...keys.t(slug), 'runs', 'packPage', id, KEY_SURFACE]
  const fetching = useIsFetching({ queryKey: explorerKey }) + useIsFetching({ queryKey: pageKey })
  const refresh = () => {
    void client.refetchQueries({ queryKey: explorerKey, type: 'active' })
    if (isPackRun) void client.refetchQueries({ queryKey: pageKey, type: 'active' })
  }

  const toolbar = (
    <TelemetryToolbar
      range={{ ...range, refresh: range.refresh || (range.isLive ? liveMetricRefresh : '') }}
      isLoading={fetching > 0}
      onRefresh={refresh}
      actions={
        <>
          {hasPage && (
            <RadioButtonGroup<MetricsView>
              size="md"
              value={view}
              options={[
                { value: 'key', label: t('runs.metrics.view.key') },
                { value: 'all', label: t('runs.metrics.view.all') },
              ]}
              onChange={(v) => onSearchChange({ view: v })}
            />
          )}
          {view === 'all' && (
            <RadioButtonGroup<RunMetricsSearch['layout']>
              size="md"
              value={search.layout}
              options={[
                { value: 'grid', icon: 'apps', ariaLabel: t('runs.metrics.layout.grid') },
                { value: 'list', icon: 'list-ul', ariaLabel: t('runs.metrics.layout.list') },
              ]}
              onChange={(v) => onSearchChange({ layout: v })}
            />
          )}
          <ToolbarButton
            icon="brackets-curly"
            onClick={() => setRaw(true)}
            tooltip={t('runs.metrics.raw.title')}
          >
            {t('runs.metrics.raw.button')}
          </ToolbarButton>
        </>
      }
    />
  )

  return (
    <TelemetryLayout toolbar={toolbar}>
      {view === 'key' && isPackRun ? (
        <PackRunPage
          slug={slug}
          id={id}
          surface={KEY_SURFACE}
          selection={search.pageTabs}
          onSelect={(next) => onSearchChange({ pageTabs: next })}
          range={range}
          height={PANEL_HEIGHT.grid}
        />
      ) : (
        <MetricExplorer
          source={explorerSource}
          state={explorerState}
          onChange={onExplorerChange}
          range={range.range}
          chartHeight={PANEL_HEIGHT[search.layout]}
          layout={search.layout}
        />
      )}
      {raw && (
        <MetricsRawDrawer
          slug={slug}
          runId={id}
          start={start}
          end={end}
          displayWindow={{ start: range.start, end: range.end ?? range.range.to.toISOString() }}
          onClose={() => setRaw(false)}
        />
      )}
    </TelemetryLayout>
  )
}
