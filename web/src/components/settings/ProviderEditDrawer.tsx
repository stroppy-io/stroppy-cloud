import { catalogQueries } from '@api/queries/catalog'
import { settingsMutations } from '@api/queries/settings'
import type { ProviderProfile } from '@api/types'
import { toast } from '@app/Toaster'
import { FormActions } from '@components/FormActions'
import { FormSection } from '@components/FormSection'
import { ContentSkeleton } from '@components/Skeleton'
import { asValues, defaults, parseSchema, type Values } from '@components/schema/engine'
import { SchemaForm } from '@components/schema/SchemaForm'
import { Checkbox, Drawer, Field, Input } from '@grafana/ui'
import { serverErrors } from '@helpers/form'
import { useSchemaValidate } from '@hooks/useSchemaValidate'
import { useTenant } from '@hooks/useTenant'
import { useMutation, useQuery } from '@tanstack/react-query'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { credentialWidgets } from './credentialWidgets'

export function ProviderEditDrawer({
  provider,
  onClose,
  onSaved,
}: {
  provider: ProviderProfile
  onClose: () => void
  onSaved: () => Promise<void>
}) {
  const { t } = useTranslation()
  const { slug } = useTenant()
  const catalog = useQuery(catalogQueries.providers())
  const cp = catalog.data?.data.find((p) => p.kind === provider.kind)
  const settingsSchema = useQuery({
    ...catalogQueries.schema(cp?.settings_schema ?? ''),
    enabled: !!cp?.settings_schema,
  })
  const credentialsSchema = useQuery({
    ...catalogQueries.schema(cp?.credentials_schema ?? ''),
    enabled: !!cp?.credentials_schema,
  })
  const sSchema = useMemo(() => parseSchema(settingsSchema.data), [settingsSchema.data])
  const cSchema = useMemo(() => parseSchema(credentialsSchema.data), [credentialsSchema.data])
  // What the profile holds now: the form counts changes from it.
  const saved = useMemo(() => asValues(provider.settings), [provider.settings])
  const [name, setName] = useState(provider.name)
  const [nameError, setNameError] = useState<string>()
  const [settings, setSettings] = useState<Values>(saved)
  const [replaceCreds, setReplaceCreds] = useState(false)
  const [credentials, setCredentials] = useState<Values>()
  const [formError, setFormError] = useState<string>()
  const credentialsValue = useMemo(
    () => credentials ?? (cSchema ? defaults(cSchema.fields) : undefined),
    [credentials, cSchema]
  )
  const sValidation = useSchemaValidate(cp?.settings_schema, sSchema, settings)
  const cValidation = useSchemaValidate(
    cp?.credentials_schema,
    cSchema,
    credentialsValue,
    replaceCreds
  )

  const save = useMutation({
    mutationFn: () =>
      settingsMutations.patchProvider(slug, provider.id, {
        name: name.trim(),
        settings,
        ...(replaceCreds ? { credentials: credentialsValue ?? {} } : {}),
      }),
    onSuccess: async () => {
      toast.success(
        replaceCreds ? t('settings.providers.savedReverify') : t('settings.providers.saved')
      )
      await onSaved()
    },
    onError: (e) => {
      const s = serverErrors(e, t('common.errors.generic'))
      setNameError(s.fields.name)
      setFormError(s.form)
    },
  })
  const blocked =
    sValidation.hasErrors || (replaceCreds && cValidation.hasErrors) || name.trim().length < 2
  // The save is never greyed out for a mistake: it names the mistake instead.
  const submit = () => {
    if (name.trim().length < 2) setNameError(t('common.validation.min', { min: 2 }))
    if (!blocked) save.mutate()
  }

  return (
    <Drawer
      title={t('settings.providers.editTitle', { name: provider.name })}
      subtitle={cp?.title ?? provider.kind}
      size="md"
      onClose={onClose}
    >
      <form
        onSubmit={(e) => {
          e.preventDefault()
          submit()
        }}
      >
        <FormSection title={t('settings.providers.name')}>
          <Field htmlFor="provider-name" invalid={!!nameError} error={nameError}>
            <Input
              id="provider-name"
              aria-label={t('settings.providers.name')}
              value={name}
              onChange={(e) => {
                setName(e.currentTarget.value)
                setNameError(undefined)
              }}
            />
          </Field>
        </FormSection>
        <FormSection title={t('settings.providers.step.settings')}>
          {settingsSchema.isPending && <ContentSkeleton />}
          {sSchema && (
            <SchemaForm
              schema={sSchema}
              value={settings}
              defaults={saved}
              errors={sValidation.errors}
              onChange={setSettings}
            />
          )}
        </FormSection>
        <FormSection title={t('settings.providers.replaceCredentials')}>
          <Checkbox
            label={t('settings.providers.replaceCredentialsSwitch')}
            description={t('settings.providers.replaceCredentialsHint')}
            value={replaceCreds}
            onChange={(e) => setReplaceCreds(e.currentTarget.checked)}
          />
          {replaceCreds && cSchema && credentialsValue && (
            <SchemaForm
              schema={cSchema}
              value={credentialsValue}
              errors={cValidation.errors}
              onChange={setCredentials}
              widgets={credentialWidgets}
            />
          )}
        </FormSection>
        <FormActions
          end
          label={t('common.actions.save')}
          pending={save.isPending}
          error={formError}
          onCancel={onClose}
        />
      </form>
    </Drawer>
  )
}
