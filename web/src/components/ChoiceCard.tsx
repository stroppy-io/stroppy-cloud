import { css } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import { Stack, Text, useStyles2 } from '@grafana/ui'
import type { ReactNode } from 'react'

const getStyles = (theme: GrafanaTheme2) => ({
  card: css({
    display: 'flex',
    flexDirection: 'column',
    gap: theme.spacing(1.5),
    padding: theme.spacing(2),
    border: `1px solid ${theme.colors.border.weak}`,
    borderRadius: theme.shape.radius.default,
    background: theme.colors.background.primary,
    minWidth: 0,
    transition: theme.transitions.create('border-color', {
      duration: theme.transitions.duration.short,
    }),
    '@media (hover: hover) and (pointer: fine)': {
      '&:hover': { borderColor: theme.colors.border.medium },
    },
    '&:focus-within': { borderColor: theme.colors.border.medium },
  }),
  meta: css({
    fontFamily: theme.typography.fontFamilyMonospace,
    fontSize: theme.typography.bodySmall.fontSize,
    color: theme.colors.text.secondary,
    overflowWrap: 'anywhere',
  }),
  chip: css({
    padding: theme.spacing(0.25, 1),
    borderRadius: theme.shape.radius.pill,
    background: theme.colors.background.secondary,
    fontSize: theme.typography.bodySmall.fontSize,
    fontVariantNumeric: 'tabular-nums',
    whiteSpace: 'nowrap',
  }),
  chipKey: css({ color: theme.colors.text.secondary }),
  // The actions sit at the bottom of every card of a row.
  actions: css({ marginTop: 'auto', paddingTop: theme.spacing(0.5) }),
})

// One thing a person may start: its name, where it comes from, what it says
// of itself, the values it starts with and what can be done with it. Cards of
// a grid align their actions at the bottom.
export function ChoiceCard({
  title,
  meta,
  description,
  values,
  actions,
}: {
  title: NonNullable<ReactNode>
  meta?: ReactNode
  description?: ReactNode
  values?: [string, string][]
  actions: ReactNode
}) {
  const styles = useStyles2(getStyles)
  return (
    <article className={styles.card}>
      <Stack direction="column" gap={0.5}>
        <Text element="h3" variant="h5">
          {title}
        </Text>
        {meta && <span className={styles.meta}>{meta}</span>}
      </Stack>
      {description && <Text color="secondary">{description}</Text>}
      {values && values.length > 0 && (
        <Stack gap={0.5} wrap="wrap">
          {values.map(([key, value]) => (
            <span key={key} className={styles.chip}>
              <span className={styles.chipKey}>{key}</span> {value}
            </span>
          ))}
        </Stack>
      )}
      <div className={styles.actions}>
        <Stack gap={1}>{actions}</Stack>
      </div>
    </article>
  )
}

// The grid the cards stand in: as many columns as fit.
export const choiceGrid = (theme: GrafanaTheme2) =>
  css({
    display: 'grid',
    gridTemplateColumns: `repeat(auto-fill, minmax(${theme.spacing(45)}, 1fr))`,
    gap: theme.spacing(2),
    alignItems: 'stretch',
  })
