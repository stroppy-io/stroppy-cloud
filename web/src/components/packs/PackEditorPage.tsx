// The package editor: VS Code's own workbench (monaco-vscode-api, in a
// shadow root) over the version's files — the explorer, editor groups,
// search, problems, outline, quick access, keybindings, peek, call
// hierarchy and workspace symbols are VS Code's; the stroppy-pack
// extension adds the run panel, the publish flow, drafts and the
// dependency tree (ide/extension.ts). The page owns the session: the
// package's files and drafts, the language client over the door, the
// registry's verbs. The workbench itself is the application's, started
// once; the heavy modules load with this page.
import { api, unwrap } from '@api/client'
import { keys } from '@api/queries/keys'
import {
  checkPack,
  type PackClosure,
  packQueries,
  publishPack,
  resolvePack,
} from '@api/queries/packs'
import { Page } from '@app/Page'
import { PageHeader } from '@app/PageHeader'
import { css } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import { Button, LoadingPlaceholder, useStyles2, useTheme2 } from '@grafana/ui'
import { useMe } from '@hooks/useMe'
import { getAccessToken } from '@lib/auth'
import { draftKey, indexedDrafts, syncDraftSubject } from '@lib/pack-drafts'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'
import { Panel } from '../library/shared/Panel'
import { decodeFileBytes, decodeFiles, publishFiles } from './fileCodec'
import type { Activation, DependencyInfo, LspStatus, PackSession } from './ide/extension'
import type { Dependency, FileMap } from './ide/fs'
import { COMMANDS, type Translate } from './ide/manifest'
import { themeSettings } from './ide/theme'
import type { Workbench } from './ide/workbench'
import { doorSocket } from './lsp'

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

// PackEditorPage resolves the version (the latest when the URL names none);
// the session is keyed by it: a new version is a new session.
export function PackEditorPage({ slug, owner, name, version }: PackEditorPageProps) {
  const detail = useQuery(packQueries.detail(slug, owner, name))
  const ver = version ?? detail.data?.latest
  const versions = useMemo(
    () => detail.data?.versions.map((entry) => entry.version) ?? [],
    [detail.data]
  )
  return (
    <WorkbenchSession
      key={ver ?? 'none'}
      slug={slug}
      owner={owner}
      name={name}
      version={ver}
      latest={detail.data?.latest ?? ''}
      versions={versions}
      shared={detail.data?.scope === 'shared'}
    />
  )
}

interface SessionProps {
  slug: string
  owner: string
  name: string
  version: string | undefined
  latest: string
  versions: string[]
  shared: boolean
}

type Status = 'loading' | 'ready' | 'failed'

interface LanguageClient {
  start(): Promise<void>
  dispose(): Promise<void>
}

function WorkbenchSession(props: SessionProps) {
  const { slug, owner, name, version, latest, versions, shared } = props
  const { t: translate, i18n } = useTranslation()
  const t = useMemo<Translate>(() => (key, options) => translate(key, options), [translate])
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const styles = useStyles2(getStyles)
  const theme = useTheme2()
  // The drafts are the signed-in user's alone.
  const subject = useMe().id

  const files = useQuery({
    ...packQueries.files(slug, owner, name, version ?? ''),
    enabled: !!version,
  })
  const decoded = useMemo(() => files.data && decodeFiles(files.data.files), [files.data])
  // The closure is fetched here and read by the extension when it lists
  // the dependencies: a verb reads the cache, never a render's value.
  const closureKey = useMemo(
    () => [...keys.t(slug), 'packs', 'closure', owner, name, version],
    [slug, owner, name, version]
  )
  useQuery({
    queryKey: closureKey,
    queryFn: () => resolvePack(slug, `${owner}/${name}@v0`),
    enabled: !!version && !!files.data,
  })

  const host = useRef<HTMLDivElement>(null)
  const workbench = useRef<Workbench | null>(null)
  const activation = useRef<Activation | null>(null)
  const languageClient = useRef<LanguageClient | null>(null)
  const [status, setStatus] = useState<Status>('loading')
  const [failure, setFailure] = useState<string | null>(null)
  const [lsp, setLsp] = useState<LspStatus>('closed')

  const root = `/packs/${owner}/${name}@v0/${version}`
  const key = draftKey(subject, slug, owner, name, version ?? '')

  useEffect(() => {
    const element = host.current
    if (!element || !version || !files.data || !decoded) return
    let cancelled = false
    const shadow = element.shadowRoot ?? element.attachShadow({ mode: 'open' })

    // The whole start — the workbench, the package, the extension, the
    // language server — is bounded: a start that neither resolves nor
    // rejects inside the bound is a failure, shown like any other.
    void withTimeout(
      (async () => {
        const [{ workbench: start }, { activate }, lsp, client] = await Promise.all([
          import('./ide/workbench'),
          import('./ide/extension'),
          import('./ide/lsp'),
          import('monaco-languageclient/lcwrapper'),
        ])
        const { DoorRealization, languageClientConfig } = lsp
        const drafts = indexedDrafts()

        // The workbench is the application's; this mount binds its session:
        // another user since the last editor session empties the store, the
        // package's files open under the editor with this tenant's loader.
        await syncDraftSubject(subject)
        const wb = await start({ locale: i18n.language, theme, t, root: shadow })
        if (cancelled) return
        // The layout service listens to the window: a remount is a resize.
        window.dispatchEvent(new Event('resize'))
        workbench.current = wb

        const loadDependency = async (dependency: Dependency): Promise<FileMap> => {
          const packFiles = await unwrap(
            api.GET('/api/v1/t/{slug}/packs/{owner}/{name}/{version}/files', {
              params: {
                path: {
                  slug,
                  owner: dependency.owner,
                  name: dependency.name,
                  version: dependency.version,
                },
              },
            })
          )
          return decodeFileBytes(packFiles.files)
        }
        await wb.openPackage(
          {
            owner,
            name,
            version,
            root,
            files: decodeFileBytes(files.data.files),
            drafts: await drafts.load(key),
            readonly: shared,
          },
          loadDependency
        )

        // connectLsp opens the language server's door: the token as a
        // subprotocol, the package folder as the workspace. A drop shows
        // in the status bar and the banner; Reconnect opens a new session.
        const connectLsp = async (): Promise<void> => {
          const token = await getAccessToken()
          const scheme = location.protocol === 'https:' ? 'wss' : 'ws'
          const query = new URLSearchParams({ owner, name, version })
          const url = `${scheme}://${location.host}/api/v1/t/${slug}/packs/lsp?${query}`
          const realization = new DoorRealization(
            () => doorSocket(url, token),
            () => {
              if (cancelled) return
              setLsp('closed')
              activation.current?.setLspStatus('closed')
            }
          )
          const wrapper = new client.LanguageClientWrapper(
            languageClientConfig(realization, root, url)
          )
          await wrapper.start()
          await languageClient.current?.dispose()
          languageClient.current = wrapper
          if (cancelled) return
          setLsp('open')
          activation.current?.setLspStatus('open')
        }

        const session: PackSession = {
          subject,
          slug,
          owner,
          name,
          version,
          latest,
          versions,
          readonly: shared,
          t,
          originals: files.data.files,
          baseTexts: decoded.texts,
          drafts,
          dependencies: async (): Promise<DependencyInfo[]> => {
            const closure: PackClosure | undefined = queryClient.getQueryData(closureKey)
            return Object.entries(closure?.closure ?? {}).map(([address, pinned]) => {
              const slash = address.lastIndexOf('/')
              const at = address.lastIndexOf('@')
              return {
                owner: address.slice(0, slash),
                name: address.slice(slash + 1, at),
                version: pinned.version,
                files: Object.keys(pinned.files),
              }
            })
          },
          check: async (texts, runTests) =>
            checkPack(slug, {
              files: await publishFiles(files.data.files, texts),
              run_tests: runTests,
            }),
          publish: async (fileMap) =>
            publishPack(slug, { name: `${owner}/${name}`, files: fileMap }),
          onPublished: (published) => {
            void queryClient.invalidateQueries({ queryKey: [...keys.t(slug), 'packs'] })
            void navigate({
              to: '/t/$slug/packs/edit',
              params: { slug },
              search: { owner, name, version: published },
              replace: true,
            })
          },
          reconnect: () => void connectLsp(),
          reload: () => location.reload(),
        }
        activation.current = await activate(session, wb.fs)
        await connectLsp()
        setStatus('ready')
      })(),
      START_TIMEOUT_MS,
      () => t('packs.ide.startTimeout', { seconds: START_TIMEOUT_MS / 1000 })
    ).catch((error: unknown) => {
      if (cancelled) return
      setFailure(error instanceof Error ? error.message : String(error))
      setStatus('failed')
    })

    return () => {
      cancelled = true
      activation.current?.dispose()
      activation.current = null
      void languageClient.current?.dispose()
      languageClient.current = null
      workbench.current = null
      shadow.replaceChildren()
    }
    // The files at mount are the session's; later edits flow through the
    // workbench's own file system. The package's coordinates are the
    // session's identity: a new one is a new session.
  }, [
    decoded,
    files.data,
    root,
    key,
    slug,
    owner,
    name,
    version,
    latest,
    versions,
    shared,
    closureKey,
    subject,
    i18n.language,
    theme,
    t,
    navigate,
    queryClient,
  ])

  // The workbench follows the application's theme as it changes.
  useEffect(() => {
    const wb = workbench.current
    if (!wb || status !== 'ready') return
    const settings = themeSettings(theme)
    void (async () => {
      for (const [setting, value] of Object.entries(settings)) {
        const dot = setting.lastIndexOf('.')
        const section = dot < 0 ? '' : setting.slice(0, dot)
        const name = dot < 0 ? setting : setting.slice(dot + 1)
        await wb.vscode.workspace
          .getConfiguration(section)
          .update(name, value, wb.vscode.ConfigurationTarget.Global)
      }
    })()
  }, [theme, status])

  const run = (command: string) => (): void =>
    void workbench.current?.vscode.commands.executeCommand(command)

  const actions = status === 'ready' && (
    <>
      <Button variant="secondary" icon="play" onClick={run(COMMANDS.runTests)}>
        {t('packs.ide.actions.run')}
      </Button>
      <Button variant="secondary" icon="check" onClick={run(COMMANDS.check)}>
        {t('packs.editor.check')}
      </Button>
      {!shared && (
        <Button variant="primary" icon="cloud-upload" onClick={run(COMMANDS.publish)}>
          {t('packs.ide.commands.publish')}
        </Button>
      )}
    </>
  )

  return (
    <Page fill width="wide">
      <PageHeader
        title={`${owner}/${name}`}
        subtitle={version && t('packs.editor.version', { version })}
        actions={actions}
      />
      {shared && status === 'ready' && (
        <div className={styles.hint}>{t('packs.list.readOnlyHint')}</div>
      )}
      {files.error && <Panel title={t('packs.editor.refused')}>{files.error.message}</Panel>}
      {status === 'failed' && failure !== null && (
        <Panel
          title={t('packs.ide.failed')}
          actions={
            <Button variant="secondary" size="sm" onClick={() => location.reload()}>
              {t('packs.editor.reload')}
            </Button>
          }
        >
          {failure}
        </Panel>
      )}
      {status === 'ready' && lsp === 'closed' && (
        <Panel
          title={t('packs.ide.lsp.closed')}
          actions={
            <Button variant="secondary" size="sm" onClick={run(COMMANDS.reconnect)}>
              {t('packs.ide.commands.reconnect')}
            </Button>
          }
        >
          {t('packs.ide.lsp.closedHint')}
        </Panel>
      )}
      {status === 'loading' && !files.error && (
        <LoadingPlaceholder text={t('common.misc.loading')} />
      )}
      <div ref={host} className={styles.host} hidden={status !== 'ready'} />
    </Page>
  )
}

// START_TIMEOUT_MS bounds the workbench's start: the VS Code services
// initialize once, with workers and a wasm tokenizer; a slow machine takes
// a while, a hung one must still hear it failed.
const START_TIMEOUT_MS = 90_000

// withTimeout rejects when the promise outlives the bound: a start that
// hangs is a start that failed.
function withTimeout<T>(promise: Promise<T>, ms: number, message: () => string): Promise<T> {
  return new Promise<T>((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error(message())), ms)
    promise.then(
      (value) => {
        clearTimeout(timer)
        resolve(value)
      },
      (error: unknown) => {
        clearTimeout(timer)
        reject(error instanceof Error ? error : new Error(String(error)))
      }
    )
  })
}

const getStyles = (theme: GrafanaTheme2) => ({
  hint: css({ color: theme.colors.text.secondary, fontSize: theme.typography.bodySmall.fontSize }),
  host: css({
    position: 'relative',
    flex: '1 1 auto',
    minHeight: 0,
    display: 'flex',
    flexDirection: 'column',
  }),
})
