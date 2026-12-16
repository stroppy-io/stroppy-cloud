import type { RerunBody } from '@api/queries/runs'
import type { Run } from '@api/types'
import { FormActions } from '@components/FormActions'
import { Drawer, Field, Input, Stack } from '@grafana/ui'
import { applyServerErrors, firstError } from '@helpers/form'
import { useForm } from '@tanstack/react-form'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'

import { rerunBody } from './rerun-model'

// The snapshot is the default. Package reruns only override the name and retention here.
export function RerunDrawer({
  run,
  onClose,
  onSubmit,
}: {
  run: Run
  onClose: () => void
  onSubmit: (body: RerunBody) => Promise<unknown>
}) {
  const { t } = useTranslation()
  const schema = useMemo(
    () =>
      z.object({
        // Package rerun name and keep in the API contract.
        name: z.string().trim().min(1, t('common.validation.required')).max(128),
        keep: z.string().trim(),
      }),
    [t]
  )
  const baseName = run.name.replace(/ #\d+$/, '')
  const form = useForm({
    defaultValues: {
      name: `${baseName} #${t('runs.rerun.newSuffix')}`,
      keep: run.snapshot.keep ?? '',
    },
    validators: { onSubmit: schema },
    onSubmit: async ({ value, formApi }) => {
      try {
        await onSubmit(rerunBody(value))
      } catch (e) {
        applyServerErrors(formApi, e, t('common.errors.generic'))
      }
    },
  })
  return (
    <Drawer
      title={t('runs.actions.clone')}
      subtitle={t('runs.rerun.subtitle', { name: run.name })}
      size="sm"
      onClose={onClose}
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
                label={t('common.fields.name')}
                htmlFor={field.name}
                invalid={!!firstError(field.state.meta)}
                error={firstError(field.state.meta)}
              >
                <Input
                  id={field.name}
                  value={field.state.value}
                  onBlur={field.handleBlur}
                  onChange={(e) => field.handleChange(e.currentTarget.value)}
                  autoFocus
                />
              </Field>
            )}
          </form.Field>
          <form.Field name="keep">
            {(field) => (
              <Field
                label={t('runs.rerun.keep')}
                description={t('runs.rerun.keepHint')}
                htmlFor={field.name}
                invalid={!!firstError(field.state.meta)}
                error={firstError(field.state.meta)}
              >
                <Input
                  id={field.name}
                  width={16}
                  placeholder="0s"
                  value={field.state.value}
                  onBlur={field.handleBlur}
                  onChange={(e) => field.handleChange(e.currentTarget.value)}
                />
              </Field>
            )}
          </form.Field>
          <form.Subscribe selector={(s) => [s.isSubmitting, s.errorMap.onServer] as const}>
            {([pending, error]) => (
              <FormActions
                end
                label={t('common.actions.launch')}
                icon="play"
                pending={pending}
                error={error}
                onCancel={onClose}
              />
            )}
          </form.Subscribe>
        </Stack>
      </form>
    </Drawer>
  )
}
