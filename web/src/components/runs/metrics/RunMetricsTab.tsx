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
import { TelemetryLayout } from '@components/runs/detail/TelemetryLayout'
import { TelemetryToolbar } from '@components/runs/detail/TelemetryToolbar'
import { telemetrySearchSchema } from '@components/runs/detail/telemetry-search'
import { RadioButtonGroup, ToolbarButton } from '@grafana/ui'
import { useTelemetryRange } from '@hooks/useTelemetryRange'
import { useTenant } from '@hooks/useTenant'
import { useIsFetching, useQueryClient } from '@tanstack/react-query'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'
import { MetricsRawDrawer } from './MetricsRawDrawer'
import { liveMetricRefresh, metricReadPolicy } from './metric-read'

// The telemetry window and explorer controls live in the URL.
export const runMetricsSearchSchema = telemetrySearchSchema.extend({
  chartsOnly: z.literal(true).optional().catch(undefined),
  layout: z.enum(['grid', 'list']).default('grid').catch('grid'),
  ...explorerSearchSchema.shape,
})
export type RunMetricsSearch = z.infer<typeof runMetricsSearchSchema>

const PANEL_HEIGHT = { grid: 240, list: 320 } as const

export function RunMetricsTab({
  id,
  search,
  onSearchChange,
}: {
  id: string
  search: RunMetricsSearch
  onSearchChange: (next: Partial<RunMetricsSearch>) => void
}) {
  const { t, i18n } = useTranslation()
  const { slug } = useTenant()
  const range = useTelemetryRange(slug, id, search, onSearchChange)
  const {
    window: { start, end },
    interval,
  } = metricReadPolicy(range)
  const window = useMemo(() => ({ start, end }), [start, end])
  const [raw, setRaw] = useState(false)
  const explorerState = explorerStateOf(search)
  const onExplorerChange = (next: Partial<ExplorerState>) => onSearchChange(explorerSearchOf(next))
  // The picks the test declared come with their words in the reader's language.
  const locale = i18n.language === 'ru' ? 'ru' : 'en'
  const explorerSource = useMemo(
    () => ({
      names: {
        ...runQueries.metricNames(slug, id, { ...window, locale }),
        refetchInterval: interval,
      },
      series: (q: ExplorerSeriesQuery) => ({
        ...runQueries.metricSeries(slug, id, { ...q, ...window }),
        refetchInterval: interval,
      }),
    }),
    [slug, id, window, locale, interval]
  )
  const client = useQueryClient()
  const explorerKey = metricExplorerKey(slug, id)
  const explorerFetching = useIsFetching({ queryKey: explorerKey }) > 0
  const refresh = () => void client.refetchQueries({ queryKey: explorerKey, type: 'active' })

  const toolbar = (
    <TelemetryToolbar
      range={{ ...range, refresh: range.refresh || (range.isLive ? liveMetricRefresh : '') }}
      isLoading={explorerFetching}
      onRefresh={refresh}
      actions={
        <>
          <ToolbarButton
            icon="list-ul"
            variant={search.chartsOnly ? 'default' : 'active'}
            aria-pressed={!search.chartsOnly}
            onClick={() => onSearchChange({ chartsOnly: search.chartsOnly ? undefined : true })}
          >
            {t('runs.metrics.explorer.list')}
          </ToolbarButton>
          <RadioButtonGroup<RunMetricsSearch['layout']>
            size="md"
            value={search.layout}
            options={[
              { value: 'grid', icon: 'apps', ariaLabel: t('runs.metrics.layout.grid') },
              { value: 'list', icon: 'list-ul', ariaLabel: t('runs.metrics.layout.list') },
            ]}
            onChange={(v) => onSearchChange({ layout: v })}
          />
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
      <MetricExplorer
        chartsOnly={search.chartsOnly}
        source={explorerSource}
        state={explorerState}
        onChange={onExplorerChange}
        range={range.range}
        chartHeight={PANEL_HEIGHT[search.layout]}
        layout={search.layout}
      />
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
