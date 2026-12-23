import { keys } from '@api/queries/keys'
import { type Preset, presetQueries } from '@api/queries/presets'
import { type Stand, standMutations } from '@api/queries/stands'
import { toast } from '@app/Toaster'
import { Combobox } from '@components/Combobox'
import { FormActions } from '@components/FormActions'
import { TagsEditor } from '@components/TagsEditor'
import { css } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import {
  Box,
  Button,
  Checkbox,
  Field,
  Input,
  Modal,
  Stack,
  Switch,
  Text,
  useStyles2,
} from '@grafana/ui'
import { applyServerErrors, firstError, REWARD_EARLY } from '@helpers/form'
import { useForm } from '@tanstack/react-form'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'

// The name of a stand is Graphene's stand id: lowercase Latin letters,
// digits and hyphens, never starting or ending with a hyphen.
export const STAND_NAME = /^[a-z0-9](?:[a-z0-9-]{0,62}[a-z0-9])?$/

// A stand made by hand: an empty named stand that machines join over ssh.
// The name cannot change later.
export function StandFormModal({
  slug,
  stand,
  onClose,
}: {
  slug: string
  stand?: Stand
  onClose: () => void
}) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const schema = z.object({
    name: z.string().trim().regex(STAND_NAME, t('stands.form.nameInvalid')),
    labels: z.record(z.string(), z.string()),
  })
  const save = useMutation({
    mutationFn: (value: { name: string; labels: Record<string, string> }) =>
      stand
        ? standMutations.patch(slug, stand.id, { labels: value.labels })
        : standMutations.create(slug, value),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: keys.t(slug) })
      toast.success(t('stands.form.saved'))
      onClose()
    },
    onError: (e) => toast.error(e),
  })
  const form = useForm({
    defaultValues: {
      name: stand?.name ?? '',
      labels: stand?.labels ?? {},
    },
    validators: { onDynamic: schema },
    ...REWARD_EARLY,
    onSubmit: async ({ value, formApi }) => {
      try {
        await save.mutateAsync(value)
      } catch (e) {
        applyServerErrors(formApi, e, t('common.errors.generic'))
      }
    },
  })

  return (
    <Modal
      title={stand ? t('stands.form.editTitle') : t('stands.form.newTitle')}
      isOpen
      onDismiss={onClose}
    >
      <form
        onSubmit={(e) => {
          e.preventDefault()
          void form.handleSubmit()
        }}
      >
        <Stack direction="column" gap={0}>
          <form.Field name="name">
            {(field) => (
              <Field
                label={t('stands.form.name')}
                description={t('stands.form.nameHint')}
                htmlFor={field.name}
                required
                disabled={!!stand}
                invalid={!!firstError(field.state.meta)}
                error={firstError(field.state.meta)}
              >
                <Input
                  id={field.name}
                  value={field.state.value}
                  onBlur={field.handleBlur}
                  readOnly={!!stand}
                  autoFocus={!stand}
                  onChange={(e) => field.handleChange(e.currentTarget.value)}
                />
              </Field>
            )}
          </form.Field>
          <form.Field name="labels">
            {(field) => (
              <Field label={t('stands.form.labels')} htmlFor={field.name}>
                <TagsEditor
                  value={field.state.value}
                  onChange={(next) => field.handleChange(next)}
                />
              </Field>
            )}
          </form.Field>
          <Modal.ButtonRow>
            <Button variant="secondary" fill="outline" onClick={onClose}>
              {t('common.actions.cancel')}
            </Button>
            <Button
              type="submit"
              icon={save.isPending ? 'spinner' : 'save'}
              disabled={save.isPending}
            >
              {t('common.actions.save')}
            </Button>
          </Modal.ButtonRow>
        </Stack>
      </form>
    </Modal>
  )
}

// A machine taken over ssh: the agent is installed on it in the background.
const getSshStyles = (theme: GrafanaTheme2) => ({
  gap: css({ height: theme.spacing(2) }),
  // Where to reach the machine reads as one line: address, then who logs in.
  pair: css({
    display: 'grid',
    gridTemplateColumns: '2fr 1fr',
    gap: theme.spacing(2),
  }),
  // The choice belongs to the host key field above it.
  trust: css({ marginTop: theme.spacing(-1), marginBottom: theme.spacing(2) }),
})

export function AddMachinesModal({
  slug,
  stand,
  onClose,
}: {
  slug: string
  stand: Stand
  onClose: () => void
}) {
  const { t } = useTranslation()
  const styles = useStyles2(getSshStyles)
  const client = useQueryClient()
  const navigate = useNavigate()
  const schema = z.object({
    name: z.string().trim().regex(STAND_NAME, t('stands.form.nameInvalid')),
    address: z
      .string()
      .trim()
      .regex(/^[^\s:]+:\d+$/, t('stands.ssh.addressInvalid')),
    user: z.string().trim().min(1, t('stands.ssh.userRequired')),
    key_secret: z.string().trim().min(1, t('stands.ssh.keyRequired')),
    host_key: z.string(),
    trust_first_host_key: z.boolean(),
    // The server's rule (spec.ValidMountPoint) decides the path; the client
    // only checks the shape so a typo is caught while typing.
    data_dir: z
      .string()
      .trim()
      .regex(/^$|^\/[A-Za-z0-9._/-]+$/, t('stands.ssh.dataDirInvalid')),
  })
  const enroll = useMutation({
    mutationFn: (value: z.infer<typeof schema>) =>
      standMutations.addMachines(slug, stand.id, {
        machines: [
          {
            name: value.name,
            address: value.address,
            user: value.user,
            key_secret: value.key_secret,
            ...(value.host_key.trim() ? { host_key: value.host_key.trim() } : {}),
            ...(value.trust_first_host_key ? { trust_first_host_key: true } : {}),
            ...(value.data_dir.trim() ? { data_dir: value.data_dir.trim() } : {}),
          },
        ],
      }),
    onSuccess: async ({ run_id }) => {
      await client.invalidateQueries({ queryKey: keys.t(slug) })
      void navigate({ to: '/t/$slug/runs/$id', params: { slug, id: run_id } })
    },
    onError: (e) => toast.error(e),
  })
  const form = useForm({
    defaultValues: {
      name: '',
      address: '',
      user: '',
      key_secret: '',
      host_key: '',
      trust_first_host_key: false,
      data_dir: '',
    },
    validators: { onDynamic: schema },
    ...REWARD_EARLY,
    onSubmit: async ({ value, formApi }) => {
      try {
        await enroll.mutateAsync(value)
      } catch (e) {
        applyServerErrors(formApi, e, t('common.errors.generic'))
      }
    },
  })

  return (
    <Modal title={t('stands.ssh.title')} isOpen onDismiss={onClose}>
      <form
        onSubmit={(e) => {
          e.preventDefault()
          void form.handleSubmit()
        }}
      >
        <Text color="secondary">{t('stands.ssh.hint')}</Text>
        <div className={styles.gap} />
        <form.Field name="name">
          {(field) => (
            <Field
              label={t('stands.ssh.machineName')}
              htmlFor={field.name}
              required
              invalid={!!firstError(field.state.meta)}
              error={firstError(field.state.meta)}
            >
              <Input
                id={field.name}
                value={field.state.value}
                onBlur={field.handleBlur}
                autoFocus
                onChange={(e) => field.handleChange(e.currentTarget.value)}
              />
            </Field>
          )}
        </form.Field>
        <div className={styles.pair}>
          <form.Field name="address">
            {(field) => (
              <Field
                label={t('stands.ssh.address')}
                htmlFor={field.name}
                required
                invalid={!!firstError(field.state.meta)}
                error={firstError(field.state.meta)}
              >
                <Input
                  id={field.name}
                  value={field.state.value}
                  onBlur={field.handleBlur}
                  placeholder="10.0.0.5:22"
                  onChange={(e) => field.handleChange(e.currentTarget.value)}
                />
              </Field>
            )}
          </form.Field>
          <form.Field name="user">
            {(field) => (
              <Field
                label={t('stands.ssh.user')}
                htmlFor={field.name}
                required
                invalid={!!firstError(field.state.meta)}
                error={firstError(field.state.meta)}
              >
                <Input
                  id={field.name}
                  value={field.state.value}
                  onBlur={field.handleBlur}
                  onChange={(e) => field.handleChange(e.currentTarget.value)}
                />
              </Field>
            )}
          </form.Field>
        </div>
        <form.Field name="key_secret">
          {(field) => (
            <Field
              label={t('stands.ssh.keySecret')}
              description={t('stands.ssh.keySecretHint')}
              htmlFor={field.name}
              required
              invalid={!!firstError(field.state.meta)}
              error={firstError(field.state.meta)}
            >
              <Input
                id={field.name}
                value={field.state.value}
                onBlur={field.handleBlur}
                onChange={(e) => field.handleChange(e.currentTarget.value)}
              />
            </Field>
          )}
        </form.Field>
        <form.Field name="host_key">
          {(field) => (
            <Field
              label={t('stands.ssh.hostKey')}
              description={t('stands.ssh.hostKeyHint')}
              htmlFor={field.name}
            >
              <Input
                id={field.name}
                value={field.state.value}
                onBlur={field.handleBlur}
                onChange={(e) => field.handleChange(e.currentTarget.value)}
              />
            </Field>
          )}
        </form.Field>
        <form.Field name="trust_first_host_key">
          {(field) => (
            <Checkbox
              className={styles.trust}
              label={t('stands.ssh.trustFirst')}
              description={t('stands.ssh.trustFirstHint')}
              value={field.state.value}
              onChange={(e) => field.handleChange(e.currentTarget.checked)}
            />
          )}
        </form.Field>
        <form.Field name="data_dir">
          {(field) => (
            <Field
              label={t('stands.ssh.dataDir')}
              description={t('stands.ssh.dataDirHint')}
              htmlFor={field.name}
              invalid={!!firstError(field.state.meta)}
              error={firstError(field.state.meta)}
            >
              <Input
                id={field.name}
                value={field.state.value}
                onBlur={field.handleBlur}
                placeholder="/srv/stroppy"
                onChange={(e) => field.handleChange(e.currentTarget.value)}
              />
            </Field>
          )}
        </form.Field>
        <form.Subscribe selector={(s) => [s.isSubmitting, s.errorMap.onServer] as const}>
          {([pending, error]) => (
            <FormActions
              label={t('stands.ssh.add')}
              icon="plus"
              pending={pending}
              error={error}
              end
              onCancel={onClose}
            />
          )}
        </form.Subscribe>
      </form>
    </Modal>
  )
}

// «Развернуть стенд»: a preset's stand is deployed onto the stand without
// running the test; the services stay for later runs.
export function DeployModal({
  slug,
  stand,
  onClose,
}: {
  slug: string
  stand: Stand
  onClose: () => void
}) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const navigate = useNavigate()
  const presets = useQuery(presetQueries.list(slug, undefined))
  const [presetId, setPresetId] = useState<string>()
  const preset: Preset | undefined = (presets.data?.items ?? []).find(
    (item) => item.id === presetId
  )
  const described = useQuery({ ...presetQueries.describe(slug, presetId ?? ''), enabled: !!preset })
  const deploy = useMutation({
    // The test is the one the preset names now, with its major and version.
    mutationFn: (test: string) =>
      standMutations.deploy(slug, stand.id, {
        test,
        inputs: preset?.inputs ?? {},
        profile_id: preset?.provider_profile_id,
      }),
    onSuccess: async ({ run_id }) => {
      await client.invalidateQueries({ queryKey: keys.t(slug) })
      void navigate({ to: '/t/$slug/runs/$id', params: { slug, id: run_id } })
    },
    onError: (e) => toast.error(e),
  })

  return (
    <Modal title={t('stands.deploy.title')} isOpen onDismiss={onClose}>
      <Stack direction="column" gap={0}>
        <Box marginBottom={2}>
          <Text color="secondary">{t('stands.deploy.hint')}</Text>
        </Box>
        <Field label={t('stands.deploy.preset')} required>
          <Combobox
            value={presetId ?? null}
            isClearable
            options={(presets.data?.items ?? []).map((item) => ({
              value: item.id,
              label: item.name,
              description: item.test,
            }))}
            loading={presets.isPending}
            noOptionsMessage={t('stands.deploy.noPresets')}
            onChange={(option) => setPresetId(option?.value)}
          />
        </Field>
        {described.data && (
          <Field label={t('stands.deploy.test')} disabled>
            <Input value={described.data.test} readOnly />
          </Field>
        )}
        {preset && !preset.provider_profile_id && (
          <Text color="warning">{t('stands.deploy.noProfile')}</Text>
        )}
        <Modal.ButtonRow>
          <Button variant="secondary" fill="outline" onClick={onClose}>
            {t('common.actions.cancel')}
          </Button>
          <Button
            icon={deploy.isPending ? 'spinner' : 'play'}
            disabled={!described.data || deploy.isPending}
            onClick={() => described.data && deploy.mutate(described.data.test)}
          >
            {t('stands.deploy.action')}
          </Button>
        </Modal.ButtonRow>
      </Stack>
    </Modal>
  )
}

// The lease goes back; the dirt may go with it.
export function ReleaseModal({
  slug,
  stand,
  onClose,
}: {
  slug: string
  stand: Stand
  onClose: () => void
}) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const [forget, setForget] = useState(false)
  const release = useMutation({
    mutationFn: () => standMutations.release(slug, stand.id, forget),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: keys.t(slug) })
      toast.success(t('stands.released'))
      onClose()
    },
    onError: (e) => toast.error(e),
  })
  return (
    <Modal title={t('stands.release.title')} isOpen onDismiss={onClose}>
      <Stack direction="column" gap={0}>
        <Box marginBottom={2}>
          <Text>{t('stands.release.body')}</Text>
        </Box>
        <Field
          label={t('stands.release.forget')}
          description={t('stands.release.forgetHint')}
          htmlFor="release-forget"
        >
          <Switch
            id="release-forget"
            value={forget}
            onChange={(e) => setForget(e.currentTarget.checked)}
          />
        </Field>
        <Modal.ButtonRow>
          <Button variant="secondary" fill="outline" onClick={onClose}>
            {t('common.actions.cancel')}
          </Button>
          <Button
            icon={release.isPending ? 'spinner' : 'check'}
            disabled={release.isPending}
            onClick={() => release.mutate()}
          >
            {t('stands.release.action')}
          </Button>
        </Modal.ButtonRow>
      </Stack>
    </Modal>
  )
}
