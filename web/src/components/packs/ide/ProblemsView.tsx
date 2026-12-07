// The Problems tool window: the language server's diagnostics and the last
// check's findings, by file; a click goes to the spot.

import { cx } from '@emotion/css'
import { useStyles2 } from '@grafana/ui'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { getChrome } from './chrome'
import type { IdeController, Problem } from './controller'
import { FileIcon, IdeIcon } from './IdeIcon'
import { useIde } from './useIde'

export function ProblemsView({ controller }: { controller: IdeController }) {
  const { t } = useTranslation()
  const state = useIde(controller)
  const chrome = useStyles2(getChrome)

  const byFile = useMemo(() => {
    const groups = new Map<string, Problem[]>()
    for (const problem of state.problems) {
      groups.set(problem.path, [...(groups.get(problem.path) ?? []), problem])
    }
    return [...groups]
  }, [state.problems])

  if (byFile.length === 0)
    return <div className={chrome.empty}>{t('packs.ide.problems.empty')}</div>

  return (
    <ul className={cx(chrome.scroll, chrome.list)}>
      {byFile.map(([path, problems]) => (
        <li key={path}>
          <div className={chrome.row}>
            <FileIcon path={path} />
            <b className={chrome.label}>{controller.label(path)}</b>
            <span className={chrome.muted}>
              {t('packs.ide.problems.count', { count: problems.length })}
            </span>
          </div>
          <ul className={chrome.list}>
            {problems.map((problem) => (
              <li key={`${problem.line}:${problem.column}:${problem.message}`}>
                <button
                  type="button"
                  className={cx(chrome.row, chrome.indented)}
                  onClick={() =>
                    void controller.open(path, { line: problem.line, column: problem.column })
                  }
                >
                  <IdeIcon
                    name={
                      problem.severity === 'error'
                        ? 'status-error'
                        : problem.severity === 'warning'
                          ? 'status-warning'
                          : 'status-info'
                    }
                  />
                  <span className={chrome.label} title={problem.message}>
                    {problem.message}
                  </span>
                  {problem.source && <span className={chrome.muted}>{problem.source}</span>}
                  <span className={chrome.location}>
                    {problem.line}:{problem.column}
                  </span>
                </button>
              </li>
            ))}
          </ul>
        </li>
      ))}
    </ul>
  )
}
