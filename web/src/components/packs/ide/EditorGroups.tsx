// The editor area: one or two groups side by side, each with its tabs, a
// Monaco editor the controller owns (this component only gives it an
// element), the file's inspection counts and the breadcrumbs.

import { css, cx } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import { ContextMenu, IconButton, Menu, Text, useStyles2 } from '@grafana/ui'
import { type DragEvent, Fragment, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { getChrome } from './chrome'
import type { Group, IdeController } from './controller'
import { FileIcon, IdeIcon } from './IdeIcon'
import { keyLabel } from './keybindings'
import { pathAt } from './symbols'
import { useIde } from './useIde'

const TAB_DRAG = 'application/x-stroppy-tab'

// A group's index is its identity: the editor in it lives as long as it.
const GROUPS = [0, 1] as const

export function EditorGroups({ controller }: { controller: IdeController }) {
  const state = useIde(controller)
  const styles = useStyles2(getStyles)
  return (
    <div className={styles.groups}>
      {GROUPS.filter((index) => index < state.groups.length).map((index) => (
        <EditorGroup
          key={index}
          controller={controller}
          group={state.groups[index] ?? { tabs: [], active: null }}
          index={index}
          active={state.activeGroup === index}
          split={state.groups.length > 1}
        />
      ))}
    </div>
  )
}

interface EditorGroupProps {
  controller: IdeController
  group: Group
  index: number
  active: boolean
  split: boolean
}

interface TabMenu {
  x: number
  y: number
  path: string
}

function EditorGroup({ controller, group, index, active, split }: EditorGroupProps) {
  const { t } = useTranslation()
  const state = useIde(controller)
  const chrome = useStyles2(getChrome)
  const styles = useStyles2(getStyles)
  const host = useRef<HTMLDivElement>(null)
  const [menu, setMenu] = useState<TabMenu | null>(null)
  const [dropping, setDropping] = useState(false)

  useEffect(() => {
    const element = host.current
    if (!element) return
    controller.attach(index, element)
    // The island around the editor changes size (a banner, a panel): the
    // editor is laid out against its element again at once, so no stale
    // height outlives the change.
    const observer = new ResizeObserver(() => controller.layout(index))
    observer.observe(element)
    return () => {
      observer.disconnect()
      controller.detach(index)
    }
  }, [controller, index])

  const path = group.active
  const problems = state.problems.filter((problem) => problem.path === path)
  const errors = problems.filter((problem) => problem.severity === 'error').length
  const warnings = problems.length - errors
  const symbols = active ? pathAt(state.outline, (state.cursor?.line ?? 0) - 1) : []

  const handleDrop = (event: DragEvent): void => {
    setDropping(false)
    const data = event.dataTransfer.getData(TAB_DRAG)
    if (!data) return
    event.preventDefault()
    const [from, dragged] = [
      Number(data.slice(0, data.indexOf(':'))),
      data.slice(data.indexOf(':') + 1),
    ]
    void controller.moveTab(dragged, from, index)
  }

  return (
    <section
      aria-label={t('packs.ide.tabs.group', { number: index + 1 })}
      className={cx(styles.group, dropping && styles.dropping)}
      onDragOver={(event) => {
        if (!event.dataTransfer.types.includes(TAB_DRAG)) return
        event.preventDefault()
        setDropping(true)
      }}
      onDragLeave={() => setDropping(false)}
      onDrop={handleDrop}
    >
      <div className={styles.tabs} role="tablist">
        {group.tabs.map((tab) => {
          const file = controller.relative(tab)
          const isActive = tab === path
          return (
            <div
              key={tab}
              role="tab"
              tabIndex={0}
              aria-selected={isActive}
              draggable
              className={cx(
                styles.tab,
                isActive && styles.tabActive,
                isActive && active && styles.tabFocused
              )}
              title={controller.label(tab)}
              onClick={() => controller.activate(index, tab)}
              onKeyDown={(event) => {
                if (event.key === 'Enter') controller.activate(index, tab)
              }}
              onMouseDown={(event) => {
                if (event.button === 1) {
                  event.preventDefault()
                  void controller.close(index, tab)
                }
              }}
              onContextMenu={(event) => {
                event.preventDefault()
                setMenu({ x: event.clientX, y: event.clientY, path: tab })
              }}
              onDragStart={(event) => event.dataTransfer.setData(TAB_DRAG, `${index}:${tab}`)}
            >
              <FileIcon path={file} />
              <span
                className={cx(
                  controller.isPackagePath(tab) && file in state.drafts
                    ? file in controller.session.baseTexts
                      ? chrome.modified
                      : chrome.added
                    : undefined
                )}
              >
                {controller.label(tab).split('/').pop()}
              </span>
              {!controller.isWritable(tab) && (
                <IdeIcon name="node-locked" className={styles.lock} />
              )}
              <IconButton
                name="times"
                size="xs"
                className={styles.close}
                aria-label={t('packs.ide.tabs.close')}
                onClick={(event) => {
                  event.stopPropagation()
                  void controller.close(index, tab)
                }}
              />
            </div>
          )
        })}
        <div className={styles.tabTools}>
          {!split && path && (
            <IconButton
              name="columns"
              size="sm"
              tooltip={t('packs.ide.tabs.split')}
              onClick={controller.split}
            />
          )}
        </div>
      </div>
      <div className={styles.body}>
        <div ref={host} className={styles.editor} hidden={!path} />
        {!path && <EmptyGroup />}
        {path && problems.length > 0 && (
          <button
            type="button"
            className={styles.inspection}
            onClick={() => controller.showBottom('problems')}
          >
            {errors > 0 && (
              <span className={styles.inspectionItem}>
                <IdeIcon name="status-error" />
                {errors}
              </span>
            )}
            {warnings > 0 && (
              <span className={styles.inspectionItem}>
                <IdeIcon name="status-warning" />
                {warnings}
              </span>
            )}
          </button>
        )}
      </div>
      {path && (
        <div className={styles.crumbs}>
          {controller
            .label(path)
            .split('/')
            .map((part, at, all) => (
              <Fragment key={`${at}:${part}`}>
                {at > 0 && (
                  <span className={styles.crumbSep} aria-hidden>
                    ›
                  </span>
                )}
                <span className={styles.crumb}>
                  {at === all.length - 1 && <FileIcon path={path} />}
                  {part}
                </span>
              </Fragment>
            ))}
          {symbols.map((symbol) => (
            <Fragment key={`${symbol.name}:${symbol.line}`}>
              <span className={styles.crumbSep} aria-hidden>
                ›
              </span>
              <button
                type="button"
                className={cx(styles.crumb, styles.crumbLink)}
                onClick={() =>
                  void controller.open(path, {
                    line: symbol.line + 1,
                    column: symbol.character + 1,
                  })
                }
              >
                {symbol.name}
              </button>
            </Fragment>
          ))}
        </div>
      )}
      {menu && (
        <ContextMenu
          x={menu.x}
          y={menu.y}
          onClose={() => setMenu(null)}
          renderMenuItems={() => (
            <>
              <Menu.Item
                label={t('packs.ide.tabs.close')}
                onClick={() => void controller.close(index, menu.path)}
              />
              <Menu.Item
                label={t('packs.ide.tabs.closeOthers')}
                onClick={() => void controller.closeOthers(index, menu.path)}
              />
              <Menu.Divider />
              <Menu.Item
                label={split ? t('packs.ide.tabs.moveToOther') : t('packs.ide.tabs.split')}
                icon="columns"
                onClick={() => void controller.moveTab(menu.path, index, index === 0 ? 1 : 0)}
              />
            </>
          )}
        />
      )}
    </section>
  )
}

// EmptyGroup is what a group shows with nothing open: how to open a file.
function EmptyGroup() {
  const { t } = useTranslation()
  const styles = useStyles2(getStyles)
  const hints: [string, string][] = [
    ['packs.ide.keys.file', 'ctrl+shift+n'],
    ['packs.ide.keys.everywhere', 'shift shift'],
    ['packs.ide.keys.recent', 'ctrl+e'],
    ['packs.ide.keys.project', 'alt+1'],
  ]
  return (
    <div className={styles.empty}>
      {hints.map(([label, keys]) => (
        <div key={keys} className={styles.hint}>
          <Text color="secondary">{t(label)}</Text>
          <Text color="link">{keyLabel(keys)}</Text>
        </div>
      ))}
    </div>
  )
}

const getStyles = (theme: GrafanaTheme2) => ({
  groups: css({ display: 'flex', flex: '1 1 auto', minHeight: 0, minWidth: 0 }),
  group: css({
    display: 'flex',
    flexDirection: 'column',
    flex: '1 1 0',
    minWidth: 0,
    minHeight: 0,
    '& + &': { borderLeft: `1px solid ${theme.colors.border.weak}` },
  }),
  dropping: css({ outline: `1px dashed ${theme.colors.primary.border}`, outlineOffset: -2 }),
  tabs: css({
    display: 'flex',
    alignItems: 'stretch',
    flex: '0 0 auto',
    height: theme.spacing(4.5),
    overflowX: 'auto',
    overflowY: 'hidden',
    borderBottom: `1px solid ${theme.colors.border.weak}`,
    scrollbarWidth: 'none',
  }),
  tab: css({
    display: 'flex',
    alignItems: 'center',
    gap: theme.spacing(0.75),
    padding: theme.spacing(0, 0.5, 0, 1.5),
    fontSize: theme.typography.bodySmall.fontSize,
    color: theme.colors.text.secondary,
    whiteSpace: 'nowrap',
    cursor: 'pointer',
    borderBottom: `${theme.spacing(0.25)} solid transparent`,
    '&:hover': { background: theme.colors.action.hover },
    '&:focus-visible': { outline: `1px solid ${theme.colors.primary.border}`, outlineOffset: -1 },
    '&:not(:hover):not([aria-selected="true"]) button': { visibility: 'hidden' },
  }),
  tabActive: css({ color: theme.colors.text.primary }),
  tabFocused: css({ borderBottomColor: theme.colors.primary.main }),
  close: css({ margin: 0 }),
  lock: css({ opacity: 0.6 }),
  tabTools: css({
    display: 'flex',
    alignItems: 'center',
    marginLeft: 'auto',
    padding: theme.spacing(0, 0.5),
  }),
  body: css({ position: 'relative', flex: '1 1 auto', minHeight: 0, display: 'flex' }),
  editor: css({ flex: '1 1 auto', minWidth: 0, minHeight: 0 }),
  inspection: css({
    position: 'absolute',
    top: theme.spacing(0.5),
    right: theme.spacing(2.5),
    zIndex: 1,
    display: 'flex',
    gap: theme.spacing(1),
    padding: theme.spacing(0.25, 0.75),
    border: 'none',
    borderRadius: theme.shape.radius.default,
    background: theme.colors.background.secondary,
    color: theme.colors.text.primary,
    fontSize: theme.typography.bodySmall.fontSize,
    cursor: 'pointer',
  }),
  inspectionItem: css({ display: 'flex', alignItems: 'center', gap: theme.spacing(0.25) }),
  crumbs: css({
    display: 'flex',
    alignItems: 'center',
    flex: '0 0 auto',
    height: theme.spacing(3),
    padding: theme.spacing(0, 1),
    overflow: 'hidden',
    borderTop: `1px solid ${theme.colors.border.weak}`,
    fontSize: theme.typography.bodySmall.fontSize,
    color: theme.colors.text.secondary,
  }),
  crumb: css({
    display: 'flex',
    alignItems: 'center',
    gap: theme.spacing(0.5),
    whiteSpace: 'nowrap',
  }),
  crumbSep: css({ margin: theme.spacing(0, 0.75), color: theme.colors.text.disabled }),
  crumbLink: css({
    border: 'none',
    background: 'none',
    padding: 0,
    color: 'inherit',
    font: 'inherit',
    cursor: 'pointer',
    '&:hover': { color: theme.colors.text.primary },
  }),
  empty: css({
    flex: '1 1 auto',
    display: 'flex',
    flexDirection: 'column',
    alignItems: 'center',
    justifyContent: 'center',
    gap: theme.spacing(1),
  }),
  hint: css({
    display: 'flex',
    gap: theme.spacing(2),
    justifyContent: 'space-between',
    minWidth: theme.spacing(35),
  }),
})
