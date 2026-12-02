// The package editor: a version's files in Monaco with the language server
// behind the WebSocket door, the publication checks live, «pack test» on
// a lens, and a save that publishes the edited files as the next rc.
import { api, unwrap } from '@api/client'
import { keys } from '@api/queries/keys'
import { packMutations, packQueries } from '@api/queries/packs'
import { Page } from '@app/Page'
import { PageHeader } from '@app/PageHeader'
import { toast } from '@app/Toaster'
import { css } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import { Button, LoadingPlaceholder, type Monaco, type MonacoEditor, useStyles2 } from '@grafana/ui'
import { getAccessToken } from '@lib/auth'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import type * as monaco from 'monaco-editor'
import { lazy, type ReactNode, Suspense, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { Diagnostic } from 'vscode-languageserver-protocol'
import { z } from 'zod'
import { Panel } from '../library/shared/Panel'
import {
  type DecodedFiles,
  decodeBase64,
  decodeFiles,
  dependencyOf,
  isTextFile,
  publishFiles,
} from './fileCodec'
import {
  bumpManifest,
  type LspConnection,
  LspRefused,
  type LspStatus,
  nextRC,
  openLsp,
} from './lsp'
import {
  LANGUAGE,
  openDocument,
  PACK_TEST_COMMAND,
  registerStarlark,
  runCommand,
  type ServerHooks,
  syncDocument,
  wire,
} from './starlark'

export const editorSearchSchema = z.object({
  owner: z.string().min(1),
  name: z.string().min(1),
  version: z.string().optional().catch(undefined),
})

const CodeEditor = lazy(async () => {
  const [{ setupMonaco }, ui] = await Promise.all([
    import('../code/monaco-setup'),
    import('@grafana/ui'),
  ])
  setupMonaco()
  return { default: ui.CodeEditor }
})

export interface PackEditorPageProps {
  slug: string
  owner: string
  name: string
  version?: string
}

// PackEditorPage resolves the version (the latest when the URL names none);
// the session is keyed by it: a new version is a new session.
export function PackEditorPage({ slug, owner, name, version }: PackEditorPageProps) {
  const detail = useQuery(packQueries.detail(slug, owner, name))
  const ver = version ?? detail.data?.latest
  return (
    <EditorSession
      key={ver ?? 'none'}
      slug={slug}
      owner={owner}
      name={name}
      version={ver}
      latest={detail.data?.latest}
      shared={detail.data?.scope === 'shared'}
    />
  )
}

interface SessionProps {
  slug: string
  owner: string
  name: string
  version: string | undefined
  latest: string | undefined
  shared: boolean
}

function EditorSession(props: SessionProps) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const styles = useStyles2(getStyles)
  const publish = useMutation(packMutations.publish(props.slug))
  const files = useQuery({
    ...packQueries.files(props.slug, props.owner, props.name, props.version ?? ''),
    enabled: !!props.version,
  })
  const decoded = useMemo(() => files.data && decodeFiles(files.data.files), [files.data])

  const [active, setActive] = useState<string | null>(null)
  const [edits, setEdits] = useState<Record<string, string>>({})
  const [diagnostics, setDiagnostics] = useState<Map<string, Diagnostic[]>>(new Map())
  const [verdict, setVerdict] = useState<string | null>(null)
  const [lspStatus, setLspStatus] = useState<LspStatus>('connecting')
  const [refused, setRefused] = useState(false)
  const [readOnly, setReadOnly] = useState(false)
  const lspRef = useRef<LspConnection | null>(null)
  const switchRef = useRef<((path: string) => void) | null>(null)
  const cleanupRef = useRef<(() => void) | null>(null)
  const ensureModelRef = useRef<(uri: monaco.Uri) => Promise<monaco.editor.ITextModel | null>>(
    async () => null
  )

  const currentFile = active ?? (decoded && sortedFiles(decoded)[0]) ?? null
  const textOf = (path: string) => edits[path] ?? decoded?.texts[path]
  const dirty = Object.keys(edits).some((path) => edits[path] !== decoded?.texts[path])
  const next = nextRC(props.latest ?? props.version ?? '0.0.0')

  const hooks: ServerHooks = useMemo(
    () => ({
      ensureModel: (uri) => ensureModelRef.current(uri),
      onDiagnostics: (uri, items) => setDiagnostics((prev) => new Map(prev).set(uri.path, items)),
      onMessage: (text) => toast.info(text),
      onCommand: (text) => setVerdict(text),
    }),
    []
  )

  useEffect(() => () => cleanupRef.current?.(), [])

  useEffect(() => {
    if (currentFile) switchRef.current?.(currentFile)
  }, [currentFile])

  const save = async () => {
    if (!decoded || !files.data) return
    const manifest = textOf('pack.star')
    if (manifest === undefined) {
      toast.error(t('packs.editor.noManifest'))
      return
    }
    const texts = { ...decoded.texts, ...edits, 'pack.star': bumpManifest(manifest, next) }
    publish.mutate(
      { name: `${props.owner}/${props.name}`, files: await publishFiles(files.data.files, texts) },
      {
        onSuccess: (result) => {
          if (!result.ok) {
            toast.error(t('packs.editor.saveFailed'))
            setVerdict(refusedText(result.diagnostics))
            return
          }
          toast.success(t('packs.editor.saved', { version: next }))
          void queryClient.invalidateQueries({ queryKey: [...keys.t(props.slug), 'packs'] })
          void navigate({
            to: '/t/$slug/packs/edit',
            params: { slug: props.slug },
            search: { owner: props.owner, name: props.name, version: next },
            replace: true,
          })
        },
        onError: (err) => toast.error(err.message),
      }
    )
  }

  const actions = (
    <>
      <Button
        variant="secondary"
        icon="play"
        onClick={() =>
          lspRef.current && void runCommand(lspRef.current, hooks, PACK_TEST_COMMAND, [''])
        }
        disabled={!lspRef.current}
      >
        {t('packs.editor.check')}
      </Button>
      {!props.shared && (
        <Button
          variant="primary"
          icon="save"
          onClick={() => void save()}
          disabled={!dirty || publish.isPending}
        >
          {t('packs.editor.save', { version: next })}
        </Button>
      )}
    </>
  )

  const problemCount = [...diagnostics.values()].reduce((n, items) => n + items.length, 0)
  const binary = currentFile !== null && !isTextFile(currentFile)

  return (
    <Page fill width="wide">
      <PageHeader
        title={`${props.owner}/${props.name}`}
        subtitle={props.version && t('packs.editor.version', { version: props.version })}
        actions={actions}
      />
      {props.shared && <div className={styles.hint}>{t('packs.list.readOnlyHint')}</div>}
      {refused && <Panel title={t('packs.editor.refused')}>{t('packs.editor.refusedHint')}</Panel>}
      {lspStatus === 'closed' && (
        <Panel
          title={t('packs.editor.connectionLost')}
          actions={
            <Button variant="secondary" size="sm" onClick={() => location.reload()}>
              {t('packs.editor.reload')}
            </Button>
          }
        >
          {t('packs.editor.connectionLostHint')}
        </Panel>
      )}
      {files.error && <Panel title={t('packs.editor.refused')}>{files.error.message}</Panel>}
      {!decoded && !files.error && <LoadingPlaceholder text={t('common.misc.loading')} />}
      {decoded && files.data && (
        <div className={styles.layout}>
          <div className={styles.tabs} role="tablist">
            {Object.keys(files.data.files)
              .sort()
              .map((path) => (
                <button
                  key={path}
                  type="button"
                  role="tab"
                  aria-selected={path === currentFile}
                  className={styles.tab(path === currentFile)}
                  onClick={() => setActive(path)}
                >
                  {path}
                  {edits[path] !== undefined && edits[path] !== decoded.texts[path] && ' •'}
                </button>
              ))}
          </div>
          <div className={styles.editor}>
            {binary ? (
              <Panel title={t('packs.editor.binary')} dense>
                {currentFile}
              </Panel>
            ) : (
              <Suspense fallback={<LoadingPlaceholder text={t('common.misc.loading')} />}>
                <FillEditor>
                  {(height) => (
                    <CodeEditor
                      value=""
                      language={LANGUAGE}
                      height={height}
                      readOnly={readOnly || props.shared}
                      showMiniMap={false}
                      showLineNumbers
                      monacoOptions={{ scrollBeyondLastLine: false, fontSize: 12 }}
                      onEditorDidMount={(editor, monacoModule) => {
                        cleanupRef.current = mount(
                          editor,
                          monacoModule,
                          props,
                          decoded.texts,
                          hooks,
                          setEdits,
                          setReadOnly,
                          setLspStatus,
                          setRefused,
                          lspRef,
                          switchRef,
                          ensureModelRef
                        )
                      }}
                    />
                  )}
                </FillEditor>
              </Suspense>
            )}
          </div>
          <div className={styles.footer}>
            {verdict !== null && (
              <Panel title={t('packs.editor.verdict')} dense>
                <pre className={styles.pre}>{verdict}</pre>
              </Panel>
            )}
            <Panel title={t('packs.editor.problems', { count: problemCount })} dense>
              {problemCount === 0 ? (
                <span className={styles.muted}>{t('packs.editor.noProblems')}</span>
              ) : (
                <ul className={styles.problems}>
                  {[...diagnostics.entries()].flatMap(([path, items]) =>
                    items.map((d, i) => (
                      <li key={`${path}:${i}`}>
                        <button
                          type="button"
                          className={styles.link}
                          onClick={() => setActive(path)}
                        >
                          {path}:{d.range.start.line + 1}:{d.range.start.character + 1}
                        </button>{' '}
                        <span className={styles.code}>{t(`packs.checks.${codeKey(d)}`)}</span>{' '}
                        {typeof d.message === 'string' ? d.message : d.message.value}
                      </li>
                    ))
                  )}
                </ul>
              )}
            </Panel>
          </div>
        </div>
      )}
    </Page>
  )
}

// FillEditor measures its box and renders the editor at that height: the
// design system's CodeEditor sizes itself to a number, not to a flex cell.
function FillEditor({ children }: { children: (height: number) => ReactNode }) {
  const ref = useRef<HTMLDivElement>(null)
  const [height, setHeight] = useState(0)
  useEffect(() => {
    const el = ref.current
    if (!el) return
    const ro = new ResizeObserver(([entry]) => {
      if (entry) setHeight(Math.floor(entry.contentRect.height))
    })
    ro.observe(el)
    return () => ro.disconnect()
  }, [])
  return <div ref={ref}>{height > 0 && children(height)}</div>
}

type Model = monaco.editor.ITextModel

// mount builds the session's models, wires the server and opens the door;
// it returns the cleanup for the editor's unmount.
function mount(
  editor: MonacoEditor,
  monacoModule: Monaco,
  props: SessionProps,
  texts: Record<string, string>,
  hooks: ServerHooks,
  setEdits: (updater: (prev: Record<string, string>) => Record<string, string>) => void,
  setReadOnly: (v: boolean) => void,
  setLspStatus: (s: LspStatus) => void,
  setRefused: (v: boolean) => void,
  lspRef: { current: LspConnection | null },
  switchRef: { current: ((path: string) => void) | null },
  ensureModelRef: { current: (uri: monaco.Uri) => Promise<Model | null> }
): () => void {
  registerStarlark(monacoModule)
  const root = `/packs/${props.owner}/${props.name}@v0/${props.version}`
  const models = new Map<string, Model>()
  const opened = new Map<string, Model>()
  const dispose: monaco.IDisposable[] = []
  let session: LspConnection | null = null
  let disposed = false

  for (const [path, text] of Object.entries(texts)) {
    const model = monacoModule.editor.createModel(
      text,
      LANGUAGE,
      monacoModule.Uri.file(`${root}/${path}`)
    )
    models.set(path, model)
    model.onDidChangeContent(() => setEdits((prev) => ({ ...prev, [path]: model.getValue() })))
  }

  // A dependency's file, opened on demand for a jump: read-only in the editor.
  ensureModelRef.current = async (uri) => {
    const own = uri.path.startsWith(`${root}/`)
      ? models.get(uri.path.slice(root.length + 1))
      : undefined
    const known = own ?? opened.get(uri.path)
    if (known) return known
    const dep = dependencyOf(uri.path, root)
    if (!dep) return null
    const files = await unwrap(
      api.GET('/api/v1/t/{slug}/packs/{owner}/{name}/{version}/files', {
        params: {
          path: { slug: props.slug, owner: dep.owner, name: dep.name, version: dep.version },
        },
      })
    )
    for (const [path, file] of Object.entries(files.files)) {
      if (!isTextFile(path)) continue
      const model = monacoModule.editor.createModel(
        decodeBase64(file.content),
        path.endsWith('.star') ? LANGUAGE : 'plaintext',
        monacoModule.Uri.file(`/packs/${dep.owner}/${dep.name}@v0/${dep.version}/${path}`)
      )
      opened.set(model.uri.path, model)
      if (session) openDocument(session, model)
    }
    return opened.get(uri.path) ?? null
  }

  switchRef.current = (path) => {
    const model = models.get(path) ?? opened.get(path)
    if (!model) return
    editor.setModel(model)
    setReadOnly(!models.has(path))
  }

  void getAccessToken()
    .then((token) => {
      const proto = location.protocol === 'https:' ? 'wss' : 'ws'
      const query = new URLSearchParams({
        owner: props.owner,
        name: props.name,
        version: props.version ?? '',
        token,
      })
      return openLsp(`${proto}://${location.host}/api/v1/t/${props.slug}/packs/lsp?${query}`)
    })
    .then((conn) => {
      if (disposed) {
        conn.close()
        return
      }
      session = conn
      lspRef.current = conn
      const off = conn.onStatus(setLspStatus)
      dispose.push({ dispose: off })
      dispose.push(...wire(monacoModule, editor, conn, hooks))
      for (const model of [...models.values(), ...opened.values()]) {
        openDocument(conn, model)
        dispose.push(syncDocument(conn, model))
      }
    })
    .catch((err: Error) => {
      if (disposed) return
      if (err instanceof LspRefused) setRefused(true)
      else setLspStatus('closed')
    })

  return () => {
    disposed = true
    for (const d of dispose) d.dispose()
    session?.close()
    switchRef.current = null
    lspRef.current = null
    for (const m of [...models.values(), ...opened.values()]) m.dispose()
  }
}

const getStyles = (theme: GrafanaTheme2) => ({
  layout: css({
    display: 'flex',
    flexDirection: 'column',
    flex: '1 1 auto',
    minHeight: 0,
    gap: theme.spacing(1),
  }),
  hint: css({ color: theme.colors.text.secondary, fontSize: theme.typography.bodySmall.fontSize }),
  tabs: css({
    display: 'flex',
    gap: 2,
    flexWrap: 'wrap',
    borderBottom: `1px solid ${theme.colors.border.weak}`,
  }),
  tab: (on: boolean) =>
    css({
      background: 'transparent',
      border: 'none',
      borderBottom: on ? `2px solid ${theme.colors.primary.border}` : '2px solid transparent',
      color: on ? theme.colors.text.primary : theme.colors.text.secondary,
      padding: '6px 10px',
      cursor: 'pointer',
      fontFamily: theme.typography.fontFamilyMonospace,
      fontSize: 12,
    }),
  editor: css({ flex: '1 1 auto', minHeight: 240, display: 'flex', flexDirection: 'column' }),
  fill: css({ flex: '1 1 auto', minHeight: 0 }),
  footer: css({
    display: 'flex',
    flexDirection: 'column',
    gap: theme.spacing(1),
    maxHeight: '30vh',
    overflow: 'auto',
  }),
  pre: css({
    margin: 0,
    whiteSpace: 'pre-wrap',
    fontSize: 12,
    fontFamily: theme.typography.fontFamilyMonospace,
  }),
  problems: css({
    margin: 0,
    padding: 0,
    listStyle: 'none',
    display: 'flex',
    flexDirection: 'column',
    gap: 4,
    fontSize: 12,
  }),
  link: css({
    background: 'none',
    border: 'none',
    color: theme.colors.text.link,
    cursor: 'pointer',
    padding: 0,
    font: 'inherit',
  }),
  code: css({ color: theme.colors.text.secondary }),
  muted: css({ color: theme.colors.text.secondary }),
})

function sortedFiles(decoded: DecodedFiles): string[] {
  return Object.keys(decoded.texts).sort()
}

function codeKey(d: Diagnostic): string {
  return typeof d.code === 'string' ? d.code : 'evaluation_failed'
}

function refusedText(items: { file: string; line: number; col: number; code: string }[]): string {
  return items.map((d) => `${d.file}:${d.line}:${d.col} ${d.code}`).join('\n')
}
