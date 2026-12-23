// The package editor's shell: the page header (the package, its version,
// what to run, Run, Check, Publish), the
// tool window stripes, the islands (Project or Structure, the editors,
// Problems, Run or Find), the status bar; the keymap's shell half and
// the popups. The controller holds the session; this file only lays it out
// and routes the keys.

import { packQueries } from '@api/queries/packs'
import { PageHeader } from '@app/PageHeader'
import { toast } from '@app/Toaster'
import { css, cx } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import {
  Alert,
  Badge,
  Button,
  Dropdown,
  Icon,
  Menu,
  Select,
  Spinner,
  ToolbarButton,
  Tooltip,
  useStyles2,
} from '@grafana/ui'
import { initialsOf } from '@helpers/initials'
import { wordIn } from '@helpers/pack-texts'
import { useQuery } from '@tanstack/react-query'
import {
  type PointerEvent,
  type KeyboardEvent as ReactKeyboardEvent,
  type ReactNode,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from 'react'
import { useTranslation } from 'react-i18next'
import { getChrome } from './chrome'
import type { BottomPanel, IdeController, SidePanel } from './controller'
import { EditorGroups } from './EditorGroups'
import { type FindSeed, FindView } from './FindView'
import { IdeIcon } from './IdeIcon'
import { type IconName, iconUrl } from './icons'
import {
  anywhereCommandOf,
  chordOf,
  KEYMAP,
  keyLabel,
  type ShellAction,
  shellActionOf,
} from './keybindings'
import { ProblemsView } from './ProblemsView'
import { ProjectView } from './ProjectView'
import { PublishDialog } from './PublishDialog'
import { versionCandidates } from './publish'
import { RunView } from './RunView'
import { SearchPopup, type SearchTab } from './SearchPopup'
import { StructureView } from './StructureView'
import { runTargets } from './targets'
import { useIde } from './useIde'

// DOUBLE_SHIFT_MS is how close two Shift presses make Search Everywhere.
const DOUBLE_SHIFT_MS = 400
// The smallest a dragged island gets, in CSS pixels.
const MIN_SIDE_PX = 160
const MIN_BOTTOM_PX = 120
const BOTTOMS: readonly BottomPanel[] = ['problems', 'run', 'find']

export interface PackIdeProps {
  controller: IdeController
  onVersion: (version: string) => void
  onPublished: (version: string) => void
  onReconnect: () => void
}

// isInEditor tells whether a key's target is inside a Monaco editor (its
// text area, its find widget).
function isInEditor(target: EventTarget | null): boolean {
  return target instanceof Element && target.closest('.monaco-editor') !== null
}

function shortcutOf(action: ShellAction): string {
  const line = KEYMAP.find((shortcut) => 'action' in shortcut && shortcut.action === action)
  return line ? keyLabel(line.keys) : ''
}

export function PackIde({ controller, onVersion, onPublished, onReconnect }: PackIdeProps) {
  const { t, i18n } = useTranslation()
  const state = useIde(controller)
  const chrome = useStyles2(getChrome)
  const styles = useStyles2(getStyles)
  const session = controller.session
  const [search, setSearch] = useState<SearchTab | null>(null)
  const [publishing, setPublishing] = useState(false)
  const [creating, setCreating] = useState<string | null>(null)
  const [find, setFind] = useState<FindSeed>({ query: '', replace: false, nonce: 0 })
  const [runTarget, setRunTarget] = useState<string | null>(null)
  const [sideWidth, setSideWidth] = useState<number | null>(null)
  const [bottomHeight, setBottomHeight] = useState<number | null>(null)
  const lastShift = useRef(0)
  const drawn = useStyles2(getDrawnStyles)
  useEffect(() => controller.setClasses(drawn), [controller, drawn])

  const next = useMemo(
    () => versionCandidates(session.latest, session.versions)[0]?.version ?? '',
    [session]
  )
  const targets = useMemo(() => runTargets(state.tests, t), [state.tests, t])
  // A version with no drafts has nothing new to publish.
  const unchanged = Object.keys(state.drafts).length === 0
  // The package's description is its latest release's; the header shows it.
  const detail = useQuery(packQueries.detail(session.slug, session.owner, session.name))

  const check = useCallback(async (): Promise<void> => {
    try {
      const { errors, warnings } = await controller.check()
      if (errors > 0) toast.warning(t('packs.ide.check.problems', { count: errors + warnings }))
      else
        toast.success(
          warnings > 0
            ? t('packs.ide.check.warnings', { count: warnings })
            : t('packs.ide.check.ok')
        )
    } catch (error) {
      toast.error(error, { title: t('packs.ide.check.failed') })
    }
  }, [controller, t])

  const run = useCallback(
    (selection: string[]): void => void controller.runTests(selection),
    [controller]
  )

  // perform runs a shell action; the record makes every action handled.
  const perform = useCallback(
    (action: ShellAction): void => {
      const find = (replace: boolean) => (): void => {
        controller.showBottom('find')
        setFind((seed) => ({
          query: controller.selection(),
          replace: replace && !session.readonly,
          nonce: seed.nonce + 1,
        }))
      }
      const handlers: Record<ShellAction, () => void> = {
        searchEverywhere: () => setSearch('all'),
        findFile: () => setSearch('files'),
        findSymbol: () => setSearch('symbols'),
        findAction: () => setSearch('actions'),
        recent: () => setSearch('recent'),
        project: () => controller.toggleSide('project'),
        structure: () => controller.toggleSide('structure'),
        runPanel: () => controller.toggleBottom('run'),
        problems: () => controller.toggleBottom('problems'),
        findInFiles: find(false),
        replaceInFiles: find(true),
        runAll: () => run(runTarget ? [runTarget] : []),
        runFile: () => void controller.runActiveFile(),
        check: () => void check(),
        publish: () => {
          if (!session.readonly && !unchanged) setPublishing(true)
        },
        closeTab: controller.closeActive,
        newFile: () => {
          if (session.readonly) return
          if (state.side !== 'project') controller.toggleSide('project')
          setCreating(controller.newFileFolder())
        },
        back: controller.back,
        forward: controller.forward,
        hideTools: controller.hideTools,
      }
      handlers[action]()
    },
    [controller, session.readonly, unchanged, run, runTarget, check, state.side]
  )

  // The shell's keys are heard before the editor's text area: the keymap's
  // physical keys, the double Shift. A dialog takes the keys for itself.
  useEffect(() => {
    if (publishing) return
    const handleKey = (event: KeyboardEvent): void => {
      if (event.key === 'Shift') {
        if (!event.repeat && event.timeStamp - lastShift.current < DOUBLE_SHIFT_MS) {
          lastShift.current = 0
          setSearch('all')
        } else {
          lastShift.current = event.timeStamp
        }
        return
      }
      lastShift.current = 0
      const chord = chordOf(event)
      const command = anywhereCommandOf(chord)
      // Inside an editor the editor hears the key itself.
      if (command && !isInEditor(event.target)) {
        event.preventDefault()
        event.stopPropagation()
        controller.runCommand(command)
        return
      }
      const action = shellActionOf(chord)
      if (!action) return
      event.preventDefault()
      event.stopPropagation()
      perform(action)
    }
    window.addEventListener('keydown', handleKey, true)
    return () => window.removeEventListener('keydown', handleKey, true)
  }, [controller, perform, publishing])

  const stripe = (
    icon: IconName,
    label: string,
    on: boolean,
    toggle: () => void,
    keys: string
  ): ReactNode => (
    <Tooltip content={`${label} (${keys})`} placement="right">
      <button
        type="button"
        className={cx(styles.stripeButton, on && styles.stripeOn)}
        aria-pressed={on}
        aria-label={label}
        onClick={toggle}
      >
        <IdeIcon name={icon} size={20} />
      </button>
    </Tooltip>
  )

  const sides: Record<SidePanel, ReactNode> = {
    project: <ProjectView controller={controller} creating={creating} onCreating={setCreating} />,
    structure: <StructureView controller={controller} />,
  }
  const errors = state.problems.filter((problem) => problem.severity === 'error').length
  const bottoms: Record<BottomPanel, { label: string; count?: number; body: ReactNode }> = {
    problems: {
      label: t('packs.ide.problems.title'),
      count: state.problems.length,
      body: <ProblemsView controller={controller} />,
    },
    run: { label: t('packs.ide.run.title'), body: <RunView controller={controller} /> },
    find: {
      label: t('packs.ide.find.title'),
      body: <FindView controller={controller} seed={find} />,
    },
  }

  const versionMenu = (
    <Menu>
      {session.versions.map((version) => (
        <Menu.Item
          key={version}
          label={version}
          icon={version === session.version ? 'check' : undefined}
          description={version === session.latest ? t('packs.ide.toolbar.latest') : undefined}
          onClick={() => onVersion(version)}
        />
      ))}
    </Menu>
  )
  return (
    <div className={styles.ide}>
      <PageHeader
        lead={<span className={styles.avatar}>{initialsOf(session.name)}</span>}
        title={`${session.owner}/${session.name}`}
        subtitle={detail.data && wordIn(detail.data.title, i18n.language)}
        badge={
          <>
            <Dropdown overlay={versionMenu} placement="bottom-start">
              <ToolbarButton
                isOpen={false}
                icon="code-branch"
                tooltip={t('packs.ide.toolbar.version')}
                aria-label={t('packs.ide.toolbar.version')}
              >
                {session.version}
              </ToolbarButton>
            </Dropdown>
            {detail.data && (
              <Badge
                color={detail.data.scope === 'shared' ? 'purple' : 'green'}
                text={t(`packs.list.scope_${detail.data.scope}`)}
              />
            )}
            {session.readonly && (
              <Badge
                color="darkgrey"
                icon="lock"
                text={t('packs.ide.readonly.badge')}
                tooltip={t('packs.ide.readonly.message')}
              />
            )}
          </>
        }
        actions={
          <>
            <ToolbarButton
              icon="search"
              variant={search !== null ? 'active' : 'default'}
              tooltip={`${t('packs.ide.keys.everywhere')} (${shortcutOf('searchEverywhere')})`}
              aria-label={t('packs.ide.keys.everywhere')}
              onClick={() => perform('searchEverywhere')}
            />
            <Select
              width={26}
              options={targets}
              value={runTarget ?? ''}
              onChange={(option) => setRunTarget(option.value || null)}
              aria-label={t('packs.ide.toolbar.target')}
            />
            <Button
              variant="secondary"
              size="sm"
              icon={state.run.status === 'running' ? undefined : 'play'}
              tooltip={`${t('packs.ide.toolbar.run')} (${shortcutOf('runAll')})`}
              onClick={() => perform('runAll')}
              disabled={state.run.status === 'running' || state.tests.length === 0}
            >
              {state.run.status === 'running' ? <Spinner size="sm" /> : null}
              {t('packs.ide.toolbar.run')}
            </Button>
            <Button
              variant="secondary"
              size="sm"
              icon="check"
              tooltip={`${t('packs.ide.toolbar.check')} (${shortcutOf('check')})`}
              onClick={() => void check()}
              disabled={state.checking}
            >
              {t('packs.ide.toolbar.check')}
            </Button>
            {!session.readonly && (
              <Button
                variant="primary"
                size="sm"
                icon="cloud-upload"
                tooltip={
                  unchanged
                    ? t('packs.ide.toolbar.publishUnchanged', { version: session.version })
                    : `${t('packs.ide.toolbar.publishTitle', { version: next })} (${shortcutOf('publish')})`
                }
                disabled={unchanged}
                onClick={() => setPublishing(true)}
              >
                {t('packs.ide.toolbar.publish', { version: next })}
              </Button>
            )}
          </>
        }
      />

      <div className={styles.middle}>
        <nav className={styles.stripe} aria-label={t('packs.ide.toolWindows')}>
          {stripe(
            'tool-project',
            t('packs.ide.project.title'),
            state.side === 'project',
            () => perform('project'),
            shortcutOf('project')
          )}
          {stripe(
            'tool-structure',
            t('packs.ide.structure.title'),
            state.side === 'structure',
            () => perform('structure'),
            shortcutOf('structure')
          )}
          <span className={chrome.grow} />
          {stripe(
            'tool-find',
            t('packs.ide.find.title'),
            state.bottom === 'find',
            () => controller.toggleBottom('find'),
            shortcutOf('findInFiles')
          )}
          {stripe(
            'tool-run',
            t('packs.ide.run.title'),
            state.bottom === 'run',
            () => perform('runPanel'),
            shortcutOf('runPanel')
          )}
          {stripe(
            'tool-problems',
            t('packs.ide.problems.title'),
            state.bottom === 'problems',
            () => perform('problems'),
            shortcutOf('problems')
          )}
        </nav>

        <main className={styles.main}>
          {state.side && (
            <>
              <div className={styles.side} style={sideWidth ? { flexBasis: sideWidth } : undefined}>
                {sides[state.side]}
              </div>
              <Splitter
                axis="x"
                label={t('packs.ide.resize')}
                onResize={(delta, start) => setSideWidth(Math.max(MIN_SIDE_PX, start + delta))}
              />
            </>
          )}
          <div className={styles.column}>
            <section className={cx(chrome.island, styles.editor)}>
              {state.lsp === 'closed' && (
                <Alert
                  severity="warning"
                  title={t('packs.ide.lsp.closed')}
                  className={styles.banner}
                  buttonContent={t('packs.ide.lsp.reconnect')}
                  onRemove={onReconnect}
                  bottomSpacing={0}
                />
              )}
              <EditorGroups controller={controller} />
            </section>
            {state.bottom && (
              <>
                <Splitter
                  axis="y"
                  label={t('packs.ide.resize')}
                  onResize={(delta, start) =>
                    setBottomHeight(Math.max(MIN_BOTTOM_PX, start - delta))
                  }
                />
                <section
                  className={cx(chrome.island, styles.bottom)}
                  style={bottomHeight ? { flexBasis: bottomHeight } : undefined}
                >
                  <div className={chrome.header}>
                    {BOTTOMS.map((panel) => (
                      <button
                        key={panel}
                        type="button"
                        className={cx(
                          styles.bottomTab,
                          state.bottom === panel && styles.bottomTabOn
                        )}
                        onClick={() => controller.showBottom(panel)}
                      >
                        {bottoms[panel].label}
                        {(bottoms[panel].count ?? 0) > 0 && (
                          <span
                            className={cx(
                              styles.count,
                              panel === 'problems' && errors > 0 && styles.countBad
                            )}
                          >
                            {bottoms[panel].count}
                          </span>
                        )}
                      </button>
                    ))}
                    <span className={chrome.grow} />
                    <ToolbarButton
                      icon="angle-down"
                      tooltip={`${t('packs.ide.hide')} (${shortcutOf('hideTools')})`}
                      onClick={() => controller.toggleBottom(state.bottom ?? 'problems')}
                    />
                  </div>
                  {bottoms[state.bottom].body}
                </section>
              </>
            )}
          </div>
        </main>
        {search && (
          <SearchPopup
            controller={controller}
            tab={search}
            onTab={setSearch}
            onClose={() => setSearch(null)}
            onAction={perform}
          />
        )}
      </div>

      <footer className={styles.status}>
        <span className={chrome.grow} />
        <button
          type="button"
          className={styles.statusItem}
          onClick={state.lsp === 'closed' ? onReconnect : undefined}
          title={t(`packs.ide.lsp.hint.${state.lsp}`)}
        >
          <span
            className={cx(
              styles.dot,
              state.lsp === 'open'
                ? styles.dotOn
                : state.lsp === 'closed'
                  ? styles.dotOff
                  : styles.dotWait
            )}
          />
          {t(`packs.ide.lsp.state.${state.lsp}`)}
        </button>
        {state.cursor && (
          <span className={styles.statusItem}>
            {state.cursor.line}:{state.cursor.column}
          </span>
        )}
        <span
          className={styles.statusItem}
          title={
            controller.activePath() && controller.isWritable(controller.activePath() ?? '')
              ? t('packs.ide.status.writable')
              : t('packs.ide.status.readonly')
          }
        >
          <Icon
            name={
              controller.activePath() && controller.isWritable(controller.activePath() ?? '')
                ? 'unlock'
                : 'lock'
            }
            size="sm"
          />
        </span>
      </footer>

      {publishing && (
        <PublishDialog
          controller={controller}
          onClose={() => setPublishing(false)}
          onPublished={(version) => {
            setPublishing(false)
            onPublished(version)
          }}
        />
      )}
    </div>
  )
}

// What the controller draws inside the editors: the test icons in the
// gutter (by the last result) and the platform's locked lines.
const getDrawnStyles = (theme: GrafanaTheme2) => {
  const glyph = (name: IconName) =>
    css({
      background: `url("${iconUrl(name, theme.isDark)}") center / ${theme.spacing(2)} no-repeat`,
      cursor: 'pointer',
    })
  return {
    runGlyph: glyph('gutter-run'),
    passedGlyph: glyph('gutter-runSuccess'),
    failedGlyph: glyph('gutter-runFailed'),
    lockedZone: css({
      // The locked lines sit in run's body: one Starlark indent in.
      paddingLeft: '4ch',
      fontFamily: theme.typography.fontFamilyMonospace,
      color: theme.colors.text.secondary,
      background: theme.colors.background.secondary,
      whiteSpace: 'pre',
      cursor: 'help',
      '&::before': { content: '"┃ "', color: theme.colors.text.disabled },
    }),
  }
}

interface SplitterProps {
  axis: 'x' | 'y'
  label: string
  // delta is the pointer's (or the arrow keys') move, start the size then.
  onResize: (delta: number, start: number) => void
}

// SPLIT_STEP_PX is how far an arrow key moves a splitter.
const SPLIT_STEP_PX = 16

// Splitter resizes the island before it (x) or after it (y): dragged by
// the pointer, or focused and moved with the arrow keys.
function Splitter({ axis, label, onResize }: SplitterProps) {
  const styles = useStyles2(getStyles)
  const sizeOf = (element: HTMLElement): number => {
    const target = axis === 'x' ? element.previousElementSibling : element.nextElementSibling
    const rect = target?.getBoundingClientRect()
    return (axis === 'x' ? rect?.width : rect?.height) ?? 0
  }
  const handleDown = (event: PointerEvent<HTMLButtonElement>): void => {
    const element = event.currentTarget
    const start = sizeOf(element)
    const origin = axis === 'x' ? event.clientX : event.clientY
    element.setPointerCapture(event.pointerId)
    const move = (moved: globalThis.PointerEvent): void =>
      onResize((axis === 'x' ? moved.clientX : moved.clientY) - origin, start)
    const up = (): void => {
      element.removeEventListener('pointermove', move)
      element.removeEventListener('pointerup', up)
    }
    element.addEventListener('pointermove', move)
    element.addEventListener('pointerup', up)
  }
  const handleKey = (event: ReactKeyboardEvent<HTMLButtonElement>): void => {
    const keys = axis === 'x' ? ['ArrowLeft', 'ArrowRight'] : ['ArrowUp', 'ArrowDown']
    const at = keys.indexOf(event.key)
    if (at < 0) return
    event.preventDefault()
    onResize(at === 0 ? -SPLIT_STEP_PX : SPLIT_STEP_PX, sizeOf(event.currentTarget))
  }
  return (
    <button
      type="button"
      aria-label={label}
      className={axis === 'x' ? styles.splitX : styles.splitY}
      onPointerDown={handleDown}
      onKeyDown={handleKey}
    />
  )
}

const getStyles = (theme: GrafanaTheme2) => ({
  ide: css({
    display: 'flex',
    flexDirection: 'column',
    flex: '1 1 auto',
    minHeight: 0,
    background: theme.colors.background.canvas,
  }),
  avatar: css({
    display: 'inline-flex',
    alignItems: 'center',
    justifyContent: 'center',
    width: theme.spacing(2.5),
    height: theme.spacing(2.5),
    marginRight: theme.spacing(0.75),
    borderRadius: theme.shape.radius.default,
    background: theme.colors.primary.main,
    color: theme.colors.primary.contrastText,
    fontSize: theme.typography.bodySmall.fontSize,
  }),
  // The search popup is placed over this area, under the page header.
  middle: css({ position: 'relative', display: 'flex', flex: '1 1 auto', minHeight: 0 }),
  stripe: css({
    display: 'flex',
    flexDirection: 'column',
    alignItems: 'center',
    gap: theme.spacing(0.5),
    flex: `0 0 ${theme.spacing(5)}`,
    padding: theme.spacing(0.5, 0),
  }),
  stripeButton: css({
    display: 'flex',
    alignItems: 'center',
    justifyContent: 'center',
    width: theme.spacing(4),
    height: theme.spacing(4),
    border: 'none',
    borderRadius: theme.shape.radius.default,
    background: 'none',
    cursor: 'pointer',
    '&:hover': { background: theme.colors.action.hover },
    '&:focus-visible': { outline: `1px solid ${theme.colors.primary.border}` },
  }),
  stripeOn: css({
    background: theme.colors.action.selected,
    '&:hover': { background: theme.colors.action.selected },
  }),
  main: css({
    display: 'flex',
    flex: '1 1 auto',
    minWidth: 0,
    minHeight: 0,
    padding: theme.spacing(0, 0.5, 0.5, 0),
  }),
  side: css({
    display: 'flex',
    flex: `0 0 ${theme.spacing(36)}`,
    minWidth: 0,
    '& > section': { flex: '1 1 auto' },
  }),
  column: css({
    display: 'flex',
    flexDirection: 'column',
    flex: '1 1 auto',
    minWidth: 0,
    minHeight: 0,
  }),
  editor: css({ flex: '1 1 auto' }),
  banner: css({ margin: theme.spacing(1, 1, 0) }),
  bottom: css({ flex: '0 0 34%', minHeight: 0 }),
  bottomTab: css({
    display: 'flex',
    alignItems: 'center',
    gap: theme.spacing(0.5),
    height: theme.spacing(3),
    padding: theme.spacing(0, 1),
    border: 'none',
    borderRadius: theme.shape.radius.default,
    background: 'none',
    color: theme.colors.text.secondary,
    font: 'inherit',
    cursor: 'pointer',
    '&:hover': { background: theme.colors.action.hover },
  }),
  bottomTabOn: css({ background: theme.colors.action.selected, color: theme.colors.text.primary }),
  count: css({
    padding: theme.spacing(0, 0.5),
    borderRadius: theme.shape.radius.pill,
    background: theme.colors.action.selected,
    fontSize: theme.typography.bodySmall.fontSize,
  }),
  countBad: css({ background: theme.colors.error.transparent, color: theme.colors.error.text }),
  splitX: css({
    flex: `0 0 ${theme.spacing(0.5)}`,
    padding: 0,
    border: 'none',
    background: 'none',
    cursor: 'col-resize',
    '&:focus-visible': { background: theme.colors.primary.main },
  }),
  splitY: css({
    flex: `0 0 ${theme.spacing(0.5)}`,
    padding: 0,
    border: 'none',
    background: 'none',
    cursor: 'row-resize',
    '&:focus-visible': { background: theme.colors.primary.main },
  }),
  status: css({
    display: 'flex',
    alignItems: 'center',
    gap: theme.spacing(2),
    flex: '0 0 auto',
    height: theme.spacing(3),
    padding: theme.spacing(0, 1.5),
    fontSize: theme.typography.bodySmall.fontSize,
    color: theme.colors.text.secondary,
  }),
  statusItem: css({
    display: 'flex',
    alignItems: 'center',
    gap: theme.spacing(0.5),
    border: 'none',
    background: 'none',
    padding: 0,
    color: 'inherit',
    font: 'inherit',
  }),
  dot: css({
    width: theme.spacing(1),
    height: theme.spacing(1),
    borderRadius: theme.shape.radius.circle,
  }),
  dotOn: css({ background: theme.colors.success.main }),
  dotOff: css({ background: theme.colors.error.main }),
  dotWait: css({ background: theme.colors.warning.main }),
})
