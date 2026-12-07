import type { DataFrame } from '@grafana/data'
import { Stack, Text, useTheme2 } from '@grafana/ui'
import { useEffect, useMemo, useRef } from 'react'
import { useTranslation } from 'react-i18next'
import { mount } from '@/kit/chart'
import '@/kit/tokens.css'
import 'uplot/dist/uPlot.min.css'
import '@/kit/chart.css'
import { barPanels } from './bars'
import { FrameValues } from './FrameValues'

export function PackBars({ frames, height }: { frames: DataFrame[]; height: number }) {
  const theme = useTheme2()
  const { t } = useTranslation()
  const panels = useMemo(() => barPanels(frames, theme), [frames, theme])
  if (!panels)
    return (
      <Text color="error" variant="bodySmall">
        {t('packs.pages.badBar')}
      </Text>
    )
  if (!panels.length)
    return (
      <Text color="secondary" variant="bodySmall">
        {t('runs.metrics.noData')}
      </Text>
    )
  return (
    <Stack direction="column" gap={2}>
      {panels.map((panel, i) => (
        <BarPlot key={i} panel={panel} height={height} />
      ))}
    </Stack>
  )
}

function BarPlot({
  panel,
  height,
}: {
  panel: NonNullable<ReturnType<typeof barPanels>>[number]
  height: number
}) {
  const ref = useRef<HTMLDivElement>(null)
  const theme = useTheme2()
  useEffect(() => {
    if (!ref.current) return
    const chart = mount(ref.current, [panel.series], {
      kind: 'bars',
      categories: panel.categories,
      height,
      label: panel.series.title,
      formatValue: panel.format,
    })
    return () => chart.destroy()
  }, [panel, height])
  return (
    <section data-theme={theme.colors.mode} aria-label={panel.series.title}>
      <Text element="h4" variant="h6">
        {panel.series.title}
      </Text>
      <div ref={ref} />
      <FrameValues frame={panel.table} label={panel.series.title} height={height} />
    </section>
  )
}
