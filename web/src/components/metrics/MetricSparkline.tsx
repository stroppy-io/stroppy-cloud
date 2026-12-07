import { type DataFrame, FieldColorModeId, FieldType } from '@grafana/data'
import { Sparkline, useTheme2 } from '@grafana/ui'

// One source series per line. The caller supplies a label that describes
// the data even when the plot is read without the canvas or its color.
export function MetricSparkline({
  frame,
  width,
  height,
  label,
  color,
}: {
  frame: DataFrame
  width: number
  height: number
  label: string
  color?: string
}) {
  const theme = useTheme2()
  const x = frame.fields.find((field) => field.type === FieldType.time)
  const y = frame.fields.find((field) => field.type === FieldType.number)
  if (!x || !y || frame.length < 2) return null
  return (
    <span role="img" aria-label={label} title={label} style={{ display: 'inline-flex' }}>
      <Sparkline
        width={width}
        height={height}
        theme={theme}
        sparkline={{ x, y }}
        config={{
          ...y.config,
          custom: { ...y.config.custom, lineWidth: 1, fillOpacity: 12, spanNulls: false },
          color: color ? { mode: FieldColorModeId.Fixed, fixedColor: color } : y.config.color,
        }}
      />
    </span>
  )
}
