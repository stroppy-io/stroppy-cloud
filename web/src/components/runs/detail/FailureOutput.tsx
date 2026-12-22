import { css } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import { Button, useStyles2 } from '@grafana/ui'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

// Lines shown before the rest is asked for: what broke is said last.
const LINES_SHOWN = 4

const getStyles = (theme: GrafanaTheme2) => ({
  output: css({
    margin: 0,
    padding: theme.spacing(1),
    background: theme.colors.background.canvas,
    borderRadius: theme.shape.radius.default,
    fontFamily: theme.typography.fontFamilyMonospace,
    fontSize: theme.typography.bodySmall.fontSize,
    whiteSpace: 'pre-wrap',
    overflowWrap: 'anywhere',
  }),
})

// What a failed container printed: its last lines, the whole on demand.
export function FailureOutput({ output }: { output: string }) {
  const s = useStyles2(getStyles)
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const lines = output.split('\n')
  const folded = lines.length > LINES_SHOWN
  return (
    <div>
      <pre className={s.output}>{(open ? lines : lines.slice(-LINES_SHOWN)).join('\n')}</pre>
      {folded && (
        <Button size="sm" fill="text" variant="secondary" onClick={() => setOpen(!open)}>
          {open ? t('runs.pack.outputLess') : t('runs.pack.outputAll', { count: lines.length })}
        </Button>
      )}
    </div>
  )
}
