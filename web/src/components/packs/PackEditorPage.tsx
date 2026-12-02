// The package editor: a version's files in Monaco with every language
// feature wired to the pack language server over the WebSocket door, the
// publication checks live, «pack test» on a lens, the platform's locked
// lines as virtual lines, and a save that publishes the edited files as the
// next rc. Monaco and the protocol library load with the page's editor,
// not with the application.
import { api, unwrap } from '@api/client'
import { keys } from '@api/queries/keys'
import { packMutations, packQueries } from '@api/queries/packs'
import { Page } from '@app/Page'
import { PageHeader } from '@app/PageHeader'
import { toast } from '@app/Toaster'
import { css } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import { Button, LoadingPlaceholder, useStyles2, useTheme2 } from '@grafana/ui'
import { getAccessToken } from '@lib/auth'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import type * as monaco from 'monaco-editor'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ApplyWorkspaceEditRequest } from 'vscode-languageserver-protocol'
import { z } from 'zod'
import { Panel } from '../library/shared/Panel'
import type { EditorModule, EditorStatus } from './editor'
import { decodeBase64, decodeFiles, dependencyOf, isTextFile, publishFiles } from './fileCodec'
import { bumpManifest, nextRC, offerProtocols } from './lsp'

export const editorSearchSchema = z.object({
  owner: z.string().min(1),
  name: z.string().min(1),
  version: z.string().optional().catch(undefined),
})

export interface PackEditorPageProps {
  slug: string
  owner: string
  name: string
  version?: string
}

type Model = monaco.editor.ITextModel
type Editor = monaco.editor.IStandaloneCodeEditor
type Client = Awaited<ReturnType<EditorModule['connect']>>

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
  const theme = useTheme2()
  const publish = useMutation(packMutations.publish(props.slug))
  const files = useQuery({
    ...packQueries.files(props.slug, props.owner, props.name, props.version ?? ''),
    enabled: !!props.version,
  })
  const decoded = useMemo(() => files.data && decodeFiles(files.data.files), [files.data])

  const [active, setActive] = useState<string | null>(null)
  const [edits, setEdits] = useState<Record<string, string>>({})
  const [markers, setMarkers] = useState<monaco.editor.IMarker[]>([])
  const [verdict, setVerdict] = useState<string | null>(null)
  const [status, setStatus] = useState<EditorStatus>('connecting')
  const [_readOnly, setReadOnly] = useState(false)
  const editorRef = useRef<Editor | null>(null)
  const clientRef = useRef<Client | null>(null)
  const modelsRef = useRef(new Map<string, Model>())
  const openedRef = useRef(new Map<string, Model>())
  const switchRef = useRef<((path: string) => void) | null>(null)
  const cleanupRef = useRef<(() => void) | null>(null)
  const ensureModelRef = useRef<(uri: monaco.Uri) => Promise<Model | null>>(async () => null)
  const root = `/packs/${props.owner}/${props.name}@v0/${props.version}`

  const currentFile = active ?? (decoded && Object.keys(decoded.texts).sort()[0]) ?? null
  const textOf = (path: string) => edits[path] ?? decoded?.texts[path]
  const dirty = Object.keys(edits).some((path) => edits[path] !== decoded?.texts[path])
  const next = nextRC(props.latest ?? props.version ?? '0.0.0')

  useEffect(() => () => cleanupRef.current?.(), [])

  useEffect(() => {
    if (currentFile) switchRef.current?.(currentFile)
  }, [currentFile])

  // Unsaved changes guard the way out: a reload or a navigation away asks.
  useEffect(() => {
    if (!dirty) return
    const guard = (event: BeforeUnloadEvent) => {
      event.preventDefault()
    }
    window.addEventListener('beforeunload', guard)
    return () => window.removeEventListener('beforeunload', guard)
  }, [dirty])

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

  const check = () => {
    const client = clientRef.current
    if (client) void runCommandLazy(client, '').then(setVerdict)
  }

  const actions = (
    <>
      <Button variant="secondary" icon="play" onClick={check} disabled={status !== 'open'}>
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

  const binary = currentFile !== null && !isTextFile(currentFile)

  return (
    <Page fill width="wide">
      <PageHeader
        title={`${props.owner}/${props.name}`}
        subtitle={props.version && t('packs.editor.version', { version: props.version })}
        actions={actions}
      />
      {props.shared && <div className={styles.hint}>{t('packs.list.readOnlyHint')}</div>}
      {status === 'closed' && (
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
              <EditorBox
                texts={decoded.texts}
                root={root}
                colors={{
                  background: theme.colors.background.canvas,
                  foreground: theme.colors.text.primary,
                  muted: theme.colors.text.secondary,
                  border: theme.colors.border.weak,
                  accent: theme.colors.info.text,
                  isDark: theme.isDark,
                }}
                onMount={(editor, m) => {
                  editorRef.current = editor
                  cleanupRef.current = mount(
                    editor,
                    m,
                    props,
                    root,
                    decoded.texts,
                    modelsRef,
                    openedRef,
                    switchRef,
                    ensureModelRef,
                    clientRef,
                    setEdits,
                    setMarkers,
                    setReadOnly,
                    setStatus,
                    setVerdict
                  )
                }}
              />
            )}
          </div>
          <div className={styles.footer}>
            {verdict !== null && (
              <Panel title={t('packs.editor.verdict')} dense>
                <pre className={styles.pre}>{verdict}</pre>
              </Panel>
            )}
            <Panel title={t('packs.editor.problems', { count: markers.length })} dense>
              {markers.length === 0 ? (
                <span className={styles.muted}>{t('packs.editor.noProblems')}</span>
              ) : (
                <ul className={styles.problems}>
                  {markers.map((marker, i) => (
                    <li key={`${marker.resource.path}:${i}`}>
                      <button
                        type="button"
                        className={styles.link}
                        onClick={() => setActive(relative(marker.resource.path, root))}
                      >
                        {relative(marker.resource.path, root)}:{marker.startLineNumber}:
                        {marker.startColumn}
                      </button>{' '}
                      <span className={styles.code}>{codeText(marker)}</span> {marker.message}
                    </li>
                  ))}
                </ul>
              )}
            </Panel>
          </div>
        </div>
      )}
    </Page>
  )
}

// runCommandLazy runs «pack test» without the editor module at hand: the
// connection is the client's own.
async function runCommandLazy(client: Client, file: string): Promise<string> {
  const result = await client.connection.sendRequest('workspace/executeCommand', {
    command: 'stroppy.packTest',
    arguments: [file],
  })
  return typeof result === 'string' ? result : ''
}

// EditorBox measures its box, loads the editor module and mounts the editor
// once, with the first file's model.
function EditorBox({
  texts,
  root,
  colors,
  onMount,
}: {
  texts: Record<string, string>
  root: string
  colors: Parameters<EditorModule['defineTheme']>[0]
  onMount: (editor: Editor, m: EditorModule) => void
}) {
  const ref = useRef<HTMLDivElement>(null)
  const mounted = useRef(false)

  useEffect(() => {
    const container = ref.current
    if (!container || mounted.current) return
    mounted.current = true
    let editor: Editor | undefined

    void import('./editor').then((m) => {
      if (!ref.current) return
      m.defineTheme(colors)
      const first = Object.keys(texts).sort()[0] ?? 'pack.star'
      const model = m.monaco.editor.createModel(
        texts[first] ?? '',
        m.LANGUAGE,
        m.monaco.Uri.file(`${root}/${first}`)
      )
      editor = m.createEditor(container, model, {
        minimap: { enabled: false },
        fontSize: 12,
        scrollBeyondLastLine: false,
        tabSize: 4,
        renderWhitespace: 'selection',
      })
      onMount(editor, m)
    })

    return () => {
      mounted.current = false
      editor?.dispose()
    }
    // The texts at mount are the session's; later edits flow through models.
  }, [texts, root, onMount, colors])

  return <div ref={ref} className={css({ flex: '1 1 auto', minHeight: 320, display: 'flex' })} />
}

// mount builds the session's models, wires the language client over the door
// and keeps the page informed; it returns the cleanup for an unmount.
function mount(
  editor: Editor,
  m: EditorModule,
  props: SessionProps,
  root: string,
  texts: Record<string, string>,
  modelsRef: { current: Map<string, Model> },
  openedRef: { current: Map<string, Model> },
  switchRef: { current: ((path: string) => void) | null },
  ensureModelRef: { current: (uri: monaco.Uri) => Promise<Model | null> },
  clientRef: { current: Client | null },
  setEdits: (updater: (prev: Record<string, string>) => Record<string, string>) => void,
  setMarkers: (markers: monaco.editor.IMarker[]) => void,
  setReadOnly: (v: boolean) => void,
  setStatus: (s: EditorStatus) => void,
  setVerdict: (v: string | null) => void
): () => void {
  const models = modelsRef.current
  const opened = openedRef.current
  const dispose: monaco.IDisposable[] = []

  for (const [path, text] of Object.entries(texts)) {
    if (models.has(path)) continue
    const language = path.endsWith('.star') ? m.LANGUAGE : 'plaintext'
    const model = m.monaco.editor.createModel(text, language, m.monaco.Uri.file(`${root}/${path}`))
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
      const model = m.monaco.editor.createModel(
        decodeBase64(file.content),
        path.endsWith('.star') ? m.LANGUAGE : 'plaintext',
        m.monaco.Uri.file(`/packs/${dep.owner}/${dep.name}@v0/${dep.version}/${path}`)
      )
      opened.set(model.uri.path, model)
      if (clientRef.current) m.announce(clientRef.current, model, dispose)
    }
    return opened.get(uri.path) ?? null
  }
  m.setModelOpener(ensureModelRef.current)

  switchRef.current = (path) => {
    const model = models.get(path) ?? opened.get(path)
    if (!model) return
    editor.setModel(model)
    setReadOnly(!models.has(path))
    editor.updateOptions({ readOnly: !models.has(path) || props.shared })
  }

  const collectMarkers = () => {
    const resources = [...models.values(), ...opened.values()].map((model) => model.uri)
    setMarkers(resources.flatMap((resource) => m.monaco.editor.getModelMarkers({ resource })))
  }
  dispose.push(m.monaco.editor.onDidChangeMarkers(collectMarkers))

  // The platform's locked lines of the current file as whole virtual lines:
  // above the first statement of `run`'s body and after its last one, never
  // part of the model; a hover shows the documentation.
  let zones: monaco.editor.IViewZoneChangeAccessor | null = null
  const zoneIds: string[] = []
  const drawLockedLines = async () => {
    const client = clientRef.current
    const model = editor.getModel()
    if (!client || !model || model.getLanguageId() !== m.LANGUAGE) return
    const lines = await m.lockedLines(client.connection, model.uri.toString())
    if (zones) {
      for (const id of zoneIds.splice(0)) zones.removeZone(id)
    }
    editor.changeViewZones((accessor) => {
      zones = accessor
      const byLine = new Map<number, typeof lines>()
      for (const line of lines) byLine.set(line.Line, [...(byLine.get(line.Line) ?? []), line])
      for (const [afterLineNumber, group] of byLine) {
        const node = document.createElement('div')
        node.style.cssText = 'font: 12px monospace; line-height: 18px; opacity: 0.85;'
        for (const line of group) {
          const row = document.createElement('div')
          row.textContent = `┃ ${line.Text}    # ${line.Doc.split('.')[0]}`
          row.title = line.Doc
          row.style.cursor = 'help'
          node.appendChild(row)
        }
        const id = accessor.addZone({
          afterLineNumber: afterLineNumber - 1,
          heightInLines: group.length,
          domNode: node,
        })
        zoneIds.push(id)
      }
    })
  }

  let client: Client | null = null
  let disposed = false

  void getAccessToken()
    .then((token) => {
      const proto = location.protocol === 'https:' ? 'wss' : 'ws'
      const query = new URLSearchParams({
        owner: props.owner,
        name: props.name,
        version: props.version ?? '',
      })
      const url = `${proto}://${location.host}/api/v1/t/${props.slug}/packs/lsp?${query}`
      return m.connect(url, offerProtocols(token), (s) => {
        if (!disposed) setStatus(s)
      })
    })
    .then((conn) => {
      if (!conn || disposed) return
      client = conn
      clientRef.current = conn
      dispose.push(...m.wire(conn))
      m.bindCommand(editor, conn.connection, setVerdict)
      // A quick fix's edits go through the models.
      dispose.push(
        conn.connection.onRequest(ApplyWorkspaceEditRequest.type, async (params) => {
          await m.applyWorkspaceEdit(params.edit)
          return { applied: true }
        })
      )
      const refresh = () => void drawLockedLines()
      refresh()
      dispose.push(editor.onDidChangeModel(refresh))
      for (const model of models.values()) dispose.push(model.onDidChangeContent(refresh))
    })
    .catch((err: Error) => {
      if (disposed) return
      setStatus('closed')
      toast.error(err.message)
    })

  return () => {
    disposed = true
    for (const d of dispose) d.dispose()
    client?.close()
    switchRef.current = null
    clientRef.current = null
    for (const model of [...models.values(), ...opened.values()]) model.dispose()
    models.clear()
    opened.clear()
  }
}

function relative(path: string, root: string): string {
  return path.startsWith(`${root}/`) ? path.slice(root.length + 1) : path
}

function codeText(marker: monaco.editor.IMarker): string {
  return typeof marker.code === 'string' ? marker.code : (marker.code?.value ?? '')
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
  editor: css({ flex: '1 1 auto', minHeight: 320, display: 'flex', flexDirection: 'column' }),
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

function refusedText(items: { file: string; line: number; col: number; code: string }[]): string {
  return items.map((d) => `${d.file}:${d.line}:${d.col} ${d.code}`).join('\n')
}
