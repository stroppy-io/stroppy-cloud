import { css, cx } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import { Text, useStyles2 } from '@grafana/ui'
import type { ReactNode } from 'react'

const getStyles = (theme: GrafanaTheme2) => {
  const head = {
    display: 'flex',
    alignItems: 'baseline',
    gap: theme.spacing(1.5),
    minWidth: 0,
    padding: theme.spacing(1.5, 0),
  }
  return {
    section: css({
      borderBottom: `1px solid ${theme.colors.border.weak}`,
      '&:last-child': { borderBottom: 'none' },
    }),
    head: css(head),
    summary: css({
      ...head,
      cursor: 'pointer',
      listStyle: 'none',
      '&::-webkit-details-marker': { display: 'none' },
      // A chevron drawn by the border of a square, turned down when open.
      '&::after': {
        content: '""',
        marginLeft: 'auto',
        alignSelf: 'center',
        flex: 'none',
        width: theme.spacing(1),
        height: theme.spacing(1),
        borderRight: `${theme.spacing(0.25)} solid ${theme.colors.text.secondary}`,
        borderBottom: `${theme.spacing(0.25)} solid ${theme.colors.text.secondary}`,
        transform: 'rotate(-45deg)',
        transition: theme.transitions.create('transform', {
          duration: theme.transitions.duration.short,
        }),
      },
      'details[open] > &::after': { transform: 'rotate(45deg)' },
      '&:focus-visible': {
        outline: `${theme.spacing(0.25)} solid ${theme.colors.primary.main}`,
        outlineOffset: theme.spacing(0.5),
      },
    }),
    value: css({
      minWidth: 0,
      overflow: 'hidden',
      textOverflow: 'ellipsis',
      whiteSpace: 'nowrap',
    }),
    body: css({
      display: 'flex',
      flexDirection: 'column',
      gap: theme.spacing(1),
      paddingBottom: theme.spacing(2),
      minWidth: 0,
      // A checkbox is as wide as its label, not the section.
      '& > label': { alignSelf: 'flex-start' },
    }),
  }
}

// One part of a long form: its name, and when folded, what it holds now, so
// a filled part is read without opening it. Without `folded` the part is
// always open.
export function FormSection({
  title,
  value,
  folded,
  children,
  className,
  level = 'h3',
}: {
  title: string
  // A part inside another part is one step lower.
  level?: 'h3' | 'h4'
  value?: ReactNode
  folded?: boolean
  children: ReactNode
  className?: string
}) {
  const styles = useStyles2(getStyles)
  const head = (
    <>
      <Text element={level} variant={level === 'h3' ? 'h5' : 'h6'}>
        {title}
      </Text>
      {value && (
        <span className={styles.value} title={typeof value === 'string' ? value : undefined}>
          <Text color="secondary">{value}</Text>
        </span>
      )}
    </>
  )
  if (folded === undefined)
    return (
      <section className={cx(styles.section, className)}>
        <div className={styles.head}>{head}</div>
        <div className={styles.body}>{children}</div>
      </section>
    )
  return (
    <details className={cx(styles.section, className)} open={!folded || undefined}>
      <summary className={styles.summary}>{head}</summary>
      <div className={styles.body}>{children}</div>
    </details>
  )
}
