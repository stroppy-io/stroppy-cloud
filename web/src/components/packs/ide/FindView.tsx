// The Find tool window: Find in Files over the package's texts (case,
// whole words, regex), Replace in Files on Ctrl+Shift+R; a match opens at
// its place.

import { toast } from '@app/Toaster'
import { css, cx } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import { Button, Input, ToolbarButton, useStyles2 } from '@grafana/ui'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { getChrome } from './chrome'
import type { IdeController } from './controller'
import { FileIcon } from './IdeIcon'
import { type FindOptions, findInFiles, MAX_MATCHES, type Match } from './search'
import { useIde } from './useIde'

// FindSeed is what opens the window: the selected text and whether to
// replace; the nonce tells a new request from a re-render.
export interface FindSeed {
  query: string
  replace: boolean
  nonce: number
}

interface FindViewProps {
  controller: IdeController
  seed: FindSeed
}

export function FindView({ controller, seed }: FindViewProps) {
  const { t } = useTranslation()
  const state = useIde(controller)
  const chrome = useStyles2(getChrome)
  const styles = useStyles2(getStyles)
  const input = useRef<HTMLInputElement>(null)
  const [query, setQuery] = useState(seed.query)
  const [replacement, setReplacement] = useState('')
  const [replacing, setReplacing] = useState(seed.replace)
  const [options, setOptions] = useState<FindOptions>({
    matchCase: false,
    words: false,
    regex: false,
  })

  // A new request (Ctrl+Shift+F again, with another selection) refills the
  // query and takes the focus.
  useEffect(() => {
    if (seed.query !== '') setQuery(seed.query)
    setReplacing(seed.replace)
    input.current?.focus()
    input.current?.select()
  }, [seed])

  const result = useMemo(
    () => findInFiles(state.texts, query, options),
    [state.texts, query, options]
  )

  const byFile = useMemo(() => {
    const groups = new Map<string, Match[]>()
    if (result.ok)
      for (const match of result.matches)
        groups.set(match.file, [...(groups.get(match.file) ?? []), match])
    return [...groups]
  }, [result])

  const toggle = (key: keyof FindOptions) => (): void =>
    setOptions({ ...options, [key]: !options[key] })
  const count = result.ok ? result.matches.length : 0

  const handleReplace = async (): Promise<void> => {
    const replaced = await controller.replaceAll(query, replacement, options)
    toast.success(t('packs.ide.find.replaced', { count: replaced }))
  }

  return (
    <div className={styles.box}>
      <div className={styles.query}>
        <Input
          ref={input}
          className={styles.input}
          value={query}
          placeholder={t('packs.ide.find.placeholder')}
          invalid={!result.ok}
          onChange={(event) => setQuery(event.currentTarget.value)}
          suffix={
            <span className={styles.toggles}>
              <ToolbarButton
                variant={options.matchCase ? 'active' : 'default'}
                onClick={toggle('matchCase')}
                tooltip={t('packs.ide.find.matchCase')}
              >
                Aa
              </ToolbarButton>
              <ToolbarButton
                variant={options.words ? 'active' : 'default'}
                onClick={toggle('words')}
                tooltip={t('packs.ide.find.words')}
              >
                W
              </ToolbarButton>
              <ToolbarButton
                variant={options.regex ? 'active' : 'default'}
                onClick={toggle('regex')}
                tooltip={t('packs.ide.find.regex')}
              >
                .*
              </ToolbarButton>
            </span>
          }
        />
        {replacing && (
          <>
            <Input
              className={styles.input}
              value={replacement}
              placeholder={t('packs.ide.find.replacePlaceholder')}
              onChange={(event) => setReplacement(event.currentTarget.value)}
            />
            <Button
              size="sm"
              variant="secondary"
              disabled={count === 0 || controller.session.readonly}
              onClick={() => void handleReplace()}
            >
              {t('packs.ide.find.replaceAll', { count })}
            </Button>
          </>
        )}
        <span className={chrome.muted}>
          {!result.ok
            ? t('packs.ide.find.badRegex')
            : count >= MAX_MATCHES
              ? t('packs.ide.find.tooMany', { count })
              : t('packs.ide.find.count', { count })}
        </span>
      </div>
      <ul className={cx(chrome.scroll, chrome.list)}>
        {byFile.map(([file, matches]) => (
          <li key={file}>
            <div className={chrome.row}>
              <FileIcon path={file} />
              <b className={chrome.label}>{file}</b>
              <span className={chrome.muted}>
                {t('packs.ide.find.inFile', { count: matches.length })}
              </span>
            </div>
            <ul className={chrome.list}>
              {matches.map((match) => (
                <li key={`${match.line}:${match.column}`}>
                  <button
                    type="button"
                    className={cx(chrome.row, chrome.indented, chrome.code)}
                    onClick={() =>
                      void controller.open(controller.full(file), {
                        line: match.line,
                        column: match.column,
                      })
                    }
                  >
                    <span className={chrome.muted}>{match.line}</span>
                    <span className={chrome.label}>
                      {match.preview.slice(0, match.column - 1).trimStart()}
                      <mark className={styles.mark}>
                        {match.preview.slice(match.column - 1, match.column - 1 + match.length)}
                      </mark>
                      {match.preview.slice(match.column - 1 + match.length)}
                    </span>
                    <span className={chrome.location}>
                      {match.line}:{match.column}
                    </span>
                  </button>
                </li>
              ))}
            </ul>
          </li>
        ))}
      </ul>
    </div>
  )
}

const getStyles = (theme: GrafanaTheme2) => ({
  box: css({ display: 'flex', flexDirection: 'column', flex: '1 1 auto', minHeight: 0 }),
  query: css({
    display: 'flex',
    alignItems: 'center',
    gap: theme.spacing(1),
    padding: theme.spacing(0.5, 1),
    flex: '0 0 auto',
  }),
  input: css({ flex: '1 1 0', minWidth: 0 }),
  toggles: css({ display: 'flex', gap: theme.spacing(0.25) }),
  mark: css({
    background: theme.colors.warning.transparent,
    color: theme.colors.text.primary,
    borderRadius: theme.shape.radius.sm,
  }),
})
