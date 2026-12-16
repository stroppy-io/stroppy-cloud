import { css, cx } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import { Tooltip, useStyles2 } from '@grafana/ui'
import type { Outcome } from './matrix-model'

export interface GridCell {
  key: string
  // What the cell runs, said on hover and to a screen reader.
  title: string
  // How it went; a planned cell has none.
  outcome?: Outcome
  onClick?: () => void
}

const getStyles = (theme: GrafanaTheme2) => {
  const size = theme.spacing(2)
  return {
    grid: css({
      display: 'grid',
      gridTemplateColumns: 'minmax(0, max-content) minmax(0, 1fr)',
      columnGap: theme.spacing(1.5),
      rowGap: theme.spacing(0.75),
      alignItems: 'center',
      margin: 0,
      padding: 0,
      listStyle: 'none',
    }),
    label: css({
      minWidth: 0,
      maxWidth: theme.spacing(24),
      overflow: 'hidden',
      textOverflow: 'ellipsis',
      whiteSpace: 'nowrap',
      fontSize: theme.typography.bodySmall.fontSize,
      color: theme.colors.text.secondary,
    }),
    row: css({ display: 'contents' }),
    cells: css({ display: 'flex', flexWrap: 'wrap', gap: theme.spacing(0.5) }),
    cell: css({
      width: size,
      height: size,
      padding: 0,
      borderRadius: theme.shape.radius.sm,
      border: `1px solid ${theme.colors.border.medium}`,
      background: theme.colors.background.secondary,
    }),
    button: css({
      cursor: 'pointer',
      '&:focus-visible': {
        outline: `${theme.spacing(0.25)} solid ${theme.colors.primary.main}`,
        outlineOffset: theme.spacing(0.25),
      },
    }),
    completed: css({
      background: theme.colors.success.main,
      borderColor: theme.colors.success.main,
    }),
    failed: css({ background: theme.colors.error.main, borderColor: theme.colors.error.main }),
    refused: css({ background: theme.colors.warning.main, borderColor: theme.colors.warning.main }),
    live: css({ background: theme.colors.info.transparent, borderColor: theme.colors.info.main }),
    cancelled: css({
      background: theme.colors.text.disabled,
      borderColor: theme.colors.text.disabled,
    }),
    missing: css({ background: 'transparent', borderStyle: 'dashed' }),
    unread: css({ background: 'transparent', borderStyle: 'dotted' }),
  }
}

// A matrix as it is: one row per preset, one square per run. Planned
// squares are plain; a launch colours each by how its run went, and a square
// that leads somewhere opens it.
export function MatrixGrid({
  rows,
  label,
}: {
  rows: { key: string; name: string; cells: GridCell[] }[]
  label: string
}) {
  const styles = useStyles2(getStyles)
  return (
    <ul className={styles.grid} aria-label={label}>
      {rows.map(({ key, name, cells }) => (
        <li key={key} className={styles.row}>
          <span className={styles.label} title={name}>
            {name}
          </span>
          <span className={styles.cells}>
            {cells.map((cell) => {
              const tone = cell.outcome && styles[cell.outcome]
              return (
                <Tooltip key={cell.key} content={cell.title} placement="top">
                  {cell.onClick ? (
                    <button
                      type="button"
                      className={cx(styles.cell, styles.button, tone)}
                      aria-label={cell.title}
                      onClick={cell.onClick}
                    />
                  ) : (
                    <span className={cx(styles.cell, tone)} role="img" aria-label={cell.title} />
                  )}
                </Tooltip>
              )
            })}
          </span>
        </li>
      ))}
    </ul>
  )
}
