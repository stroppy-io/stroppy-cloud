import { css } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import { useStyles2 } from '@grafana/ui'

const stylesOf = (theme: GrafanaTheme2) => ({
  pre: css({
    margin: 0,
    padding: theme.spacing(1.5, 2),
    fontFamily: theme.typography.fontFamilyMonospace,
    fontSize: theme.typography.bodySmall.fontSize,
    lineHeight: 1.5,
    whiteSpace: 'pre-wrap',
    wordBreak: 'break-word',
    background: theme.colors.background.canvas,
    border: `1px solid ${theme.colors.border.weak}`,
    borderRadius: theme.shape.radius.default,
    maxHeight: 480,
    overflow: 'auto',
    '@media print': { maxHeight: 'none' },
  }),
})

export function CodeBlock({ children }: { children: string }) {
  const styles = useStyles2(stylesOf)
  return (
    <pre className={styles.pre}>
      <code>{children}</code>
    </pre>
  )
}
