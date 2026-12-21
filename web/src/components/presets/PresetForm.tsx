import type { PresetWrite } from '@api/queries/presets'
import { providerQueries } from '@api/queries/settings'
import { ErrorState } from '@app/ErrorState'
import { FormSection } from '@components/FormSection'
import { MachinesEditor } from '@components/machines/MachinesEditor'
import { packLaunchSchema, packLaunchValues } from '@components/packs/pack-launch'
import { asValues, type Values } from '@components/schema/engine'
import { SchemaForm } from '@components/schema/SchemaForm'
import { Alert, Combobox, Field, Input, LoadingPlaceholder, Text, TextArea } from '@grafana/ui'
import { applyServerErrors, firstError, REWARD_EARLY, type ServerErrors } from '@helpers/form'
import { parseTestAddress, type TestAddress, testAddress } from '@helpers/test-address'
import { useForm, useStore } from '@tanstack/react-form'
import { useQuery } from '@tanstack/react-query'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'
import { BindingEditor } from './BindingEditor'
import type { Binding } from './preset-model'
import { TestPicker } from './TestPicker'
import { type TestSource, useTestSource } from './useTestSource'

// What the form holds: a preset's body with the test open into its three
// choices (package, line, key).
export interface PresetFormValues {
  name: string
  description: string
  address: TestAddress | undefined
  inputs: Values
  profile: string
  bind: Binding
  // The run's bound as a Go duration ("36h"); empty: the installation's.
  runTimeout: string
}

// The contract's pattern of a run bound (PresetWrite.run_timeout).
const RUN_TIMEOUT = /^([0-9]+(\.[0-9]+)?(h|m|s))+$/

export const emptyFormValues: PresetFormValues = {
  name: '',
  description: '',
  address: undefined,
  inputs: {},
  profile: '',
  bind: {},
  runTimeout: '',
}

export function formValuesOf(preset: PresetWrite): PresetFormValues {
  return {
    name: preset.name,
    description: preset.description ?? '',
    address: parseTestAddress(preset.test),
    inputs: asValues(preset.inputs),
    profile: preset.provider_profile_id ?? '',
    bind: preset.bind ?? {},
    runTimeout: preset.run_timeout ?? '',
  }
}

// `source.address` names the test the form would run — the chosen key, or
// the release's first one; nothing until a release is read.
export function bodyOf(values: PresetFormValues, source: TestSource): PresetWrite | undefined {
  if (!source.address) return undefined
  const body: PresetWrite = {
    name: values.name.trim(),
    test: testAddress(source.address),
    inputs: values.inputs,
  }
  if (values.description.trim()) body.description = values.description.trim()
  if (values.profile) body.provider_profile_id = values.profile
  if (Object.keys(values.bind).length > 0) body.bind = values.bind
  if (values.runTimeout.trim()) body.run_timeout = values.runTimeout.trim()
  return body
}

// The form of one preset and the test it names. `saved` is the stored
// preset being edited, if any.
export function usePresetForm(
  slug: string,
  saved: PresetWrite | undefined,
  onSave: (body: PresetWrite) => Promise<void>
) {
  const { t } = useTranslation()
  // What the server said of the test's inputs at the last save that failed,
  // and the test it said it of: a rule of a field in the package's own words,
  // by the field's path. Another test has other inputs.
  const [inputs, setInputs] = useState<{ test: TestAddress | undefined; errors: ServerErrors }>()
  const schema = useMemo(
    () =>
      z.object({
        name: z
          .string()
          .trim()
          .min(1, t('presets.form.nameRequired'))
          .max(128, t('common.validation.max', { max: 128 })),
        description: z.string().max(2048, t('common.validation.max', { max: 2048 })),
        inputs: z.record(z.string(), z.json()),
        profile: z.string().min(1, t('presets.form.profileRequired')),
        bind: z.custom<Binding>(() => true),
        // PresetWrite.run_timeout: a Go duration such as 36h or 90m.
        runTimeout: z
          .string()
          .trim()
          .regex(RUN_TIMEOUT, t('presets.form.runTimeoutInvalid'))
          .or(z.literal('')),
      }),
    [t]
  )

  const form = useForm({
    defaultValues: saved ? formValuesOf(saved) : emptyFormValues,
    // A function, not the schema itself: through a standard schema the form
    // would infer its types from the whole zod tree.
    validators: {
      onDynamic: ({ value }) => {
        const parsed = schema.safeParse(value)
        return parsed.success
          ? undefined
          : parsed.error.issues.map((issue) => ({
              message: issue.message,
              path: issue.path.join('.'),
            }))
      },
    },
    ...REWARD_EARLY,
    onSubmit: async ({ value, formApi }) => {
      // `source` is the test the form names at the submit.
      const body = bodyOf(value, source)
      if (!body) {
        applyServerErrors(formApi, new Error(t('presets.form.testRequired')), '')

        return
      }

      try {
        await onSave(body)
      } catch (e) {
        // `source` is read when the submit runs, after this render bound it.
        setInputs({
          test: source.address,
          errors: applyServerErrors(formApi, e, t('common.errors.generic'), source.texts),
        })
      }
    },
  })
  // The form's own subscription: a change of a field re-renders the field,
  // not whoever holds the form.
  const address = useStore(form.baseStore, (state) => state.values.address)
  const source = useTestSource(slug, address)

  return { form, source, inputs, clearInputs: () => setInputs(undefined) }
}

export type PresetForm = ReturnType<typeof usePresetForm>['form']

// The fields of a preset, in the order a person fills them: what it is,
// which test, what the test is given, where it runs.
export function PresetFormFields({
  slug,
  form,
  inputs,
  onInputsChange,
  readOnly,
  stored,
}: {
  slug: string
  form: PresetForm
  // The server's faults of the test's inputs at the last failed save, and
  // the test they were said of.
  inputs: { test: TestAddress | undefined; errors: ServerErrors } | undefined
  // Called when they no longer apply: an input or the test changed.
  onInputsChange: () => void
  readOnly: boolean
  stored: boolean
}) {
  const { t } = useTranslation()
  const providers = useQuery(providerQueries.list(slug))
  const ready = (providers.data?.data ?? []).filter((provider) => provider.status === 'ready')
  const address = useStore(form.baseStore, (state) => state.values.address)
  const source = useTestSource(slug, address)
  const schema = source.test ? packLaunchSchema(source.test.schema, source.texts) : undefined
  const initial = useMemo(() => packLaunchValues(source.test?.inputs ?? []), [source.test])
  // What the server said of another test's inputs says nothing of these.
  const said = inputs && inputs.test === address ? inputs.errors : undefined

  const profile = useStore(form.baseStore, (state) => state.values.profile)
  const name = useStore(form.baseStore, (state) => state.values.name)
  const bound = useStore(
    form.baseStore,
    (state) => Object.keys(state.values.bind.stands ?? {}).length
  )
  const testTitle = source.address
    ? (source.texts.get(`tests.${source.address.key}`) ?? source.address.key)
    : address
      ? testAddress(address)
      : t('presets.form.testRequired')
  const where = [
    ready.find((provider) => provider.id === profile)?.name,
    bound > 0 ? t('presets.form.boundStands', { count: bound }) : undefined,
  ]
    .filter(Boolean)
    .join(' · ')

  return (
    <>
      <FormSection title={t('presets.form.test')} value={testTitle} folded={stored}>
        <form.Field name="address">
          {(field) => (
            <Field invalid={!!firstError(field.state.meta)} error={firstError(field.state.meta)}>
              <TestPicker
                slug={slug}
                value={field.state.value}
                disabled={readOnly}
                onChange={(next) => {
                  // Another test takes other inputs.
                  field.handleChange(next)
                  form.setFieldValue('inputs', {})
                }}
              />
            </Field>
          )}
        </form.Field>
      </FormSection>
      <FormSection title={t('presets.form.inputs')}>
        <form.Field name="inputs">
          {(field) =>
            source.test ? (
              <Field invalid={!!firstError(field.state.meta)} error={firstError(field.state.meta)}>
                {schema ? (
                  <SchemaForm
                    schema={schema}
                    value={{ ...initial, ...field.state.value }}
                    defaults={initial}
                    errors={said?.fields}
                    readOnly={readOnly}
                    onChange={(next) => {
                      field.handleChange(next)
                      onInputsChange()
                    }}
                  />
                ) : (
                  <Alert severity="error" title={t('packs.launch.badSchema')} />
                )}
              </Field>
            ) : source.loading ? (
              <LoadingPlaceholder text={t('common.misc.loading')} />
            ) : (
              <Text color="secondary">{t('presets.form.pickTestFirst')}</Text>
            )
          }
        </form.Field>
      </FormSection>
      <FormSection title={t('presets.form.where')} value={where} folded={stored}>
        <form.Field name="profile">
          {(field) => (
            <Field
              label={t('presets.form.profile')}
              description={t('presets.form.profileHint')}
              invalid={!!firstError(field.state.meta)}
              error={firstError(field.state.meta)}
              htmlFor={field.name}
              required
            >
              <Combobox
                id={field.name}
                value={field.state.value || null}
                options={ready.map((provider) => ({ label: provider.name, value: provider.id }))}
                loading={providers.isPending}
                disabled={readOnly}
                onChange={(option) => field.handleChange(option?.value ?? '')}
              />
            </Field>
          )}
        </form.Field>
        {providers.isSuccess && !ready.length && (
          <Alert severity="warning" title={t('packs.launch.noProfile')} />
        )}
        {providers.isError && (
          <ErrorState error={providers.error} onRetry={() => void providers.refetch()} compact />
        )}
        <form.Field name="bind">
          {(field) => (
            <Field label={t('presets.form.binding')} description={t('presets.form.bindingHint')}>
              <BindingEditor
                slug={slug}
                value={field.state.value}
                disabled={readOnly}
                onChange={(next) => field.handleChange(next)}
              />
            </Field>
          )}
        </form.Field>
        <form.Field name="runTimeout">
          {(field) => (
            <Field
              label={t('presets.form.runTimeout')}
              description={t('presets.form.runTimeoutHint')}
              invalid={!!firstError(field.state.meta)}
              error={firstError(field.state.meta)}
              htmlFor={field.name}
            >
              <Input
                id={field.name}
                width={16}
                value={field.state.value}
                placeholder="24h"
                readOnly={readOnly}
                onBlur={field.handleBlur}
                onChange={(e) => field.handleChange(e.currentTarget.value)}
              />
            </Field>
          )}
        </form.Field>
      </FormSection>
      <PresetMachines slug={slug} form={form} source={source} readOnly={readOnly} stored={stored} />
      <FormSection title={t('presets.form.identity')} value={name} folded={stored}>
        <form.Field name="name">
          {(field) => (
            <Field
              label={t('presets.form.name')}
              invalid={!!firstError(field.state.meta)}
              error={firstError(field.state.meta)}
              htmlFor={field.name}
              required
            >
              <Input
                id={field.name}
                value={field.state.value}
                onBlur={field.handleBlur}
                readOnly={readOnly}
                placeholder={t('presets.form.namePlaceholder')}
                onChange={(e) => field.handleChange(e.currentTarget.value)}
              />
            </Field>
          )}
        </form.Field>
        <form.Field name="description">
          {(field) => (
            <Field
              label={t('presets.form.description')}
              invalid={!!firstError(field.state.meta)}
              error={firstError(field.state.meta)}
              htmlFor={field.name}
            >
              <TextArea
                id={field.name}
                rows={2}
                value={field.state.value}
                onBlur={field.handleBlur}
                readOnly={readOnly}
                onChange={(e) => field.handleChange(e.currentTarget.value)}
              />
            </Field>
          )}
        </form.Field>
      </FormSection>
    </>
  )
}

// The machines the preset orders for its test's roles. Its own component:
// it reads the inputs and the binding, which change on every keystroke.
function PresetMachines({
  slug,
  form,
  source,
  readOnly,
  stored,
}: {
  slug: string
  form: PresetForm
  source: TestSource
  readOnly: boolean
  stored: boolean
}) {
  const { t } = useTranslation()
  const inputs = useStore(form.baseStore, (state) => state.values.inputs)
  const profile = useStore(form.baseStore, (state) => state.values.profile)
  const bind = useStore(form.baseStore, (state) => state.values.bind)
  const ordered = Object.keys(bind.machines ?? {}).length
  const request = {
    test: source.address ? testAddress(source.address) : '',
    inputs,
    bind,
    ...(profile ? { provider_profile_id: profile } : {}),
  }
  return (
    <FormSection
      title={t('machines.title')}
      value={ordered > 0 ? t('machines.summary', { count: ordered }) : undefined}
      folded={stored}
    >
      <form.Field name="bind">
        {(field) => (
          <MachinesEditor
            slug={slug}
            request={request}
            value={field.state.value}
            disabled={readOnly}
            onChange={(next) => field.handleChange(next)}
          />
        )}
      </form.Field>
    </FormSection>
  )
}
