// The Project tool window: the package's files as a tree (drafts in their
// colors, problems counted), the file verbs in the context menu, and the
// dependencies' files below, read-only.

import { css, cx } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import { ConfirmModal, ContextMenu, IconButton, Input, Menu, useStyles2 } from '@grafana/ui'
import { type KeyboardEvent, type MouseEvent, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { getChrome } from './chrome'
import type { DependencyInfo, IdeController } from './controller'
import { FileIcon, IdeIcon } from './IdeIcon'
import { packageRoot } from './package-path'
import { buildTree, checkNewPath, parentOf, type TreeNode } from './tree'
import { useIde } from './useIde'

interface ProjectViewProps {
  controller: IdeController
  // creating is where a new file is being typed ("" is the package root),
  // null when no new file is asked for; the window and Alt+Insert share it.
  creating: string | null
  onCreating: (folder: string | null) => void
}

type Editing = { kind: 'new'; folder: string } | { kind: 'rename'; path: string }

interface MenuAt {
  x: number
  y: number
  node: TreeNode | null
}

export function ProjectView({ controller, creating, onCreating }: ProjectViewProps) {
  const { t } = useTranslation()
  const state = useIde(controller)
  const chrome = useStyles2(getChrome)
  const styles = useStyles2(getStyles)
  const [collapsed, setCollapsed] = useState<ReadonlySet<string>>(new Set())
  const [renaming, setRenaming] = useState<string | null>(null)
  const [menu, setMenu] = useState<MenuAt | null>(null)
  const [deleting, setDeleting] = useState<string | null>(null)
  const writable = !controller.session.readonly
  const tree = useMemo(() => buildTree(state.files), [state.files])
  const active = controller.activePath()

  const errors = useMemo(() => {
    const count = new Map<string, number>()
    for (const problem of state.problems) {
      if (problem.severity !== 'error') continue
      const file = controller.relative(problem.path)
      count.set(file, (count.get(file) ?? 0) + 1)
    }
    return count
  }, [state.problems, controller])

  const editing: Editing | null =
    creating !== null
      ? { kind: 'new', folder: creating }
      : renaming
        ? { kind: 'rename', path: renaming }
        : null

  const toggle = (path: string): void => {
    const next = new Set(collapsed)
    if (next.has(path)) next.delete(path)
    else next.add(path)
    setCollapsed(next)
  }

  const openMenu = (event: MouseEvent, node: TreeNode | null): void => {
    event.preventDefault()
    setMenu({ x: event.clientX, y: event.clientY, node })
  }

  const draftClass = (path: string): string | undefined => {
    if (!(path in state.drafts)) return undefined
    return path in controller.session.baseTexts ? chrome.modified : chrome.added
  }

  const renameInput = (path: string, depth: number) => (
    <NameInput
      key={path}
      depth={depth}
      initial={path}
      existing={state.files.filter((file) => file !== path && !file.startsWith(`${path}/`))}
      prefix=""
      onDone={(name) => {
        setRenaming(null)
        if (name && name !== path) void controller.rename(path, name)
      }}
    />
  )

  const renderNode = (node: TreeNode, depth: number) => {
    const indent = { paddingLeft: `calc(${depth} * var(--ide-indent) + var(--ide-pad))` }
    if (editing?.kind === 'rename' && editing.path === node.path)
      return renameInput(node.path, depth)
    if (node.kind === 'folder') {
      const open = !collapsed.has(node.path)
      return (
        <li key={node.path}>
          <button
            type="button"
            className={chrome.row}
            style={indent}
            onClick={() => toggle(node.path)}
            onContextMenu={(event) => openMenu(event, node)}
            aria-expanded={open}
          >
            <IdeIcon name={open ? 'ui-chevronDown' : 'ui-chevronRight'} />
            <IdeIcon name="node-folder" />
            <span className={chrome.label}>{node.name}</span>
          </button>
          {open && (
            <ul className={styles.list}>
              {editing?.kind === 'new' && editing.folder === node.path && (
                <NameInput
                  depth={depth + 1}
                  initial=""
                  existing={state.files}
                  prefix={`${node.path}/`}
                  onDone={(name) => {
                    onCreating(null)
                    if (name) void controller.createFile(name)
                  }}
                />
              )}
              {node.children.map((child) => renderNode(child, depth + 1))}
            </ul>
          )}
        </li>
      )
    }
    const count = errors.get(node.path) ?? 0
    return (
      <li key={node.path}>
        <button
          type="button"
          className={cx(chrome.row, active === controller.full(node.path) && chrome.selected)}
          style={indent}
          onClick={() => void controller.open(controller.full(node.path), { focus: false })}
          onDoubleClick={() => void controller.open(controller.full(node.path))}
          onContextMenu={(event) => openMenu(event, node)}
          onKeyDown={(event) => {
            if (event.key === 'F2' && event.shiftKey === false && writable) setRenaming(node.path)
            if (event.key === 'Delete' && writable) setDeleting(node.path)
          }}
        >
          <span className={styles.chevron} />
          <FileIcon path={node.path} />
          <span className={cx(chrome.label, draftClass(node.path))}>{node.name}</span>
          {count > 0 && <span className={styles.errors}>{count}</span>}
        </button>
      </li>
    )
  }

  const node = menu?.node ?? null
  const target = node?.path ?? ''
  const folder = node === null ? '' : node.kind === 'folder' ? node.path : parentOf(node.path)

  return (
    <section className={chrome.island} aria-label={t('packs.ide.project.title')}>
      <div className={chrome.header}>
        <span className={chrome.grow}>{t('packs.ide.project.title')}</span>
        {writable && (
          <IconButton
            name="plus"
            size="sm"
            tooltip={t('packs.ide.project.newFile')}
            onClick={() => onCreating(controller.newFileFolder())}
          />
        )}
        <IconButton
          name="angle-double-up"
          size="sm"
          tooltip={t('packs.ide.project.collapse')}
          onClick={() =>
            setCollapsed(new Set(state.files.map(parentOf).filter((path) => path !== '')))
          }
        />
      </div>
      <section
        aria-label={t('packs.ide.project.files')}
        className={cx(chrome.scroll, styles.tree)}
        onContextMenu={(event) => openMenu(event, null)}
      >
        <ul className={styles.list}>
          <li>
            <div className={chrome.row} style={{ paddingLeft: 'var(--ide-pad)' }}>
              <IdeIcon name="node-module" />
              <b className={chrome.label}>{controller.session.name}</b>
              <span className={chrome.muted}>
                {controller.session.owner} · {controller.session.version}
              </span>
            </div>
            <ul className={styles.list}>
              {editing?.kind === 'new' && editing.folder === '' && (
                <NameInput
                  depth={1}
                  initial=""
                  existing={state.files}
                  prefix=""
                  onDone={(name) => {
                    onCreating(null)
                    if (name) void controller.createFile(name)
                  }}
                />
              )}
              {tree.map((child) => renderNode(child, 1))}
            </ul>
          </li>
          <Dependencies controller={controller} dependencies={state.dependencies} />
        </ul>
      </section>
      {menu && (
        <ContextMenu
          x={menu.x}
          y={menu.y}
          onClose={() => setMenu(null)}
          renderMenuItems={() => (
            <>
              <Menu.Item
                label={t('packs.ide.project.newFile')}
                icon="file-blank"
                disabled={!writable}
                onClick={() => onCreating(folder)}
              />
              {node && (
                <Menu.Item
                  label={t('packs.ide.project.rename')}
                  icon="pen"
                  disabled={!writable}
                  onClick={() => setRenaming(node.path)}
                />
              )}
              {node?.kind === 'file' && node.path in state.drafts && (
                <Menu.Item
                  label={t('packs.ide.project.discard')}
                  icon="history"
                  onClick={() => void controller.discard(node.path)}
                />
              )}
              {node && (
                <>
                  <Menu.Divider />
                  <Menu.Item
                    label={t('packs.ide.project.delete')}
                    icon="trash-alt"
                    destructive
                    disabled={!writable}
                    onClick={() => setDeleting(target)}
                  />
                </>
              )}
            </>
          )}
        />
      )}
      <ConfirmModal
        isOpen={deleting !== null}
        title={t('packs.ide.project.deleteTitle')}
        body={t('packs.ide.project.deleteBody', { path: deleting ?? '' })}
        confirmText={t('packs.ide.project.delete')}
        onConfirm={() => {
          if (deleting !== null) void controller.remove(deleting)
          setDeleting(null)
        }}
        onDismiss={() => setDeleting(null)}
      />
    </section>
  )
}

interface NameInputProps {
  depth: number
  initial: string
  existing: readonly string[]
  // The folder the typed name goes into.
  prefix: string
  onDone: (path: string | null) => void
}

// NameInput types a new file's name, or a file's new path, in place in the
// tree; Enter takes it, Escape or leaving drops it.
function NameInput({ depth, initial, existing, prefix, onDone }: NameInputProps) {
  const { t } = useTranslation()
  const styles = useStyles2(getStyles)
  const [value, setValue] = useState(initial)
  const input = useRef<HTMLInputElement>(null)
  // The input appears where the user asked for it: it takes the focus.
  useEffect(() => input.current?.focus(), [])
  const path = `${prefix}${value.trim()}`
  const problem = value.trim() === '' ? null : checkNewPath(path, existing)

  const handleKey = (event: KeyboardEvent<HTMLInputElement>): void => {
    event.stopPropagation()
    if (event.key === 'Escape') onDone(null)
    if (event.key === 'Enter' && value.trim() !== '' && problem === null) onDone(path)
  }

  return (
    <li
      className={styles.input}
      style={{ paddingLeft: `calc(${depth} * var(--ide-indent) + var(--ide-pad))` }}
    >
      <Input
        ref={input}
        value={value}
        placeholder={t('packs.ide.project.namePlaceholder')}
        invalid={problem !== null}
        onChange={(event) => setValue(event.currentTarget.value)}
        onKeyDown={handleKey}
        onBlur={() => onDone(null)}
      />
      {problem && (
        <div className={styles.problem}>{t(`packs.ide.project.pathProblem.${problem}`)}</div>
      )}
    </li>
  )
}

interface DependenciesProps {
  controller: IdeController
  dependencies: DependencyInfo[]
}

function Dependencies({ controller, dependencies }: DependenciesProps) {
  const { t } = useTranslation()
  const chrome = useStyles2(getChrome)
  const styles = useStyles2(getStyles)
  const [open, setOpen] = useState<ReadonlySet<string>>(new Set())
  if (dependencies.length === 0) return null

  const toggle = (key: string): void => {
    const next = new Set(open)
    if (next.has(key)) next.delete(key)
    else next.add(key)
    setOpen(next)
  }

  return (
    <li className={styles.dependencies}>
      <div className={chrome.row} style={{ paddingLeft: 'var(--ide-pad)' }}>
        <IdeIcon name="node-libraryFolder" />
        <b className={chrome.label}>{t('packs.ide.project.dependencies')}</b>
        <span className={chrome.muted}>{t('packs.ide.project.readOnly')}</span>
      </div>
      <ul className={styles.list}>
        {dependencies.map((dependency) => {
          const key = `${dependency.owner}/${dependency.name}`
          const root = packageRoot(dependency)
          const expanded = open.has(root)
          return (
            <li key={root}>
              <button
                type="button"
                className={chrome.row}
                style={{ paddingLeft: 'calc(var(--ide-indent) + var(--ide-pad))' }}
                onClick={() => toggle(root)}
                aria-expanded={expanded}
              >
                <IdeIcon name={expanded ? 'ui-chevronDown' : 'ui-chevronRight'} />
                <IdeIcon name="node-library" />
                <span className={chrome.label}>{key}</span>
                <span className={chrome.muted}>{dependency.version}</span>
              </button>
              {expanded && (
                <ul className={styles.list}>
                  {[...dependency.files].sort().map((file) => (
                    <li key={file}>
                      <button
                        type="button"
                        className={chrome.row}
                        style={{ paddingLeft: 'calc(2 * var(--ide-indent) + var(--ide-pad))' }}
                        onClick={() => void controller.open(`${root}/${file}`, { focus: false })}
                      >
                        <span className={styles.chevron} />
                        <FileIcon path={file} />
                        <span className={chrome.label}>{file}</span>
                        <IdeIcon name="node-locked" className={styles.lock} />
                      </button>
                    </li>
                  ))}
                </ul>
              )}
            </li>
          )
        })}
      </ul>
    </li>
  )
}

const getStyles = (theme: GrafanaTheme2) => ({
  tree: css({
    '--ide-indent': theme.spacing(2),
    '--ide-pad': theme.spacing(1),
    paddingBottom: theme.spacing(1),
  }),
  list: css({ listStyle: 'none', margin: 0, padding: 0 }),
  chevron: css({ width: theme.spacing(2), flexShrink: 0 }),
  errors: css({
    marginLeft: 'auto',
    padding: theme.spacing(0, 0.5),
    borderRadius: theme.shape.radius.pill,
    background: theme.colors.error.transparent,
    color: theme.colors.error.text,
    fontSize: theme.typography.bodySmall.fontSize,
  }),
  input: css({ listStyle: 'none', padding: theme.spacing(0.25, 1, 0.25, 0) }),
  problem: css({ color: theme.colors.error.text, fontSize: theme.typography.bodySmall.fontSize }),
  dependencies: css({ marginTop: theme.spacing(1) }),
  lock: css({ marginLeft: 'auto', opacity: 0.6 }),
})
