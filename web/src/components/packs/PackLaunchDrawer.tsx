import { isApiError } from '@api/errors'
import { keys } from '@api/queries/keys'
import { packRunMutations } from '@api/queries/pack-runs'
import { providerQueries } from '@api/queries/settings'
import type { Schemas } from '@api/types'
import { ErrorState } from '@app/ErrorState'
import { KeyValueList } from '@components/KeyValueList'
import { MachinesEditor } from '@components/machines/MachinesEditor'
import type { Values } from '@components/schema/engine'
import { SchemaForm } from '@components/schema/SchemaForm'
import { Alert, Button, Combobox, Drawer, Field, Input, Stack } from '@grafana/ui'
import { formSays, serverErrors } from '@helpers/form'
import { type Binding, machineShape } from '@helpers/machine'
import { testTexts } from '@helpers/pack-texts'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { packLaunchSchema, packLaunchValues, packRunInput } from './pack-launch'

export function PackLaunchDrawer({
  address,
  test,
  texts,
  onClose,
}: {
  address: { slug: string; owner: string; name: string; version: string }
  test: Schemas['PackTestManifest']
  texts: ReadonlyMap<string, string>
  onClose: () => void
}) {
  const { t } = useTranslation()
  const { slug } = address
  const navigate = useNavigate()
  const client = useQueryClient()
  const providers = useQuery(providerQueries.list(slug))
  const ready = (providers.data?.data ?? []).filter((provider) => provider.status === 'ready')
  const [profileId, setProfileId] = useState<string>()
  const profile = profileId ?? ready[0]?.id ?? ''
  const initial = useMemo(() => packLaunchValues(test.inputs), [test.inputs])
  const [values, setValues] = useState<Values>(initial)
  const [bind, setBind] = useState<Binding>({})
  const [runTimeout, setRunTimeout] = useState('')
  const [key, setKey] = useState(() => crypto.randomUUID())
  const schema = useMemo(
    () => packLaunchSchema(test.schema, testTexts(texts, test.key)),
    [test.schema, test.key, texts]
  )
  const body = packRunInput(address, test.key, profile, values, bind, runTimeout)
  const validate = useMutation({ mutationFn: () => packRunMutations.validate(slug, body) })
  const launch = useMutation({
    mutationFn: () => packRunMutations.launch(slug, body, key),
    onSuccess: ({ id }) => {
      void client.invalidateQueries({ queryKey: keys.t(slug) })
      void navigate({ to: '/t/$slug/runs/$id', params: { slug, id } })
    },
  })
  const reset = () => {
    validate.reset()
    launch.reset()
    setKey(crypto.randomUUID())
  }
  const busy = launch.isPending || validate.isPending
  const error = launch.error ?? validate.error
  // What the server says of the launch: a rule of the form in the package's
  // own words, a field's fault on that field.
  const words = isApiError(error) ? testTexts(texts, test.key) : undefined
  const said = error ? serverErrors(error, t('common.errors.generic'), words) : undefined

  return (
    <Drawer
      title={t('packs.launch.title')}
      subtitle={texts.get(`tests.${test.key}`) ?? test.key}
      size="md"
      onClose={onClose}
    >
      <Stack direction="column" gap={0}>
        <Field label={t('packs.launch.provider')} required>
          <Combobox
            value={profile || null}
            options={ready.map((provider) => ({ label: provider.name, value: provider.id }))}
            loading={providers.isPending}
            disabled={busy}
            onChange={(option) => {
              setProfileId(option?.value)
              reset()
            }}
          />
        </Field>
        {providers.isError ? (
          <ErrorState error={providers.error} onRetry={() => void providers.refetch()} compact />
        ) : null}
        {providers.isSuccess && !ready.length ? (
          <Alert severity="warning" title={t('packs.launch.noProfile')} />
        ) : null}
        {said?.rules.length ? <Alert severity="error" title={said.rules.join('. ')} /> : null}
        {schema ? (
          <SchemaForm
            schema={schema}
            value={values}
            defaults={initial}
            errors={said?.fields}
            readOnly={busy}
            onChange={(next) => {
              setValues(next)
              reset()
            }}
          />
        ) : (
          <Alert severity="error" title={t('packs.launch.badSchema')} />
        )}
        <Field label={t('machines.title')}>
          <MachinesEditor
            slug={slug}
            request={body}
            value={bind}
            disabled={busy}
            onChange={(next) => {
              setBind(next)
              reset()
            }}
          />
        </Field>
        <Field
          label={t('presets.form.runTimeout')}
          description={t('presets.form.runTimeoutHint')}
          htmlFor="run-timeout"
        >
          <Input
            id="run-timeout"
            width={16}
            value={runTimeout}
            placeholder="24h"
            disabled={busy}
            onChange={(e) => {
              setRunTimeout(e.currentTarget.value)
              reset()
            }}
          />
        </Field>
        {error && !formSays(said) ? <ErrorState error={error} texts={words} compact /> : null}
        {validate.data ? (
          <KeyValueList
            title={t('packs.launch.topology')}
            items={validate.data.topology.roles.map((role) => ({
              label: role.key,
              value: [role.count, machineShape(t, role)].filter(Boolean).join(' × '),
            }))}
          />
        ) : null}
        <Stack justifyContent="flex-end" gap={1}>
          <Button
            variant="secondary"
            disabled={busy || !profile || !schema}
            onClick={() => validate.mutate()}
          >
            {t('packs.launch.validate')}
          </Button>
          <Button disabled={busy || !profile || !schema} onClick={() => launch.mutate()}>
            {t('packs.launch.action')}
          </Button>
        </Stack>
      </Stack>
    </Drawer>
  )
}
