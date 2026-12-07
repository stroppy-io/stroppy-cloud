import type { Schemas } from '@api/types'
import type { DataFrame } from '@grafana/data'
import { Text, useTheme2 } from '@grafana/ui'
import { TableNG } from '@grafana/ui/unstable'
import { useMeasure } from '@hooks/useMeasure'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { tableData } from './table-data'

export function PackTable({
  widget,
  frame,
  label,
  height,
}: {
  widget: Schemas['PackWidget']
  frame: DataFrame
  label: string
  height: number
}) {
  const theme = useTheme2()
  const { t } = useTranslation()
  const [ref, { width }] = useMeasure<HTMLElement>()
  const data = useMemo(() => tableData(frame, widget.params, theme), [frame, widget.params, theme])
  return (
    <section ref={ref} style={{ height, minWidth: 0 }} aria-label={label}>
      {data.fields.length === 0 ? (
        <Text color="secondary" variant="bodySmall">
          {t('common.table.noRows')}
        </Text>
      ) : (
        width > 0 && (
          <TableNG
            data={data}
            width={width}
            height={height}
            ariaLabel={label}
            noValue={t('common.table.noRows')}
          />
        )
      )}
    </section>
  )
}
