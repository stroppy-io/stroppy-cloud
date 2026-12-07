import { css } from '@emotion/css'
import type { Field } from '@grafana/data'
import {
  BigValue,
  BigValueColorMode,
  BigValueGraphMode,
  BigValueTextMode,
  useTheme2,
} from '@grafana/ui'
import { useMeasure } from '@hooks/useMeasure'
import { useMemo } from 'react'
import { statValue } from './stat-value'

const fill = css({ width: '100%', height: '100%', minWidth: 0, minHeight: 0, overflow: 'hidden' })

export function StatValue({ field }: { field: Field<number | null> }) {
  const theme = useTheme2()
  const [ref, size] = useMeasure()
  const value = useMemo(() => statValue(field, theme), [field, theme])
  return (
    <div ref={ref} className={fill}>
      {size.width > 0 && size.height > 0 && (
        <BigValue
          {...size}
          theme={theme}
          value={value}
          textMode={BigValueTextMode.Value}
          colorMode={
            field.config.color || field.config.thresholds
              ? BigValueColorMode.Value
              : BigValueColorMode.None
          }
          graphMode={BigValueGraphMode.None}
        />
      )}
    </div>
  )
}
