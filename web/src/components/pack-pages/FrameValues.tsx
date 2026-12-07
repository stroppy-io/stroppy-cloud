import type { DataFrame } from '@grafana/data'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { PackTable } from './PackTable'

// A chart and its accessible table consume the same frame. Mount the table
// only on request so a dashboard does not render every value twice.
export function FrameValues({
  frame,
  label,
  height,
}: {
  frame: DataFrame
  label: string
  height: number
}) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  return (
    <details onToggle={(event) => setOpen(event.currentTarget.open)}>
      <summary>{t('common.table.view')}</summary>
      {open && <PackTable frame={frame} widget={{ kind: 'table' }} label={label} height={height} />}
    </details>
  )
}
