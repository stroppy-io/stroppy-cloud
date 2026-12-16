import { adminMutations, adminQueries } from '@api/queries/admin'
import { toast } from '@app/Toaster'
import { RelativeTime } from '@components/RelativeTime'
import { ServerErrorAlert } from '@components/ServerErrorAlert'
import { css } from '@emotion/css'
import {
  Button,
  Field,
  FieldSet,
  RadioButtonGroup,
  Stack,
  Switch,
  Text,
  useStyles2,
} from '@grafana/ui'
import { applyServerErrors, REWARD_EARLY } from '@helpers/form'
import { useForm } from '@tanstack/react-form'
import { useQueryClient, useSuspenseQuery } from '@tanstack/react-query'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'

const getStyles = () => ({
  form: css({ maxWidth: 820 }),
})

export function AdminSettingsPage() {
  const { t } = useTranslation()
  const styles = useStyles2(getStyles)
  const qc = useQueryClient()
  const settings = useSuspenseQuery(adminQueries.settings()).data
  const schema = useMemo(
    () =>
      z.object({
        tenant_creation: z.enum(['anyone', 'admin_only']),
        public_rating_enabled: z.boolean(),
        examples_enabled: z.boolean(),
      }),
    []
  )
  const form = useForm({
    defaultValues: {
      tenant_creation: settings.tenant_creation,
      public_rating_enabled: settings.public_rating_enabled,
      examples_enabled: settings.examples_enabled,
    },
    ...REWARD_EARLY,
    validators: { onDynamic: schema },
    onSubmit: async ({ value, formApi }) => {
      try {
        const next = await adminMutations.patchSettings({
          tenant_creation: value.tenant_creation,
          public_rating_enabled: value.public_rating_enabled,
          examples_enabled: value.examples_enabled,
        })
        qc.setQueryData(adminQueries.settings().queryKey, next)
        await Promise.all([
          qc.invalidateQueries({ queryKey: ['admin', 'tenants'] }),
          qc.invalidateQueries({ queryKey: ['public'] }),
        ])
        formApi.reset(value)
        toast.success(t('admin.settings.saved'))
      } catch (e) {
        applyServerErrors(formApi, e, t('common.errors.generic'))
      }
    },
  })

  return (
    <form
      className={styles.form}
      onSubmit={(e) => {
        e.preventDefault()
        void form.handleSubmit()
      }}
    >
      <Stack direction="column" gap={1}>
        {settings.updated_at && (
          <Text color="secondary" variant="bodySmall">
            {t('common.fields.updated')} <RelativeTime value={settings.updated_at} />
            {settings.updated_by?.display_name ? ` · ${settings.updated_by.display_name}` : ''}
          </Text>
        )}
        <FieldSet label={t('admin.settings.platform')}>
          <Text color="secondary">{t('admin.settings.applies')}</Text>
          <form.Field name="tenant_creation">
            {(field) => (
              <Field
                label={t('admin.settings.tenantCreation')}
                description={t('admin.settings.tenantCreationHint')}
              >
                <RadioButtonGroup
                  options={[
                    { label: t('admin.settings.tenantCreationAnyone'), value: 'anyone' as const },
                    {
                      label: t('admin.settings.tenantCreationAdmin'),
                      value: 'admin_only' as const,
                    },
                  ]}
                  value={field.state.value}
                  onChange={(v) => field.handleChange(v)}
                />
              </Field>
            )}
          </form.Field>
          <form.Field name="public_rating_enabled">
            {(field) => (
              <Field
                label={t('admin.settings.publicRating')}
                description={t('admin.settings.publicRatingHint')}
                htmlFor={field.name}
              >
                <Switch
                  id={field.name}
                  value={field.state.value}
                  onChange={(e) => field.handleChange(e.currentTarget.checked)}
                />
              </Field>
            )}
          </form.Field>
          <form.Field name="examples_enabled">
            {(field) => (
              <Field
                label={t('admin.settings.examples')}
                description={t('admin.settings.examplesHint')}
                htmlFor={field.name}
              >
                <Switch
                  id={field.name}
                  value={field.state.value}
                  onChange={(e) => field.handleChange(e.currentTarget.checked)}
                />
              </Field>
            )}
          </form.Field>
        </FieldSet>

        <form.Subscribe selector={(s) => [s.isSubmitting, s.errorMap.onServer] as const}>
          {([isSubmitting, serverError]) => (
            <Stack direction="column" gap={1}>
              <ServerErrorAlert error={serverError} />
              <Stack gap={1}>
                <Button
                  type="submit"
                  icon={isSubmitting ? 'spinner' : 'save'}
                  disabled={isSubmitting}
                >
                  {t('common.actions.save')}
                </Button>
                <Button
                  type="button"
                  variant="secondary"
                  onClick={() => {
                    form.reset()
                  }}
                >
                  {t('common.actions.reset')}
                </Button>
              </Stack>
            </Stack>
          )}
        </form.Subscribe>
      </Stack>
    </form>
  )
}
