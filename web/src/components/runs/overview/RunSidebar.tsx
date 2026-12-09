import { keys } from '@api/queries/keys'
import { runMutations } from '@api/queries/runs'
import type { Run, Schemas } from '@api/types'
import { AppLink } from '@app/AppLink'
import { toast } from '@app/Toaster'
import { CopyText } from '@components/CopyText'
import { KeyValueList } from '@components/KeyValueList'
import type { PageTabs } from '@components/pack-pages/layout'
import { PackRunPage } from '@components/runs/detail/PackRunPage'
import { TagsEditor } from '@components/TagsEditor'
import { UserLabel } from '@components/UserAvatar'
import { css } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import { Divider, Stack, Switch, Text, useStyles2 } from '@grafana/ui'
import { formatDuration } from '@helpers/format'
import { rankedPackageTest } from '@helpers/run-ranking'
import { formatDateTime } from '@helpers/time'
import { useTenant } from '@hooks/useTenant'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { NotesEditor } from './NotesEditor'
import { RunRankPlaces } from './RunRankPlaces'

const getStyles = (theme: GrafanaTheme2) => ({
  root: css({ display: 'flex', flexDirection: 'column', gap: theme.spacing(2) }),
  switchRow: css({
    display: 'flex',
    alignItems: 'center',
    justifyContent: 'space-between',
    gap: theme.spacing(1),
  }),
  hint: css({ color: theme.colors.text.secondary, fontSize: theme.typography.bodySmall.fontSize }),
})

const nilId = '00000000-0000-0000-0000-000000000000'

// Right column of the overview: snapshot, provider & sizes, trigger lineage, rating, labels, notes.
export function RunSidebar({
  run,
  pageTabs,
  onSelect,
}: {
  run: Run
  // The package run's own sidebar page; the core's fields follow it.
  pageTabs?: PageTabs
  onSelect?: (next: PageTabs) => void
}) {
  const styles = useStyles2(getStyles)
  const { t } = useTranslation()
  const { slug, can } = useTenant()
  const qc = useQueryClient()
  const canEdit = can('run')
  const patch = useMutation({
    mutationFn: (body: Schemas['RunPatch']) => runMutations.patch(slug, run.id, body),
    onSuccess: () => {
      toast.success(t('runs.toasts.saved'))
      void qc.invalidateQueries({ queryKey: keys.t(slug) })
    },
    onError: (e) => toast.error(e),
  })
  const s = run.summary
  const snap = run.snapshot
  const ref = run.trigger_ref
  const rankedTest = rankedPackageTest(run)
  // A run launched without a profile carries the nil id: no provider.
  const providerName =
    snap.provider_profile.name ||
    s?.provider_profile?.name ||
    (snap.provider_profile.id === nilId ? undefined : snap.provider_profile.id)
  // A stand operation works on machines the stand already has: no provider
  // stands behind it, no stand is kept after it, and it measures nothing to
  // rate.
  const provider = providerName
    ? [
        {
          label: t('common.fields.provider'),
          value: (
            <span>
              {providerName}{' '}
              {s?.provider_kind && <Text color="secondary">· {s.provider_kind}</Text>}
            </span>
          ),
        },
      ]
    : []

  return (
    <div className={styles.root}>
      {run.pack && onSelect && (
        <>
          <PackRunPage
            slug={slug}
            id={run.id}
            surface="sidebar"
            selection={pageTabs}
            onSelect={onSelect}
            height={200}
          />
          <Divider spacing={0} />
        </>
      )}
      <KeyValueList
        title={t('runs.overview.snapshot.title')}
        items={[
          ...(run.pack ? [{ label: t('runs.packTest'), value: run.pack.test }] : []),
          ...provider,
          ...(run.stand_op
            ? []
            : [
                {
                  label: t('runs.overview.snapshot.keep'),
                  value:
                    snap.keep && snap.keep !== '0s'
                      ? formatDuration(snap.keep)
                      : t('common.misc.no'),
                },
              ]),
          { label: t('common.fields.id'), value: <CopyText value={run.id} /> },
        ]}
      />
      <Divider spacing={0} />
      <KeyValueList
        title={t('runs.overview.trigger.title')}
        items={[
          { label: t('runs.filters.trigger'), value: t(`common.trigger.${run.trigger}`) },
          ...(ref?.schedule_id
            ? [
                {
                  label: t('runs.overview.trigger.schedule'),
                  value: (
                    <AppLink to="/t/$slug/schedules/$id" params={{ slug, id: ref.schedule_id }}>
                      {ref.schedule_id}
                    </AppLink>
                  ),
                },
              ]
            : []),
          ...(ref?.parent_run_id
            ? [
                {
                  label: t('runs.overview.trigger.parent'),
                  value: (
                    <AppLink to="/t/$slug/runs/$id" params={{ slug, id: ref.parent_run_id }}>
                      {t('runs.overview.trigger.parentRun')}
                    </AppLink>
                  ),
                },
              ]
            : []),
          { label: t('common.fields.author'), value: <UserLabel user={run.author} /> },
          { label: t('common.fields.created'), value: formatDateTime(run.created_at) },
          ...(run.finished_at
            ? [{ label: t('common.fields.finished'), value: formatDateTime(run.finished_at) }]
            : []),
          ...(run.graphene?.run_ref
            ? [{ label: 'graphene', value: <CopyText value={run.graphene.run_ref} /> }]
            : []),
        ]}
      />
      {!run.stand_op && <Divider spacing={0} />}
      {!run.stand_op && (
        <Stack direction="column" gap={1}>
          <Text element="h3" variant="bodySmall" weight="medium" color="secondary">
            {t('runs.overview.rating.title').toUpperCase()}
          </Text>
          <div className={styles.switchRow}>
            <span>
              {t('runs.overview.rating.tenant')}
              <div className={styles.hint}>{t('runs.overview.rating.tenantHint')}</div>
            </span>
            <Switch
              aria-label={t('runs.overview.rating.tenant')}
              value={!!run.rating?.tenant}
              disabled={!canEdit || patch.isPending}
              onChange={(e) =>
                patch.mutate({ rating: { ...run.rating, tenant: e.currentTarget.checked } })
              }
            />
          </div>
          <div className={styles.switchRow}>
            <span>
              {t('runs.overview.rating.global')}
              <div className={styles.hint}>{t('runs.overview.rating.globalHint')}</div>
            </span>
            <Switch
              aria-label={t('runs.overview.rating.global')}
              value={!!run.rating?.global}
              disabled={!canEdit || patch.isPending || run.status !== 'completed'}
              onChange={(e) =>
                patch.mutate({ rating: { ...run.rating, global: e.currentTarget.checked } })
              }
            />
          </div>
          {rankedTest && <RunRankPlaces slug={slug} test={rankedTest} runId={run.id} />}
        </Stack>
      )}
      <Divider spacing={0} />
      <Stack direction="column" gap={1}>
        <Text element="h3" variant="bodySmall" weight="medium" color="secondary">
          {t('common.fields.labels').toUpperCase()}
        </Text>
        <TagsEditor
          value={run.labels}
          disabled={!canEdit}
          placeholder={canEdit ? 'key=value' : undefined}
          onChange={(labels) => patch.mutate({ labels })}
        />
      </Stack>
      <Divider spacing={0} />
      <Stack direction="column" gap={0.5}>
        <Text element="h3" variant="bodySmall" weight="medium" color="secondary">
          {t('common.fields.notes').toUpperCase()}
        </Text>
        <NotesEditor
          value={run.notes}
          canEdit={canEdit}
          onSave={(notes) => patch.mutateAsync({ notes })}
        />
      </Stack>
    </div>
  )
}
