// The Run tool window: the package's tests by file with the last run's
// results, and the selected test's output — the error, then the backtrace,
// whose file:line places open the spot.

import { css, cx } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import { IconButton, Spinner, useStyles2 } from '@grafana/ui'
import { formatDuration } from '@helpers/duration'
import { Fragment, type ReactNode, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { getChrome } from './chrome'
import type { IdeController, IdeState } from './controller'
import { FileIcon, IdeIcon } from './IdeIcon'
import type { IconName } from './icons'
import { type DiscoveredTest, messageOf, testKey } from './testing'
import { useIde } from './useIde'

type Status = 'running' | 'passed' | 'failed' | 'notRun'

function statusOf(state: IdeState, test: DiscoveredTest): Status {
  const key = testKey(test.file, test.name)
  const { run } = state
  if (
    run.status === 'running' &&
    (run.selection.length === 0 || run.selection.some((s) => s === key || s === test.file))
  ) {
    return 'running'
  }
  const result = run.results[key]
  if (!result) return 'notRun'
  return result.ok ? 'passed' : 'failed'
}

const ICON: Record<Exclude<Status, 'running'>, IconName> = {
  passed: 'run-testPassed',
  failed: 'run-testFailed',
  notRun: 'run-testNotRunYet',
}

export function RunView({ controller }: { controller: IdeController }) {
  const { t, i18n } = useTranslation()
  const state = useIde(controller)
  const chrome = useStyles2(getChrome)
  const styles = useStyles2(getStyles)
  const [selected, setSelected] = useState<string | null>(null)

  const byFile = useMemo(() => {
    const groups = new Map<string, DiscoveredTest[]>()
    for (const test of state.tests) groups.set(test.file, [...(groups.get(test.file) ?? []), test])
    return [...groups]
  }, [state.tests])

  const failed = Object.values(state.run.results).some((test) => !test.ok)
  const running = state.run.status === 'running'
  // A test's time in the units people read: milliseconds under a second.
  const duration = (ms: number): string => formatDuration(ms, i18n.language)
  const chosen = selected ? state.run.results[selected] : undefined

  return (
    <div className={styles.box}>
      <div className={styles.tests}>
        <div className={chrome.header}>
          <IconButton
            name="play"
            size="sm"
            tooltip={t('packs.ide.run.runAll')}
            disabled={running || state.tests.length === 0}
            onClick={() => void controller.runAll()}
          />
          <IconButton
            name="repeat"
            size="sm"
            tooltip={t('packs.ide.run.rerunFailed')}
            disabled={running || !failed}
            onClick={() => void controller.rerunFailed()}
          />
          <span className={chrome.grow} />
          {running && <Spinner size="sm" />}
        </div>
        {byFile.length === 0 ? (
          <div className={chrome.empty}>{t('packs.ide.run.noTests')}</div>
        ) : (
          <ul className={cx(chrome.scroll, chrome.list)}>
            {byFile.map(([file, tests]) => {
              const total = tests.reduce(
                (sum, test) =>
                  sum + (state.run.results[testKey(file, test.name)]?.duration_ms ?? 0),
                0
              )
              return (
                <li key={file}>
                  <button
                    type="button"
                    className={chrome.row}
                    onClick={() => void controller.runTests([file])}
                    title={t('packs.ide.run.runFile')}
                    disabled={running}
                  >
                    <FileIcon path={file} />
                    <b className={chrome.label}>{file}</b>
                    {total > 0 && <span className={chrome.location}>{duration(total)}</span>}
                  </button>
                  <ul className={chrome.list}>
                    {tests.map((test) => {
                      const key = testKey(file, test.name)
                      const status = statusOf(state, test)
                      const result = state.run.results[key]
                      return (
                        <li key={key}>
                          <button
                            type="button"
                            className={cx(
                              chrome.row,
                              chrome.indented,
                              selected === key && chrome.selected
                            )}
                            onClick={() => setSelected(key)}
                            onDoubleClick={() =>
                              void controller.open(controller.full(file), { line: test.line })
                            }
                          >
                            {status === 'running' ? (
                              <Spinner size="xs" />
                            ) : (
                              <IdeIcon name={ICON[status]} />
                            )}
                            <span className={chrome.label}>{test.name}</span>
                            {result && (
                              <span className={chrome.location}>
                                {duration(result.duration_ms)}
                              </span>
                            )}
                          </button>
                        </li>
                      )
                    })}
                  </ul>
                </li>
              )
            })}
          </ul>
        )}
      </div>
      <div className={cx(chrome.scroll, styles.output, chrome.code)}>
        {state.run.error && <div className={styles.error}>{state.run.error}</div>}
        {selected && !chosen && <div className={chrome.muted}>{t('packs.ide.run.notRun')}</div>}
        {chosen && (
          <>
            <div className={styles.meta}>
              ▶ {chosen.name} ({chosen.file})
            </div>
            {chosen.ok ? (
              <div className={styles.passed}>{t('packs.ide.run.passed')}</div>
            ) : (
              <Output text={messageOf(chosen)} controller={controller} />
            )}
          </>
        )}
        {!selected && !state.run.error && (
          <div className={chrome.muted}>{t('packs.ide.run.pick')}</div>
        )}
      </div>
    </div>
  )
}

const PLACE = /([\w./-]+\.star):(\d+)/g

// Output is a test's message with its file:line places as links; each
// part is keyed by its offset in the text.
function Output({ text, controller }: { text: string; controller: IdeController }) {
  const styles = useStyles2(getStyles)
  const parts: { at: number; node: ReactNode }[] = []
  let at = 0
  for (const match of text.matchAll(PLACE)) {
    const [whole, file = '', line = '1'] = match
    if (match.index > at) parts.push({ at, node: text.slice(at, match.index) })
    parts.push({
      at: match.index,
      node: (
        <button
          type="button"
          className={styles.place}
          onClick={() => void controller.open(controller.full(file), { line: Number(line) })}
        >
          {whole}
        </button>
      ),
    })
    at = match.index + whole.length
  }
  if (at < text.length) parts.push({ at, node: text.slice(at) })
  return (
    <div className={styles.error}>
      {parts.map((part) => (
        <Fragment key={part.at}>{part.node}</Fragment>
      ))}
    </div>
  )
}

const getStyles = (theme: GrafanaTheme2) => ({
  box: css({ display: 'flex', flex: '1 1 auto', minHeight: 0 }),
  tests: css({
    display: 'flex',
    flexDirection: 'column',
    flex: '0 0 38%',
    minWidth: 0,
    borderRight: `1px solid ${theme.colors.border.weak}`,
  }),
  output: css({
    flex: '1 1 auto',
    padding: theme.spacing(1, 1.5),
    fontSize: theme.typography.bodySmall.fontSize,
    whiteSpace: 'pre-wrap',
  }),
  meta: css({ color: theme.colors.text.secondary }),
  passed: css({ color: theme.colors.success.text }),
  error: css({ color: theme.colors.error.text }),
  place: css({
    border: 'none',
    background: 'none',
    padding: 0,
    font: 'inherit',
    color: theme.colors.text.link,
    textDecoration: 'underline',
    cursor: 'pointer',
  }),
})
