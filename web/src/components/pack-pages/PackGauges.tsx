import {
  type DataFrame,
  formattedValueToString,
  getDisplayValueAlignmentFactors,
  VizOrientation,
} from '@grafana/data'
import { BarGauge, BarGaugeDisplayMode, Stack, Text, useTheme2 } from '@grafana/ui'
import { useMeasure } from '@hooks/useMeasure'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { gaugeValues } from './gauges'

export function PackGauges({ frames, height }: { frames: DataFrame[]; height: number }) {
  const { t } = useTranslation()
  const theme = useTheme2()
  const [ref, { width }] = useMeasure()
  const gauges = useMemo(() => gaugeValues(frames, theme), [frames, theme])
  const alignment = useMemo(
    () =>
      getDisplayValueAlignmentFactors(
        gauges.map((g) => ({ name: g.label, field: g.config, display: g.value, hasLinks: false }))
      ),
    [gauges]
  )
  return (
    <div style={{ maxHeight: height, overflow: 'auto' }}>
      <div ref={ref}>
        <Stack direction="column" gap={1}>
          {!gauges.length && (
            <Text color="secondary" variant="bodySmall">
              {t('runs.metrics.noData')}
            </Text>
          )}
          {gauges.map(({ label, value, config, display }, i) => (
            <div key={i}>
              <Text variant="bodySmall">
                {label} · {formattedValueToString(display(config.min))} –{' '}
                {formattedValueToString(display(config.max))}
              </Text>
              {Number.isFinite(value.numeric) ? (
                width > 0 && (
                  <BarGauge
                    width={width}
                    height={theme.spacing.gridSize * 3}
                    orientation={VizOrientation.Horizontal}
                    displayMode={BarGaugeDisplayMode.Basic}
                    theme={theme}
                    field={config}
                    alignmentFactors={alignment}
                    display={display}
                    value={value}
                  />
                )
              ) : (
                <div>{value.text}</div>
              )}
            </div>
          ))}
        </Stack>
      </div>
    </div>
  )
}
