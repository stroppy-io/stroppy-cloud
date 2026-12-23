import type { RerunBody } from '@api/queries/runs'
import type { Run } from '@api/types'
import { FormActions } from '@components/FormActions'
import { Drawer, Field, Input, Stack } from '@grafana/ui'
import { applyServerErrors, firstError } from '@helpers/form'
import { useRunTitle } from '@hooks/useRunTitle'
import { useForm } from '@tanstack/react-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'

const rerunSchema = z.object({ keep: z.string().trim() })

// The snapshot is the default: a rerun changes only how long its stand is kept.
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
  const form = useForm({
    defaultValues: {
      keep: run.snapshot.keep ?? '',
    },
    validators: { onSubmit: rerunSchema },
    onSubmit: async ({ value, formApi }) => {
      try {
        await onSubmit({ keep: value.keep.trim() })
      } catch (e) {
        applyServerErrors(formApi, e, t('common.errors.generic'))
      }
    },
  })
  return (
    <Drawer
      title={t('runs.actions.clone')}
      subtitle={t('runs.rerun.subtitle', { name: useRunTitle()(run) })}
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
