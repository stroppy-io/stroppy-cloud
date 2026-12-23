// The package editor: an IntelliJ-like shell (ide/PackIde) over Monaco
// editors and VS Code's services (TextMate highlighting, models, the
// language client) — no part of VS Code's own interface. The page owns
// the session: the package's files and drafts, the language client over
// the door, the registry's verbs. The services are the application's,
// started once; the heavy modules load with this page's first session.

import { keys } from '@api/queries/keys'
import { checkPack, packQueries, publishPack } from '@api/queries/packs'
import { Page } from '@app/Page'
import { Panel } from '@components/Panel'
import { css } from '@emotion/css'
import { Button, LoadingPlaceholder, useStyles2, useTheme2 } from '@grafana/ui'
import { useMe } from '@hooks/useMe'
import { getAccessToken } from '@lib/auth'
import { draftKey, indexedDrafts, syncDraftSubject } from '@lib/pack-drafts'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { type ComponentType, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'
import type { Mode } from '@/kit/tokens'
import { decodeFileBytes, decodeFiles, publishFiles } from './fileCodec'
import type { IdeController, PackSession, SavedLayout } from './ide/controller'
import { dependenciesOf } from './ide/dependencies'
import type { Dependency, FileMap } from './ide/fs'
import type { Translate } from './ide/manifest'
import type { PackIdeProps } from './ide/PackIde'
import { moduleAddress, packageRoot } from './ide/package-path'
import { RENEW_EVERY_MS, RENEW_SESSION, renewer, Supervisor } from './ide/reconnect'
import type { Services } from './ide/services'
import { browseVersion } from './list-model'
import { doorSocket, STUB_REQUEST } from './lsp'

export const editorSearchSchema = z.object({
  owner: z.string().min(1),
  name: z.string().min(1),
  version: z.string().optional().catch(undefined),
})

// The section the code belongs to: its editor's address.
const EDITORS = { tests: '/t/$slug/tests/edit', packs: '/t/$slug/packs/edit' } as const
export type EditorSection = keyof typeof EDITORS

export interface PackEditorPageProps {
  section: EditorSection
  slug: string
  owner: string
  name: string
  version?: string
}

// PackEditorPage resolves the version (the latest when the URL names none);
// the session is keyed by it: a new version is a new session.
export function PackEditorPage({ section, slug, owner, name, version }: PackEditorPageProps) {
  const detail = useQuery(packQueries.detail(slug, owner, name))
  const ver = version ?? (detail.data && browseVersion(detail.data))
  const versions = useMemo(
    () => detail.data?.versions.map((entry) => entry.version) ?? [],
    [detail.data]
  )
  return (
    <Page fill width="wide">
      <EditorSession
        key={ver ?? 'none'}
        section={section}
        slug={slug}
        owner={owner}
        name={name}
        version={ver}
        latest={detail.data?.latest ?? ''}
        versions={versions}
        shared={detail.data?.scope === 'shared'}
      />
    </Page>
  )
}

interface SessionProps {
  section: EditorSection
  slug: string
  owner: string
  name: string
  version: string | undefined
  latest: string
  versions: string[]
  shared: boolean
}

type Started =
  | { status: 'loading' }
  | { status: 'failed'; error: string }
  | {
      status: 'ready'
      controller: IdeController
      Ide: ComponentType<PackIdeProps>
      reconnect: () => void
    }

// The layout a package's editor kept across reloads: localStorage is the
// outside, so it is parsed, never trusted.
const layoutSchema = z.object({
  tabs: z.array(z.array(z.string())).max(2),
  active: z.array(z.string().nullable()).max(2),
  side: z.enum(['project', 'structure']).nullable(),
  bottom: z.enum(['problems', 'run', 'find']).nullable(),
})

function layoutStore(owner: string, name: string): PackSession['layout'] {
  const key = `stroppy.pack-ide.${owner}/${name}`
  return {
    load: (): SavedLayout | null => {
      try {
        const parsed = layoutSchema.safeParse(JSON.parse(localStorage.getItem(key) ?? 'null'))
        return parsed.success ? parsed.data : null
      } catch {
        return null
      }
    },
    save: (layout) => localStorage.setItem(key, JSON.stringify(layout)),
  }
}

function EditorSession(props: SessionProps) {
  const { section, slug, owner, name, version, latest, versions, shared } = props
  const { t: translate, i18n } = useTranslation()
  const t = useMemo<Translate>(() => (key, options) => translate(key, options), [translate])
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const styles = useStyles2(getStyles)
  const theme = useTheme2()
  const mode: Mode = theme.isDark ? 'dark' : 'light'
  // The services start in the theme of the moment; later changes go
  // through setMode.
  const startMode = useRef(mode)
  // The drafts are the signed-in user's alone.
  const subject = useMe().id

  const files = useQuery({
    ...packQueries.files(slug, owner, name, version ?? ''),
    enabled: !!version,
  })
  const decoded = useMemo(() => files.data && decodeFiles(files.data.files), [files.data])
  const release = useQuery({
    ...packQueries.release(slug, owner, name, version ?? ''),
    enabled: !!version,
    select: (data) => data.closure,
  })
  const pinned = release.data

  const [started, setStarted] = useState<Started>({ status: 'loading' })
  const [svc, setSvc] = useState<Services | null>(null)

  useEffect(() => {
    if (!version || !files.data || !decoded || !pinned) return
    const packFiles = files.data.files
    let cancelled = false
    let dispose = (): void => {}

    void withTimeout(
      (async () => {
        const start = await import('./ide/start')
        const drafts = indexedDrafts()
        // Another user since the last editor session empties the store.
        await syncDraftSubject(subject)
        const services = await start.services({ locale: i18n.language, mode: startMode.current })
        if (cancelled) return
        const key = draftKey(subject, slug, owner, name, version)
        const savedDrafts = await drafts.load(key)
        if (cancelled) return
        const deactivate = services.activateStyles()
        const pkg = { owner, name, version }
        const loadDependency = async (dependency: Dependency): Promise<FileMap> => {
          if (pinned[moduleAddress(dependency)]?.version !== dependency.version) return {}
          const found = await queryClient.fetchQuery(
            packQueries.files(slug, dependency.owner, dependency.name, dependency.version)
          )
          return decodeFileBytes(found.files)
        }
        const mount = services.fs.openPackage(
          {
            owner,
            name,
            version,
            files: decodeFileBytes(packFiles),
            drafts: savedDrafts,
            readonly: shared,
          },
          loadDependency
        )

        const session: PackSession = {
          mount,
          subject,
          slug,
          owner,
          name,
          version,
          latest,
          versions,
          readonly: shared,
          t,
          originals: packFiles,
          baseTexts: decoded.texts,
          versionTexts: async (other) =>
            decodeFiles(
              (await queryClient.fetchQuery(packQueries.files(slug, owner, name, other))).files
            ).texts,
          drafts,
          dependencies: dependenciesOf(pinned, moduleAddress(pkg)),
          check: async (texts, runTests, tests) =>
            checkPack(slug, {
              files: await publishFiles(packFiles, texts),
              run_tests: runTests,
              tests,
            }),
          publish: async (fileMap) => {
            const result = await publishPack(slug, { name: `${owner}/${name}`, files: fileMap })
            if (result.ok)
              await Promise.all(
                ['packs', 'tests'].map((kind) =>
                  queryClient.invalidateQueries({ queryKey: [...keys.t(slug), kind] })
                )
              )
            return result
          },
          layout: layoutStore(owner, name),
        }
        const controller = new start.IdeController(session, services.fs, services.setOpener)

        // The language server's link: the token as a subprotocol, the
        // package folder as the workspace. The supervisor keeps it up — a
        // drop reconnects quietly, the status bar says so, and only a link
        // down for the whole window asks the user (the banner). The open
        // session gets every fresh token, so it outlives the first one.
        let wrapper: InstanceType<typeof start.LanguageClientWrapper> | null = null
        let renewal: ReturnType<typeof setInterval> | undefined
        const root = packageRoot(pkg)
        const open = async (): Promise<boolean> => {
          clearInterval(renewal)
          const token = await getAccessToken()
          const scheme = location.protocol === 'https:' ? 'wss' : 'ws'
          const query = new URLSearchParams({ owner, name, version })
          const url = `${scheme}://${location.host}/api/v1/t/${slug}/packs/lsp?${query}`
          const realization = new start.DoorRealization(
            () => doorSocket(url, token),
            () => {
              if (!cancelled && wrapper === next) supervisor.dropped()
            }
          )
          const next = new start.LanguageClientWrapper(
            start.languageClientConfig(realization, root, url, t)
          )
          await wrapper?.dispose()
          wrapper = next
          try {
            await next.start()
          } catch {
            return false
          }
          const client = next.getLanguageClient()
          if (!client || cancelled || wrapper !== next) return false
          services.fs.setStubLoader((path) =>
            client.sendRequest<string>(STUB_REQUEST, { uri: `file://${path}` }).catch(() => null)
          )
          const tick = renewer(
            () => getAccessToken(),
            async (fresh) => {
              await client.sendRequest(RENEW_SESSION, { token: fresh })
            },
            token,
            () => supervisor.dropped()
          )
          renewal = setInterval(() => void tick(), RENEW_EVERY_MS)
          return true
        }
        const supervisor = new Supervisor(open, (state) => {
          if (cancelled) return
          const client = state === 'open' ? (wrapper?.getLanguageClient() ?? null) : null
          controller.setServer(client, state)
        })
        const nudge = () => {
          if (document.visibilityState === 'visible') void supervisor.nudge()
        }
        const checkpoint = () => void controller.saveDrafts()
        const visibility = () => {
          if (document.visibilityState === 'hidden') checkpoint()
          else nudge()
        }
        window.addEventListener('online', nudge)
        window.addEventListener('pagehide', checkpoint)
        document.addEventListener('visibilitychange', visibility)

        dispose = () => {
          window.removeEventListener('online', nudge)
          window.removeEventListener('pagehide', checkpoint)
          document.removeEventListener('visibilitychange', visibility)
          clearInterval(renewal)
          supervisor.dispose()
          controller.dispose()
          void wrapper?.dispose()
          deactivate()
        }
        if (cancelled) return dispose()
        setSvc(services)
        setStarted({
          status: 'ready',
          controller,
          Ide: start.PackIde,
          reconnect: () => void supervisor.retryNow(),
        })
        await supervisor.start()
      })(),
      START_TIMEOUT_MS,
      () => t('packs.ide.startTimeout', { seconds: START_TIMEOUT_MS / 1000 })
    ).catch((error: Error) => {
      if (!cancelled) setStarted({ status: 'failed', error: error.message })
    })

    return () => {
      cancelled = true
      dispose()
    }
    // The files at mount are the session's; later edits flow through the
    // editor's own file system. The package's coordinates are the
    // session's identity: a new one is a new session. The theme follows
    // through setMode below, not a new session.
  }, [
    decoded,
    files.data,
    slug,
    owner,
    name,
    version,
    latest,
    versions,
    shared,
    pinned,
    subject,
    i18n.language,
    t,
    queryClient,
  ])

  // The editor follows the application's theme as it changes.
  useEffect(() => {
    void svc?.setMode(mode)
  }, [svc, mode])

  const loadError = files.error ?? release.error
  if (loadError) return <Panel title={t('packs.editor.refused')}>{loadError.message}</Panel>
  if (started.status === 'failed') {
    return (
      <Panel
        title={t('packs.ide.failed')}
        actions={
          <Button variant="secondary" size="sm" onClick={() => location.reload()}>
            {t('packs.editor.reload')}
          </Button>
        }
      >
        {started.error}
      </Panel>
    )
  }
  if (started.status === 'loading') return <LoadingPlaceholder text={t('common.misc.loading')} />

  const { Ide, controller, reconnect } = started
  return (
    <div className={styles.host}>
      <Ide
        controller={controller}
        onReconnect={reconnect}
        onVersion={(other) =>
          void navigate({
            to: EDITORS[section],
            params: { slug },
            search: { owner, name, version: other },
          })
        }
        onPublished={(published) =>
          void navigate({
            to: EDITORS[section],
            params: { slug },
            search: { owner, name, version: published },
            replace: true,
          })
        }
      />
    </div>
  )
}

// START_TIMEOUT_MS bounds the editor's start: the services initialize once,
// with workers and a wasm tokenizer; a slow machine takes a while, a hung
// one must still hear it failed.
const START_TIMEOUT_MS = 90_000

// withTimeout rejects when the promise outlives the bound.
function withTimeout<T>(promise: Promise<T>, ms: number, message: () => string): Promise<T> {
  return new Promise<T>((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error(message())), ms)
    promise.then(
      (value) => {
        clearTimeout(timer)
        resolve(value)
      },
      (error: Error) => {
        clearTimeout(timer)
        reject(error)
      }
    )
  })
}

const getStyles = () => ({
  host: css({ flex: '1 1 auto', minHeight: 0, display: 'flex', flexDirection: 'column' }),
})
