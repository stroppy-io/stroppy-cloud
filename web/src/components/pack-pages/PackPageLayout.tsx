import type { Schemas } from '@api/types'
import { css, cx } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import { Tab, TabsBar, Text, useStyles2 } from '@grafana/ui'
import { type ReactNode, useId } from 'react'
import { activeTab, gridColumns, type PageTabs, visibleChildren, withPageTab } from './layout'

interface Props {
  widget: Schemas['PackWidget']
  // Start with the surface name, or a run-qualified name in a comparison.
  path: string
  selection: PageTabs
  onSelect: (next: PageTabs) => void
  title: (kind: 'section' | 'tab', key: string) => string
  leaf: (widget: Schemas['PackWidget'], path: string) => ReactNode
  // compact: a cell of the run table — a grid there is one line.
  compact?: boolean
}

const stylesOf = (theme: GrafanaTheme2) => ({
  stack: css({
    display: 'grid',
    gridTemplateColumns: 'minmax(0, 1fr)',
    gap: theme.spacing(1),
    minWidth: 0,
  }),
  grid: css({
    display: 'grid',
    gap: theme.spacing(1),
    minWidth: 0,
    '--gap': theme.spacing(1),
    '--cell': theme.spacing(20),
    gridTemplateColumns:
      'repeat(auto-fit, minmax(min(100%, max(var(--cell), var(--column, 0px))), 1fr))',
    '& > *': { minWidth: 0 },
  }),
  // A grid in a cell of the run table is one line: the value beside its
  // sparkline, as the row is read across.
  compact: css({
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'center',
    columnGap: theme.spacing(2),
    rowGap: theme.spacing(1),
  }),
})

// Only the selected tab mounts. The router owns the selections; the release's
// immutable tree gives sibling and nested tab groups stable, distinct paths.
export function PackPageLayout(props: Props) {
  const { widget, path, selection, onSelect, title, leaf, compact } = props
  const styles = useStyles2(stylesOf)
  const id = useId()
  if (widget.kind !== 'tabs' && widget.kind !== 'section' && widget.kind !== 'grid')
    return leaf(widget, path)
  const children = visibleChildren(widget, path, selection).map((child) => (
    <PackPageLayout key={child.path} {...props} {...child} />
  ))
  if (!children.length) return null
  if (widget.kind === 'tabs') {
    if (compact) return <div className={styles.stack}>{children}</div>
    const tabs = widget.tabs ?? []
    const first = tabs[0]
    const selected = activeTab(tabs, selection?.[path])
    if (!selected || !first) return null
    const active = tabs.indexOf(selected)
    const select = (i: number) => onSelect(withPageTab(selection, path, tabs[i].key, first.key))
    return (
      <div className={styles.stack}>
        <TabsBar>
          {tabs.map((tab, i) => (
            <Tab
              key={i}
              id={`${id}-${i}`}
              label={title('tab', tab.key)}
              active={i === active}
              aria-controls={i === active ? `${id}-panel` : undefined}
              onChangeTab={() => select(i)}
              onKeyDown={(event) => {
                const next =
                  event.key === 'ArrowRight'
                    ? (i + 1) % tabs.length
                    : event.key === 'ArrowLeft'
                      ? (i + tabs.length - 1) % tabs.length
                      : event.key === 'Home'
                        ? 0
                        : event.key === 'End'
                          ? tabs.length - 1
                          : undefined
                if (next === undefined) return
                event.preventDefault()
                document.getElementById(`${id}-${next}`)?.focus()
                select(next)
              }}
            />
          ))}
        </TabsBar>
        <div id={`${id}-panel`} role="tabpanel" aria-labelledby={`${id}-${active}`}>
          {children}
        </div>
      </div>
    )
  }
  if (widget.kind === 'section')
    return (
      <section className={styles.stack}>
        {widget.key && (
          <Text element="h3" variant="h5">
            {title('section', widget.key)}
          </Text>
        )}
        {children}
      </section>
    )
  const cols = gridColumns(widget)
  return (
    <div
      className={cx(
        styles.grid,
        compact && styles.compact,
        cols !== undefined &&
          css({ '--column': `calc((100% - ${cols - 1} * var(--gap)) / ${cols})` })
      )}
    >
      {children}
    </div>
  )
}
