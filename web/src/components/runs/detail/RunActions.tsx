import { keys } from '@api/queries/keys'
import { type RerunBody, runMutations } from '@api/queries/runs'
import type { Run } from '@api/types'
import { toast } from '@app/Toaster'
import { ConfirmAction } from '@components/ConfirmAction'
import { FavoriteButton } from '@components/FavoriteButton'
import { ShareModal } from '@components/ShareModal'
import { Button, ButtonGroup, Dropdown, Menu, Tooltip } from '@grafana/ui'
import { isTerminal, keepActionBlocker } from '@helpers/run-status'
import { useRunTitle } from '@hooks/useRunTitle'
import { useTenant } from '@hooks/useTenant'
import { downloadText } from '@lib/download'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { KeepExtendModal } from './KeepExtendModal'
import { KeepReleaseModal } from './KeepReleaseModal'
import { RerunDrawer } from './RerunDrawer'

type Dialog = 'none' | 'clone' | 'share' | 'keep' | 'release'

// Header actions of a run, gated by role. Every mutation invalidates the tenant cache and toasts.
export function RunActions({ run }: { run: Run }) {
  const { t } = useTranslation()
  const { slug, can } = useTenant()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const [dialog, setDialog] = useState<Dialog>('none')
  const invalidate = () => qc.invalidateQueries({ queryKey: keys.t(slug) })
  const terminal = isTerminal(run.status)
  const runTitle = useRunTitle()
  const title = runTitle(run)
  const active = run.status === 'running' || run.status === 'pending'
  const canRun = can('run')
  const keepBlocker = keepActionBlocker(run, canRun)
  const canCancel = can('cancel-any-run', run.author.id)

  const cancel = useMutation({
    mutationFn: () => runMutations.cancel(slug, run.id),
    onSuccess: () => {
      toast.success(t('runs.toasts.cancelRequested'))
      void invalidate()
    },
    onError: (e) => toast.error(e),
  })
  const rerun = useMutation({
    mutationFn: (body: RerunBody) => runMutations.rerun(slug, run.id, body),
    onSuccess: (created) => {
      toast.success(t('runs.toasts.rerunStarted', { name: runTitle(created) }))
      void invalidate()
      setDialog('none')
      void navigate({ to: '/t/$slug/runs/$id', params: { slug, id: created.id } })
    },
    onError: (e) => toast.error(e),
  })
  const keepExtend = useMutation({
    mutationFn: (duration: string) => runMutations.keepExtend(slug, run.id, duration),
    onSuccess: () => {
      toast.success(t('runs.toasts.keepExtended'))
      void invalidate()
      setDialog('none')
    },
  })
  const keepRelease = useMutation({
    mutationFn: () => runMutations.keepRelease(slug, run.id),
    onSuccess: () => {
      toast.success(t('runs.toasts.keepReleased'))
      void invalidate()
      setDialog('none')
    },
    onError: (e) => toast.error(e),
  })
  const remove = useMutation({
    mutationFn: () => runMutations.remove(slug, run.id),
    onSuccess: () => {
      toast.success(t('runs.toasts.deleted', { name: title }))
      void invalidate()
      void navigate({ to: '/t/$slug/runs', params: { slug }, search: {} as never })
    },
    onError: (e) => toast.error(e),
  })
  const exportRun = useMutation({
    mutationFn: async (format: 'json' | 'md') => {
      const res = (await runMutations.export(slug, run.id, format)) as unknown
      const safe = `${title}-${run.id.slice(0, 8)}`.replace(/[^\w.-]+/g, '_')
      if (format === 'json') {
        downloadText(`${safe}.json`, JSON.stringify(res, null, 2), 'application/json')
      } else {
        const content =
          typeof res === 'string'
            ? res
            : ((res as { content?: string })?.content ?? JSON.stringify(res, null, 2))
        downloadText(`${safe}.md`, content, 'text/markdown')
      }
    },
    onSuccess: () => toast.success(t('runs.toasts.exported')),
    onError: (e) => toast.error(e),
  })

  return (
    <>
      {active && (
        <Tooltip
          content={canCancel ? t('runs.actions.cancelHint') : t('runs.actions.noPermission')}
        >
          <Button
            variant="destructive"
            fill="outline"
            icon="times"
            disabled={!canCancel || cancel.isPending || run.status === 'cancelling'}
            onClick={() => cancel.mutate()}
          >
            {t('common.actions.cancel')}
          </Button>
        </Tooltip>
      )}
      {terminal && run.pack && (
        <ButtonGroup>
          <Tooltip content={canRun ? t('runs.actions.rerunHint') : t('runs.actions.noPermission')}>
            <Button
              icon="repeat"
              disabled={!canRun || rerun.isPending}
              onClick={() => rerun.mutate({})}
            >
              {t('runs.actions.rerun')}
            </Button>
          </Tooltip>
          <Dropdown
            overlay={
              <Menu>
                <Menu.Item
                  label={t('runs.actions.clone')}
                  description={t('runs.actions.clonePackHint')}
                  icon="copy"
                  disabled={!canRun}
                  onClick={() => setDialog('clone')}
                />
              </Menu>
            }
          >
            <Button
              icon="angle-down"
              tooltip={t('runs.actions.rerunOptions')}
              aria-label={t('runs.actions.rerunOptions')}
              disabled={!canRun}
            />
          </Dropdown>
        </ButtonGroup>
      )}
      <Button
        variant="secondary"
        icon="share-alt"
        disabled={!can('share')}
        onClick={() => setDialog('share')}
      >
        {t('common.actions.share')}
      </Button>
      <FavoriteButton kind="run" id={run.id} value={run.is_favorite} size="lg" />
      <Dropdown
        overlay={
          <Menu>
            <Menu.Group label={t('runs.actions.groupRun')}>
              {run.pack && !terminal && (
                <Menu.Item
                  label={t('runs.actions.clone')}
                  description={t('runs.actions.clonePackHint')}
                  icon="copy"
                  disabled={!canRun}
                  onClick={() => setDialog('clone')}
                />
              )}
            </Menu.Group>
            <Menu.Group label={t('runs.actions.groupKeep')}>
              <Menu.Item
                label={t('runs.keep.extend')}
                description={t(keepBlocker ?? 'runs.keep.extendHint')}
                icon="lock"
                disabled={!!keepBlocker || keepExtend.isPending}
                onClick={() => setDialog('keep')}
              />
              <Menu.Item
                label={t('runs.keep.release')}
                description={t(keepBlocker ?? 'runs.keep.releaseHint')}
                icon="unlock"
                destructive
                disabled={!!keepBlocker || keepRelease.isPending}
                onClick={() => setDialog('release')}
              />
            </Menu.Group>
            <Menu.Group label={t('common.actions.export')}>
              <Menu.Item
                label={t('runs.actions.exportJson')}
                icon="brackets-curly"
                onClick={() => exportRun.mutate('json')}
              />
              <Menu.Item
                label={t('runs.actions.exportMd')}
                icon="file-alt"
                onClick={() => exportRun.mutate('md')}
              />
            </Menu.Group>
            <Menu.Divider />
            <Menu.Item
              label={t('common.actions.compare')}
              icon="columns"
              onClick={() =>
                void navigate({
                  to: '/t/$slug/compare',
                  params: { slug },
                  search: { runs: [run.id] } as never,
                })
              }
            />
            <ConfirmAction
              title={t('common.confirm.deleteTitle', { name: title })}
              body={t('runs.actions.deleteBody')}
              onConfirm={() => remove.mutateAsync()}
            >
              {(open) => (
                <Menu.Item
                  label={t('common.actions.delete')}
                  description={terminal ? undefined : t('runs.actions.deleteNotTerminal')}
                  icon="trash-alt"
                  destructive
                  disabled={!canCancel || !terminal}
                  onClick={open}
                />
              )}
            </ConfirmAction>
          </Menu>
        }
      >
        <Button variant="secondary" icon="ellipsis-v" aria-label={t('common.actions.more')} />
      </Dropdown>

      {dialog === 'clone' && (
        <RerunDrawer
          run={run}
          onClose={() => setDialog('none')}
          onSubmit={(body) => rerun.mutateAsync(body)}
        />
      )}
      <KeepExtendModal
        run={run}
        isOpen={dialog === 'keep'}
        onClose={() => setDialog('none')}
        onSubmit={(d) => keepExtend.mutateAsync(d)}
      />
      {dialog === 'release' && (
        <KeepReleaseModal
          name={title}
          pending={keepRelease.isPending}
          onClose={() => setDialog('none')}
          onConfirm={() => keepRelease.mutate()}
        />
      )}
      <ShareModal
        isOpen={dialog === 'share'}
        onClose={() => setDialog('none')}
        defaultTitle={title}
        configs={!run.pack}
        onCreate={async (input) => {
          const share = await runMutations.share(slug, run.id, {
            scope: input.scope,
            ttl: input.ttl,
            title: input.title || undefined,
          })
          void invalidate()
          return share
        }}
      />
    </>
  )
}
