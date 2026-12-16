// The publish dialog: the changed files against a chosen version in a
// diff, the version to publish as, the checks run as the publish will run
// them; Publish waits for a clean check.

import { toast } from '@app/Toaster'
import * as monaco from '@codingame/monaco-vscode-editor-api'
import { css, cx } from '@emotion/css'
import type { GrafanaTheme2, SelectableValue } from '@grafana/data'
import { Button, Field, Input, Modal, Select, Spinner, useStyles2 } from '@grafana/ui'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { getChrome } from './chrome'
import type { IdeController } from './controller'
import { FileIcon, IdeIcon } from './IdeIcon'
import { LANGUAGE_ID } from './lsp'
import { type ChangedPath, changedPaths, versionCandidates } from './publish'
import type { CheckResult } from './testing'
import { useIde } from './useIde'

const VERSION = /^\d+\.\d+\.\d+(-rc\.\d+)?$/
const CUSTOM = '__custom__'

type Checks =
  | { state: 'running' }
  | { state: 'done'; errors: number }
  | { state: 'failed'; error: string }

interface PublishDialogProps {
  controller: IdeController
  onClose: () => void
  onPublished: (version: string) => void
}

function languageOf(path: string): string {
  if (path.endsWith('.star')) return LANGUAGE_ID
  if (path.endsWith('.json')) return 'json'
  return 'plaintext'
}

function errorsOf(result: CheckResult): number {
  return (
    result.diagnostics.filter((finding) => finding.severity !== 'warning').length +
    result.tests.filter((test) => !test.ok).length
  )
}

export function PublishDialog({ controller, onClose, onPublished }: PublishDialogProps) {
  const { t } = useTranslation()
  const state = useIde(controller)
  const chrome = useStyles2(getChrome)
  const styles = useStyles2(getStyles)
  const session = controller.session
  const candidates = useMemo(() => versionCandidates(session.latest, session.versions), [session])
  const [version, setVersion] = useState(candidates[0]?.version ?? '')
  const [custom, setCustom] = useState<string | null>(null)
  const [compare, setCompare] = useState(session.version)
  const [compareTexts, setCompareTexts] = useState<Record<string, string>>(session.baseTexts)
  const [selected, setSelected] = useState<string | null>(null)
  const [checks, setChecks] = useState<Checks>({ state: 'running' })
  const [publishing, setPublishing] = useState(false)
  const diffHost = useRef<HTMLDivElement>(null)

  const target = custom ?? version
  const validVersion = VERSION.test(target)
  const changes: ChangedPath[] = useMemo(
    () => changedPaths(compareTexts, state.texts),
    [compareTexts, state.texts]
  )
  const shown = selected ?? changes[0]?.path ?? null

  // The checks run once on open, against the files as they are.
  useEffect(() => {
    let current = true
    controller.verify().then(
      (result) => current && setChecks({ state: 'done', errors: errorsOf(result) }),
      (error: Error) => current && setChecks({ state: 'failed', error: error.message })
    )
    return () => {
      current = false
    }
  }, [controller])

  useEffect(() => {
    if (compare === session.version) {
      setCompareTexts(session.baseTexts)
      return
    }
    let current = true
    void session.versionTexts(compare).then((texts) => current && setCompareTexts(texts))
    return () => {
      current = false
    }
  }, [compare, session])

  useEffect(() => {
    const element = diffHost.current
    if (!element || shown === null) return
    const language = languageOf(shown)
    const original = monaco.editor.createModel(compareTexts[shown] ?? '', language)
    const modified = monaco.editor.createModel(state.texts[shown] ?? '', language)
    const diff = monaco.editor.createDiffEditor(element, {
      readOnly: true,
      automaticLayout: true,
      renderSideBySide: false,
      minimap: { enabled: false },
      glyphMargin: false,
      scrollBeyondLastLine: false,
    })
    diff.setModel({ original, modified })
    return () => {
      diff.dispose()
      original.dispose()
      modified.dispose()
    }
  }, [shown, compareTexts, state.texts])

  const versionOptions: SelectableValue<string>[] = [
    ...candidates.map((choice) => ({
      value: choice.version,
      label: choice.version,
      description: t(`packs.ide.publish.kinds.${choice.kind}`),
    })),
    { value: CUSTOM, label: t('packs.ide.publish.custom') },
  ]
  const compareOptions: SelectableValue<string>[] = [
    { value: session.version, label: t('packs.ide.publish.base', { version: session.version }) },
    ...session.versions
      .filter((other) => other !== session.version)
      .map((other) => ({ value: other, label: other })),
  ]

  const blocked =
    publishing ||
    !validVersion ||
    changes.length === 0 ||
    checks.state !== 'done' ||
    checks.errors > 0
  const reason =
    changes.length === 0
      ? t('packs.ide.publish.nothing')
      : !validVersion
        ? t('packs.ide.publish.invalidVersion')
        : checks.state === 'running'
          ? t('packs.ide.publish.checking')
          : checks.state === 'done' && checks.errors > 0
            ? t('packs.ide.publish.fixFirst')
            : undefined

  const handlePublish = async (): Promise<void> => {
    setPublishing(true)
    try {
      const result = await controller.publish(target)
      if (result === 'noManifest') {
        toast.error(t('packs.ide.publish.noManifest'))
      } else if (result.ok) {
        toast.success(t('packs.ide.publish.done', { version: target }))
        onPublished(target)
      } else {
        setChecks({ state: 'done', errors: Math.max(errorsOf(result), 1) })
        toast.error(result.error ?? t('packs.ide.publish.refused', { count: errorsOf(result) }))
      }
    } catch (error) {
      toast.error(error, { title: t('packs.ide.publish.failed') })
    } finally {
      setPublishing(false)
    }
  }

  return (
    <Modal
      isOpen
      title={t('packs.ide.publish.title', {
        name: `${session.owner}/${session.name}`,
        version: target,
      })}
      onDismiss={onClose}
      className={styles.modal}
    >
      <p className={chrome.muted}>{t('packs.ide.publish.immutable')}</p>
      <div className={styles.body}>
        <ul className={cx(chrome.list, styles.files)}>
          {changes.length === 0 && (
            <li className={chrome.empty}>{t('packs.ide.publish.nothing')}</li>
          )}
          {changes.map((change) => (
            <li key={change.path}>
              <button
                type="button"
                className={cx(chrome.row, change.path === shown && chrome.selected)}
                onClick={() => setSelected(change.path)}
              >
                <FileIcon path={change.path} />
                <span
                  className={cx(
                    chrome.label,
                    change.kind === 'added' ? chrome.added : chrome.modified
                  )}
                >
                  {change.path}
                </span>
                <span className={chrome.location}>
                  {t(`packs.ide.publish.change.${change.kind}`)}
                </span>
              </button>
            </li>
          ))}
        </ul>
        <div ref={diffHost} className={styles.diff} />
      </div>
      <div className={styles.row}>
        <Field label={t('packs.ide.publish.version')} className={styles.field}>
          <Select
            width={22}
            options={versionOptions}
            value={custom === null ? version : CUSTOM}
            onChange={(option) => {
              if (option.value === CUSTOM) setCustom('')
              else {
                setCustom(null)
                setVersion(option.value ?? '')
              }
            }}
          />
        </Field>
        {custom !== null && (
          <Field
            label={t('packs.ide.publish.customPrompt')}
            invalid={custom !== '' && !validVersion}
            error={t('packs.ide.publish.invalidVersion')}
            className={styles.field}
          >
            <Input
              width={18}
              value={custom}
              placeholder={t('packs.ide.publish.customPlaceholder')}
              onChange={(event) => setCustom(event.currentTarget.value.trim())}
            />
          </Field>
        )}
        <Field label={t('packs.ide.publish.compare')} className={styles.field}>
          <Select
            width={22}
            options={compareOptions}
            value={compare}
            onChange={(option) => setCompare(option.value ?? session.version)}
          />
        </Field>
        <div className={styles.checks}>
          {checks.state === 'running' && (
            <>
              <Spinner size="sm" /> {t('packs.ide.publish.checking')}
            </>
          )}
          {checks.state === 'failed' && <span className={styles.bad}>{checks.error}</span>}
          {checks.state === 'done' && checks.errors > 0 && (
            <button
              type="button"
              className={styles.link}
              onClick={() => {
                controller.showBottom('problems')
                onClose()
              }}
            >
              <IdeIcon name="status-error" />
              {t('packs.ide.publish.checksFailed', { count: checks.errors })}
            </button>
          )}
          {checks.state === 'done' && checks.errors === 0 && (
            <span className={styles.good}>
              <IdeIcon name="status-success" />
              {t('packs.ide.publish.checksPassed')}
            </span>
          )}
        </div>
        <span className={chrome.grow} />
        <Button variant="secondary" fill="outline" onClick={onClose}>
          {t('common.actions.cancel')}
        </Button>
        <Button
          variant="primary"
          disabled={blocked}
          tooltip={reason}
          icon={publishing ? 'spinner' : 'upload'}
          onClick={() => void handlePublish()}
        >
          {t('packs.ide.publish.action')}
        </Button>
      </div>
    </Modal>
  )
}

const getStyles = (theme: GrafanaTheme2) => ({
  modal: css({ width: `min(${theme.spacing(120)}, 95vw)` }),
  body: css({
    display: 'flex',
    height: '50vh',
    border: `1px solid ${theme.colors.border.weak}`,
    borderRadius: theme.shape.radius.default,
    overflow: 'hidden',
  }),
  files: css({
    flex: `0 0 ${theme.spacing(32)}`,
    overflowY: 'auto',
    borderRight: `1px solid ${theme.colors.border.weak}`,
  }),
  diff: css({ flex: '1 1 auto', minWidth: 0 }),
  row: css({
    display: 'flex',
    alignItems: 'flex-end',
    gap: theme.spacing(1.5),
    marginTop: theme.spacing(2),
  }),
  field: css({ marginBottom: 0 }),
  checks: css({
    display: 'flex',
    alignItems: 'center',
    gap: theme.spacing(0.5),
    height: theme.spacing(4),
    whiteSpace: 'nowrap',
    fontSize: theme.typography.bodySmall.fontSize,
  }),
  good: css({
    display: 'flex',
    alignItems: 'center',
    gap: theme.spacing(0.5),
    color: theme.colors.success.text,
  }),
  bad: css({ color: theme.colors.error.text }),
  link: css({
    display: 'flex',
    alignItems: 'center',
    gap: theme.spacing(0.5),
    border: 'none',
    background: 'none',
    padding: 0,
    color: theme.colors.error.text,
    font: 'inherit',
    cursor: 'pointer',
    textDecoration: 'underline',
  }),
})
