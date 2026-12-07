import type { DataFrame, TimeRange } from '@grafana/data'
import { Stack, Text, useTheme2 } from '@grafana/ui'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { FrameChart } from './FrameChart'
import { FrameValues } from './FrameValues'
import { percentileBands } from './percentiles'

export function PackPercentiles({
  frames,
  range,
  height,
}: {
  frames: DataFrame[]
  range: TimeRange
  height: number
}) {
  const theme = useTheme2()
  const { t } = useTranslation()
  const groups = useMemo(() => percentileBands(frames, theme.colors.primary.main), [frames, theme])
  if (!groups)
    return (
      <Text color="error" variant="bodySmall">
        {t('packs.pages.badQuantile')}
      </Text>
    )
  if (!groups.length)
    return (
      <Text color="secondary" variant="bodySmall">
        {t('runs.metrics.noData')}
      </Text>
    )
  return (
    <Stack direction="column" gap={2}>
      {groups.map((frame, i) => (
        <BandPlot key={frame.name || i} frame={frame} height={height} range={range} />
      ))}
    </Stack>
  )
}

function BandPlot({
  frame,
  range,
  height,
}: {
  frame: DataFrame
  range: TimeRange
  height: number
}) {
  const { t } = useTranslation()
  const title = frame.name || t('packs.pages.percentiles')
  const frames = useMemo(() => [frame], [frame])
  return (
    <section aria-label={title}>
      <Text element="h4" variant="h6">
        {title}
      </Text>
      <FrameChart frames={frames} height={height} range={range} />
      <FrameValues frame={frame} label={title} height={height} />
    </section>
  )
}
