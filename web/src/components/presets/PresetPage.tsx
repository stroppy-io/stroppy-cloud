import { keys } from '@api/queries/keys'
import { type Preset, type PresetWrite, presetMutations, presetQueries } from '@api/queries/presets'
import { AppLink } from '@app/AppLink'
import { ErrorState } from '@app/ErrorState'
import { Page } from '@app/Page'
import { PageHeader } from '@app/PageHeader'
import { toast } from '@app/Toaster'
import { ServerErrorAlert } from '@components/ServerErrorAlert'
import { css } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import {
  Button,
  ConfirmModal,
  IconButton,
  LoadingPlaceholder,
  Stack,
  Text,
  ToolbarButton,
  Tooltip,
  useStyles2,
} from '@grafana/ui'
import { parseTestAddress } from '@helpers/test-address'
import { useTenant } from '@hooks/useTenant'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ClonePresetModal } from './ClonePresetModal'
import { PresetCheck } from './PresetCheck'
import { bodyOf, PresetFormFields, usePresetForm } from './PresetForm'
import { sameWrite } from './preset-model'

const getStyles = (theme: GrafanaTheme2) => ({
  body: css({
    display: 'grid',
    gridTemplateColumns: 'minmax(0, 3fr) minmax(280px, 2fr)',
    gap: theme.spacing(3),
    alignItems: 'start',
    [theme.breakpoints.down('lg')]: { gridTemplateColumns: 'minmax(0, 1fr)' },
  }),
  form: css({ display: 'flex', flexDirection: 'column', gap: theme.spacing(2), maxWidth: 760 }),
  aside: css({ display: 'flex', flexDirection: 'column', gap: theme.spacing(3) }),
})

// The stored preset as the body that would write it.
function storedWrite(preset: Preset): PresetWrite {
  const body: PresetWrite = { name: preset.name, test: preset.test, inputs: preset.inputs ?? {} }
  if (preset.description) body.description = preset.description
  if (preset.provider_profile_id) body.provider_profile_id = preset.provider_profile_id
  if (preset.bind && Object.keys(preset.bind).length > 0) body.bind = preset.bind
  return body
}

// One preset: what it is, which test, what the test is given and where it
// runs — and, once saved, what a launch would take and the runs it made.
export function PresetPage({ slug, id }: { slug: string; id: string }) {
  const { t } = useTranslation()
  const isNew = id === 'new'
  const stored = useQuery({ ...presetQueries.detail(slug, id), enabled: !isNew })

  if (!isNew && stored.isPending) {
    return (
      <Page width="wide">
        <LoadingPlaceholder text={t('common.misc.loading')} />
      </Page>
    )
  }
  if (stored.isError) {
    return (
      <Page width="wide">
        <ErrorState error={stored.error} onRetry={() => void stored.refetch()} />
      </Page>
    )
  }

  // The form is made once the stored preset is read: its values are the form's.
  return <PresetEditor key={stored.data?.id ?? 'new'} slug={slug} id={id} preset={stored.data} />
}

function PresetEditor({
  slug,
  id,
  preset,
}: {
  slug: string
  id: string
  preset: Preset | undefined
}) {
  const { t } = useTranslation()
  const styles = useStyles2(getStyles)
  const { can } = useTenant()
  const client = useQueryClient()
  const navigate = useNavigate()
  const writable = can('run')
  const [launchKey, setLaunchKey] = useState(() => crypto.randomUUID())
  const [dialog, setDialog] = useState<'delete' | 'clone'>()

  const save = useMutation({
    mutationFn: (body: PresetWrite) =>
      preset ? presetMutations.replace(slug, preset.id, body) : presetMutations.create(slug, body),
    onSuccess: async (saved) => {
      await client.invalidateQueries({ queryKey: keys.t(slug) })
      toast.success(t('presets.saved'))
      if (!preset) {
        void navigate({
          to: '/t/$slug/presets/$id',
          params: { slug, id: saved.id },
          replace: true,
        })
      }
    },
    onError: (e) => toast.error(e),
  })
  // The form is told about a failed save by its own submit, which shows the
  // error at the fields; the mutation is what it calls.
  const { form, source, inputs, clearInputs } = usePresetForm(slug, preset, async (body) => {
    await save.mutateAsync(body)
  })

  const launch = useMutation({
    mutationFn: () => presetMutations.run(slug, preset?.id ?? id, launchKey),
    onSuccess: async ({ id: run }) => {
      await client.invalidateQueries({ queryKey: keys.t(slug) })
      void navigate({ to: '/t/$slug/runs/$id', params: { slug, id: run } })
    },
    onError: (e) => {
      // A refused launch is over; the next try is a new launch. The test's words
      // say a refusal the package declared.
      setLaunchKey(crypto.randomUUID())
      toast.error(e, { texts: source.texts })
    },
  })
  const remove = useMutation({
    mutationFn: () => presetMutations.remove(slug, preset?.id ?? id),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: keys.t(slug) })
      void navigate({ to: '/t/$slug/presets', params: { slug } })
    },
    onError: (e) => toast.error(e),
  })

  const address = parseTestAddress(preset?.test ?? '')
  const title = preset?.name ?? t('presets.new')

  return (
    <Page width="wide">
      <PageHeader
        icon="bookmark"
        title={title}
        subtitle={
          address && (
            <AppLink
              to="/t/$slug/packs"
              params={{ slug }}
              search={{ q: `${address.owner}/${address.name}` }}
            >
              {preset?.test}
            </AppLink>
          )
        }
        actions={
          <Stack alignItems="center" gap={1}>
            {preset && writable && (
              <>
                <Tooltip content={t('presets.clone')}>
                  <IconButton
                    name="copy"
                    onClick={() => setDialog('clone')}
                    aria-label={t('presets.clone')}
                  />
                </Tooltip>
                <Tooltip content={t('common.actions.delete')}>
                  <IconButton
                    name="trash-alt"
                    onClick={() => setDialog('delete')}
                    aria-label={t('common.actions.delete')}
                  />
                </Tooltip>
              </>
            )}
            {writable && (
              <>
                <form.Subscribe selector={(s) => s.canSubmit}>
                  {(canSubmit) => (
                    <Button
                      variant="secondary"
                      icon="save"
                      disabled={!canSubmit || save.isPending}
                      onClick={() => void form.handleSubmit()}
                    >
                      {t('common.actions.save')}
                    </Button>
                  )}
                </form.Subscribe>
                {preset && (
                  <ToolbarButton variant="canvas" onClick={() => form.reset()}>
                    {t('presets.discard')}
                  </ToolbarButton>
                )}
                <form.Subscribe selector={(s) => s.values}>
                  {(values) => {
                    // The launch runs what is stored: a change is saved first.
                    const dirty = !sameWrite(bodyOf(values, source), preset && storedWrite(preset))
                    const run = (
                      <Button
                        icon="play"
                        disabled={!preset || dirty || launch.isPending}
                        onClick={() => launch.mutate()}
                      >
                        {t('presets.run')}
                      </Button>
                    )
                    return dirty && preset ? (
                      <Tooltip content={t('presets.saveFirst')}>{run}</Tooltip>
                    ) : (
                      run
                    )
                  }}
                </form.Subscribe>
              </>
            )}
          </Stack>
        }
      />
      <div className={styles.body}>
        <form
          className={styles.form}
          onSubmit={(e) => {
            e.preventDefault()
            void form.handleSubmit()
          }}
        >
          {!writable && <Text color="secondary">{t('presets.readOnly')}</Text>}
          <PresetFormFields
            slug={slug}
            form={form}
            inputs={inputs}
            onInputsChange={clearInputs}
            readOnly={!writable}
          />
          <form.Subscribe selector={(s) => s.errorMap.onServer}>
            {(serverError) => <ServerErrorAlert error={serverError} />}
          </form.Subscribe>
        </form>
        <aside className={styles.aside}>
          {preset && <PresetCheck slug={slug} id={preset.id} texts={source.texts} />}
          {preset && (
            <Stack direction="column" gap={1}>
              <Text weight="medium">{t('presets.runs')}</Text>
              <AppLink to="/t/$slug/runs" params={{ slug }} search={{ preset: preset.id }}>
                {t('presets.allRuns')}
              </AppLink>
            </Stack>
          )}
        </aside>
      </div>
      {dialog === 'delete' && preset && (
        <ConfirmModal
          isOpen
          title={t('presets.deleteTitle', { name: preset.name })}
          body={t('presets.deleteBody')}
          confirmText={t('common.actions.delete')}
          onConfirm={() => remove.mutate()}
          onDismiss={() => setDialog(undefined)}
        />
      )}
      {dialog === 'clone' && preset && (
        <ClonePresetModal
          slug={slug}
          preset={preset}
          onClose={() => setDialog(undefined)}
          onCloned={(copy) => {
            setDialog(undefined)
            void navigate({ to: '/t/$slug/presets/$id', params: { slug, id: copy.id } })
          }}
        />
      )}
    </Page>
  )
}
