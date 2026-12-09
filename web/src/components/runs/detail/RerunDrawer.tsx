import { fieldErrorsFrom, isApiError } from '@api/errors'
import type { RerunBody } from '@api/queries/runs'
import type { Run } from '@api/types'
import { Button, Drawer, Field, Input, Stack, Text } from '@grafana/ui'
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
        if (isApiError(e)) {
          formApi.setErrorMap({
            onServer: {
              fields: fieldErrorsFrom(e.validation),
              form: e.validation ? undefined : e.detail || e.title,
            } as never,
          })
        } else throw e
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
        <Stack direction="column" gap={1}>
          <form.Field name="name">
            {(field) => (
              <Field
                label={t('common.fields.name')}
                htmlFor={field.name}
                invalid={field.state.meta.errors.length > 0}
                error={field.state.meta.errors[0]?.message}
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
                invalid={field.state.meta.errors.length > 0}
                error={field.state.meta.errors[0]?.message}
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
          <form.Subscribe selector={(s) => [s.isSubmitting, s.errorMap] as const}>
            {([busy, errorMap]) => {
              const server = (errorMap as { onServer?: { form?: string } }).onServer?.form
              return (
                <Stack direction="column" gap={1}>
                  {server && <Text color="error">{server}</Text>}
                  <Stack justifyContent="flex-end" gap={1}>
                    <Button variant="secondary" fill="outline" type="button" onClick={onClose}>
                      {t('common.actions.cancel')}
                    </Button>
                    <Button type="submit" icon="play" disabled={busy}>
                      {t('common.actions.launch')}
                    </Button>
                  </Stack>
                </Stack>
              )
            }}
          </form.Subscribe>
        </Stack>
      </form>
    </Drawer>
  )
}
