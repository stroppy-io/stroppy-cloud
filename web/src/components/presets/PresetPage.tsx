import { keys } from '@api/queries/keys'
import { packRunMutations } from '@api/queries/pack-runs'
import { type Preset, type PresetWrite, presetMutations, presetQueries } from '@api/queries/presets'
import { exampleQueries } from '@api/queries/results'
import type { Example } from '@api/types'
import { AppLink } from '@app/AppLink'
import { ErrorState } from '@app/ErrorState'
import { Page, PageFill } from '@app/Page'
import { PageHeader } from '@app/PageHeader'
import { toast } from '@app/Toaster'
import { ServerErrorAlert } from '@components/ServerErrorAlert'
import { css } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import {
  Button,
  ConfirmModal,
  Dropdown,
  IconButton,
  LoadingPlaceholder,
  Menu,
  Stack,
  Text,
  ToolbarButton,
  useStyles2,
} from '@grafana/ui'
import { parseTestAddress } from '@helpers/test-address'
import { useTenant } from '@hooks/useTenant'
import { useStore } from '@tanstack/react-form'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ClonePresetModal } from './ClonePresetModal'
import { PresetCheck } from './PresetCheck'
import { bodyOf, formValuesOf, PresetFormFields, usePresetForm } from './PresetForm'
import { canonical, sameWrite, validationInput } from './preset-model'

const getStyles = (theme: GrafanaTheme2) => ({
  body: css({
    display: 'grid',
    gridTemplateColumns: 'minmax(0, 3fr) minmax(280px, 2fr)',
    gap: theme.spacing(3),
    alignItems: 'start',
    [theme.breakpoints.down('lg')]: { gridTemplateColumns: 'minmax(0, 1fr)' },
  }),
  form: css({ display: 'flex', flexDirection: 'column', minWidth: 0 }),
  aside: css({
    display: 'flex',
    flexDirection: 'column',
    gap: theme.spacing(2),
    background: theme.colors.background.secondary,
    padding: theme.spacing(2),
    borderRadius: theme.shape.radius.default,
    minWidth: 0,
    position: 'sticky',
    top: 0,
    alignSelf: 'start',
    '&:has(details[open])': { position: 'static' },
    '& summary': { cursor: 'pointer' },
  }),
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
export function PresetPage({
  slug,
  id,
  example,
  test,
}: {
  slug: string
  id: string
  example?: Example['id']
  // The address of the test a new preset starts from.
  test?: string
}) {
  const { t } = useTranslation()
  const isNew = id === 'new'
  const stored = useQuery({ ...presetQueries.detail(slug, id), enabled: !isNew })

  const examples = useQuery({ ...exampleQueries.list(), enabled: isNew && !!example })
  const seed = isNew ? examples.data?.data.find((item) => item.id === example) : undefined
  if (isNew && example && examples.isError)
    return <ErrorState error={examples.error} onRetry={() => void examples.refetch()} />
  if (isNew && example && examples.isSuccess && !seed)
    return <Text>{t('examples.empty.none')}</Text>
  if ((isNew && example && examples.isPending) || (!isNew && stored.isPending)) {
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
  return (
    <PresetEditor
      key={stored.data?.id ?? seed?.id ?? test ?? 'new'}
      slug={slug}
      id={id}
      preset={stored.data}
      initial={
        seed
          ? { name: t(`examples.items.${seed.id}.title`), test: seed.test, inputs: seed.inputs }
          : isNew && test
            ? { name: '', test, inputs: {} }
            : undefined
      }
    />
  )
}

function PresetEditor({
  slug,
  id,
  preset,
  initial,
}: {
  initial?: PresetWrite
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
  const { form, source, inputs, clearInputs } = usePresetForm(
    slug,
    preset ?? initial,
    async (body) => {
      await save.mutateAsync(body)
    }
  )

  const values = useStore(form.baseStore, (state) => state.values)
  const draft = bodyOf(values, source)
  const saved = preset && storedWrite(preset)
  // Until the test it names is read, a stored preset has no body to compare:
  // it is not "changed" while its form loads.
  const settling = !!preset && source.loading
  const dirty = !settling && !sameWrite(draft, saved)
  const input = validationInput(draft)
  const revision = canonical(input)
  const changed = !settling && revision !== canonical(validationInput(saved))
  const attempt = useRef<{ revision: string; key: string }>(undefined)
  const once = useMutation({
    mutationFn: (body: NonNullable<typeof input>) => {
      if (attempt.current?.revision !== revision)
        attempt.current = { revision, key: crypto.randomUUID() }
      return packRunMutations.launch(slug, body, attempt.current.key)
    },
    onSuccess: ({ id: run }) => {
      void client.invalidateQueries({ queryKey: keys.t(slug) })
      void navigate({ to: '/t/$slug/runs/$id', params: { slug, id: run } })
    },
    onError: (e) => toast.error(e, { texts: source.texts }),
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

  const address = parseTestAddress(draft?.test ?? '')
  const title = preset?.name ?? (initial?.name || t('presets.new'))
  const busy = save.isPending || launch.isPending || once.isPending

  return (
    <Page width="wide" fill>
      <PageHeader
        icon="bookmark"
        title={title}
        subtitle={
          address &&
          source.release && (
            <AppLink
              to="/t/$slug/tests/$owner/$name"
              params={{ slug, owner: address.owner, name: address.name }}
              search={{ version: source.release.version }}
            >
              {draft?.test}
            </AppLink>
          )
        }
        actions={
          <Stack alignItems="center" gap={1}>
            {preset && (
              <AppLink to="/t/$slug/runs" params={{ slug }} search={{ preset: preset.id }}>
                {t('presets.runs')}
              </AppLink>
            )}
            {writable && preset && (
              <Dropdown
                overlay={
                  <Menu>
                    <Menu.Item
                      icon="copy"
                      label={t('presets.clone')}
                      onClick={() => setDialog('clone')}
                    />
                    <Menu.Item
                      icon="clock-nine"
                      label={t('schedules.new')}
                      disabled={dirty}
                      onClick={() =>
                        void navigate({
                          to: '/t/$slug/schedules/new',
                          params: { slug },
                          search: { kind: 'preset', target: preset.id },
                        })
                      }
                    />
                    <Menu.Divider />
                    <Menu.Item
                      icon="trash-alt"
                      destructive
                      label={t('common.actions.delete')}
                      onClick={() => setDialog('delete')}
                    />
                  </Menu>
                }
              >
                <IconButton name="ellipsis-v" aria-label={t('common.actions.more')} />
              </Dropdown>
            )}
            {writable && (
              <>
                {dirty && preset && (
                  <ToolbarButton
                    variant="canvas"
                    disabled={busy}
                    onClick={() => {
                      form.reset(formValuesOf(preset))
                      clearInputs()
                    }}
                  >
                    {t('presets.discard')}
                  </ToolbarButton>
                )}
                {dirty && input?.provider_profile_id && (
                  <Button
                    icon="play"
                    variant={initial ? 'primary' : 'secondary'}
                    disabled={busy || !!source.error || !source.test}
                    onClick={() => once.mutate(input)}
                  >
                    {t('presets.once')}
                  </Button>
                )}
                {dirty ? (
                  <Button
                    variant={initial && input?.provider_profile_id ? 'secondary' : 'primary'}
                    icon="save"
                    disabled={busy}
                    onClick={() => void form.handleSubmit()}
                  >
                    {t(preset ? 'common.actions.save' : 'presets.saveAs')}
                  </Button>
                ) : (
                  <Button icon="play" disabled={busy} onClick={() => launch.mutate()}>
                    {t('presets.run')}
                  </Button>
                )}
              </>
            )}
          </Stack>
        }
      />
      <PageFill scroll>
        <div className={styles.body}>
          <form
            className={styles.form}
            onSubmit={(e) => {
              e.preventDefault()
              if (writable && dirty && !busy) void form.handleSubmit()
            }}
          >
            {!writable && <Text color="secondary">{t('presets.readOnly')}</Text>}
            <PresetFormFields
              slug={slug}
              form={form}
              inputs={inputs}
              onInputsChange={clearInputs}
              stored={!!preset}
              readOnly={!writable || busy}
            />
            <form.Subscribe selector={(s) => s.errorMap.onServer}>
              {(serverError) => <ServerErrorAlert error={serverError} />}
            </form.Subscribe>
          </form>
          <aside className={styles.aside}>
            {settling ? (
              <LoadingPlaceholder text={t('common.misc.loading')} />
            ) : (
              <>
                {changed && <Text weight="medium">{t('presets.check.draft')}</Text>}
                {input && (!changed || input.provider_profile_id) ? (
                  <PresetCheck
                    key={revision}
                    slug={slug}
                    id={preset?.id ?? ''}
                    draft={changed ? input : undefined}
                    texts={source.texts}
                  />
                ) : (
                  <Text color="secondary">
                    {t(input ? 'presets.form.profileRequired' : 'presets.form.testRequired')}
                  </Text>
                )}
              </>
            )}
          </aside>
        </div>
      </PageFill>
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
