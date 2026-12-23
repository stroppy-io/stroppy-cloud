import { type DataFrame, FieldColorModeId, FieldType } from '@grafana/data'
import { Sparkline, useTheme2 } from '@grafana/ui'
import { sparklineField } from './sparkline'

// One source series per line. The caller supplies a label that describes
// the data even when the plot is read without the canvas or its color.
export function MetricSparkline({
  frame,
  width,
  height,
  label,
  color,
  lineWidth = 1,
  fillOpacity = 12,
}: {
  frame: DataFrame
  width: number
  height: number
  label: string
  color?: string
  lineWidth?: number
  fillOpacity?: number
}) {
  const theme = useTheme2()
  const x = frame.fields.find((field) => field.type === FieldType.time)
  const values = frame.fields.find((field) => field.type === FieldType.number)
  const y = values && sparklineField(values)
  if (!x || !y) return null
  return (
    <span role="img" aria-label={label} title={label} style={{ display: 'inline-flex' }}>
      <Sparkline
        width={width}
        height={height}
        theme={theme}
        sparkline={{ x, y }}
        config={{
          ...y.config,
          custom: { ...y.config.custom, lineWidth, fillOpacity, spanNulls: false },
          // A series with no colour of its own draws in the primary colour:
          // a line in the default grey reads as disabled.
          color:
            color || !y.config.color
              ? { mode: FieldColorModeId.Fixed, fixedColor: color ?? theme.colors.primary.main }
              : y.config.color,
        }}
      />
    </span>
  )
}
