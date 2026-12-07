// Search Everywhere (Shift Shift) with its tabs — files, symbols, actions —
// and Recent Files (Ctrl+E): IntelliJ's popup over the top of the editor
// area, centred under the page header (the parent is its positioned box),
// typed into at once, arrows and Enter to pick.

import { css, cx } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import { Icon, Input, useStyles2 } from '@grafana/ui'
import { type KeyboardEvent, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { getChrome } from './chrome'
import type { IdeController } from './controller'
import { FileIcon, IdeIcon } from './IdeIcon'
import { fileIcon, type IconName, symbolIcon } from './icons'
import { KEYMAP, keyLabel, type ShellAction } from './keybindings'
import { fuzzyScore } from './search'
import { useIde } from './useIde'

export type SearchTab = 'all' | 'files' | 'symbols' | 'actions' | 'recent'

const TABS: Exclude<SearchTab, 'recent'>[] = ['all', 'files', 'symbols', 'actions']
const LIMIT = 50
const SYMBOL_DELAY_MS = 150

interface Item {
  key: string
  kind: 'files' | 'symbols' | 'actions'
  icon: IconName
  // path is a file item's: its icon is FileIcon's, the test mark included.
  path?: string
  label: string
  detail: string
  score: number
  pick: () => void
}

interface SearchPopupProps {
  controller: IdeController
  tab: SearchTab
  onTab: (tab: SearchTab) => void
  onClose: () => void
  onAction: (action: ShellAction) => void
}

export function SearchPopup({ controller, tab, onTab, onClose, onAction }: SearchPopupProps) {
  const { t } = useTranslation()
  const state = useIde(controller)
  const chrome = useStyles2(getChrome)
  const styles = useStyles2(getStyles)
  const input = useRef<HTMLInputElement>(null)
  const [query, setQuery] = useState('')
  const [cursor, setCursor] = useState(0)
  const [symbols, setSymbols] = useState<Item[]>([])

  useEffect(() => input.current?.focus(), [])

  const close = (): void => {
    onClose()
    controller.focus()
  }

  // The symbols come from the language server: the latest query wins.
  const wantsSymbols = tab === 'all' || tab === 'symbols'
  useEffect(() => {
    if (!wantsSymbols || query === '') {
      setSymbols([])
      return
    }
    let current = true
    const timer = setTimeout(() => {
      void controller.workspaceSymbols(query).then((found) => {
        if (!current) return
        setSymbols(
          found.map((symbol) => ({
            key: `s:${symbol.path}:${symbol.line}:${symbol.name}`,
            kind: 'symbols',
            icon: symbolIcon(symbol.kind),
            label: symbol.name,
            detail: `${controller.label(symbol.path)}:${symbol.line}`,
            score: fuzzyScore(symbol.name, query) ?? 0,
            pick: () =>
              void controller.open(symbol.path, { line: symbol.line, column: symbol.column }),
          }))
        )
      })
    }, SYMBOL_DELAY_MS)
    return () => {
      current = false
      clearTimeout(timer)
    }
  }, [controller, query, wantsSymbols])

  const items = useMemo((): Item[] => {
    const rank = (candidates: Item[]): Item[] =>
      candidates
        .flatMap((item) => {
          const score =
            query === '' ? 0 : (fuzzyScore(item.label, query) ?? fuzzyScore(item.detail, query))
          return score === null ? [] : [{ ...item, score: item.score + score }]
        })
        .sort((a, b) => b.score - a.score)
        .slice(0, LIMIT)

    const fileItem = (path: string, score: number): Item => ({
      key: `f:${path}`,
      kind: 'files',
      icon: fileIcon(path),
      path,
      label: controller.label(path).split('/').pop() ?? path,
      detail: controller.label(path),
      score,
      pick: () => void controller.open(path),
    })

    if (tab === 'recent') {
      return rank(state.recent.map((path, index) => fileItem(path, -index * 0.001)))
    }
    const files = state.files.map((file) => fileItem(controller.full(file), 0))
    const actions: Item[] = KEYMAP.map((shortcut) => ({
      key: `a:${shortcut.id}`,
      kind: 'actions',
      icon: 'ui-moreVertical',
      label: t(`packs.ide.keys.${shortcut.id}`),
      detail: keyLabel(shortcut.keys),
      score: 0,
      pick: () => {
        if ('action' in shortcut) onAction(shortcut.action)
        else controller.runCommand(shortcut.command)
      },
    }))
    if (tab === 'files') return rank(files)
    if (tab === 'actions') return rank(actions)
    if (tab === 'symbols') return rank(symbols)
    return [
      ...rank(files).slice(0, 8),
      ...rank(symbols).slice(0, 8),
      ...(query === '' ? [] : rank(actions).slice(0, 8)),
    ]
  }, [tab, query, state.files, state.recent, symbols, controller, t, onAction])

  // A new query or tab starts at the top; the cursor never points past the list.
  const at = Math.min(cursor, items.length - 1)

  const pick = (item: Item | undefined): void => {
    if (!item) return
    onClose()
    item.pick()
  }

  const handleKey = (event: KeyboardEvent): void => {
    if (event.key === 'Escape') close()
    else if (event.key === 'ArrowDown') setCursor(Math.min(at + 1, items.length - 1))
    else if (event.key === 'ArrowUp') setCursor(Math.max(at - 1, 0))
    else if (event.key === 'Enter') pick(items[at])
    else if (event.key === 'Tab' && tab !== 'recent') {
      const next = TABS[(TABS.indexOf(tab) + (event.shiftKey ? TABS.length - 1 : 1)) % TABS.length]
      if (next) {
        setCursor(0)
        onTab(next)
      }
    } else return
    event.preventDefault()
    event.stopPropagation()
  }

  return (
    <>
      <button
        type="button"
        tabIndex={-1}
        aria-label={t('packs.ide.search.close')}
        className={styles.scrim}
        onClick={close}
      />
      <div
        className={styles.popup}
        role="dialog"
        aria-label={t(`packs.ide.search.tabs.${tab}`)}
        onKeyDown={handleKey}
      >
        <div className={styles.tabs}>
          {tab === 'recent' ? (
            <span className={cx(styles.tab, styles.tabActive)}>
              {t('packs.ide.search.tabs.recent')}
            </span>
          ) : (
            TABS.map((name) => (
              <button
                key={name}
                type="button"
                className={cx(styles.tab, name === tab && styles.tabActive)}
                onClick={() => {
                  setCursor(0)
                  onTab(name)
                  input.current?.focus()
                }}
              >
                {t(`packs.ide.search.tabs.${name}`)}
              </button>
            ))
          )}
        </div>
        <div className={styles.query}>
          <Input
            ref={input}
            prefix={<Icon name="search" />}
            value={query}
            placeholder={t(`packs.ide.search.placeholder.${tab}`)}
            onChange={(event) => {
              setCursor(0)
              setQuery(event.currentTarget.value)
            }}
          />
        </div>
        <div className={styles.items} role="listbox" aria-label={t(`packs.ide.search.tabs.${tab}`)}>
          {items.length === 0 && (
            <div className={chrome.empty}>{t('packs.ide.search.nothing')}</div>
          )}
          {items.map((item, index) => (
            <div
              key={item.key}
              role="option"
              tabIndex={-1}
              aria-selected={index === at}
              ref={
                index === at
                  ? (element) => element?.scrollIntoView({ block: 'nearest' })
                  : undefined
              }
              className={cx(chrome.row, index === at && chrome.selected)}
              onMouseEnter={() => setCursor(index)}
              onClick={() => pick(item)}
              onKeyDown={handleKey}
            >
              {item.path ? <FileIcon path={item.path} /> : <IdeIcon name={item.icon} />}
              <span className={chrome.label}>{item.label}</span>
              <span className={chrome.muted}>{item.detail}</span>
              {tab === 'all' && (
                <span className={chrome.location}>{t(`packs.ide.search.tabs.${item.kind}`)}</span>
              )}
            </div>
          ))}
        </div>
      </div>
    </>
  )
}

const getStyles = (theme: GrafanaTheme2) => ({
  scrim: css({
    position: 'fixed',
    inset: 0,
    zIndex: theme.zIndex.modalBackdrop,
    border: 'none',
    background: 'none',
    cursor: 'default',
  }),
  popup: css({
    position: 'absolute',
    top: theme.spacing(1),
    left: '50%',
    transform: 'translateX(-50%)',
    zIndex: theme.zIndex.modal,
    width: `min(${theme.spacing(90)}, calc(100% - ${theme.spacing(4)}))`,
    display: 'flex',
    flexDirection: 'column',
    background: theme.colors.background.primary,
    border: `1px solid ${theme.colors.border.medium}`,
    borderRadius: theme.shape.radius.lg,
    boxShadow: theme.shadows.z3,
    overflow: 'hidden',
  }),
  tabs: css({ display: 'flex', gap: theme.spacing(0.5), padding: theme.spacing(0.75, 1, 0) }),
  tab: css({
    border: 'none',
    background: 'none',
    padding: theme.spacing(0.5, 1),
    borderRadius: theme.shape.radius.default,
    fontSize: theme.typography.bodySmall.fontSize,
    color: theme.colors.text.secondary,
    cursor: 'pointer',
  }),
  tabActive: css({ background: theme.colors.action.selected, color: theme.colors.text.primary }),
  query: css({ padding: theme.spacing(0.75, 1) }),
  items: css({ maxHeight: '50vh', overflowY: 'auto', paddingBottom: theme.spacing(0.5) }),
})
