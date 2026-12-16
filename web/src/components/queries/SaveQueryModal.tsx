import {
  type PackQuery,
  type PackQuerySpec,
  tenantQueryMutations,
} from '@api/queries/tenant-queries'
import { toast } from '@app/Toaster'
import { FormActions } from '@components/FormActions'
import { Field, Input, Modal, Stack } from '@grafana/ui'
import { applyServerErrors, firstError, REWARD_EARLY } from '@helpers/form'
import { useForm } from '@tanstack/react-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'

// A query under a name. `current` is the saved query the address still
// shows: saving then replaces it; otherwise it is a new one.
export function SaveQueryModal({
  slug,
  spec,
  current,
  onClose,
  onSaved,
}: {
  slug: string
  spec: PackQuerySpec
  current: PackQuery | undefined
  onClose: () => void
  onSaved: (query: PackQuery) => void
}) {
  const { t } = useTranslation()
  const schema = z.object({
    name: z
      .string()
      .trim()
      .min(1, t('queries.form.nameRequired'))
      .max(128, t('common.validation.max', { max: 128 })),
    description: z.string().max(1024, t('common.validation.max', { max: 1024 })),
  })
  const form = useForm({
    defaultValues: { name: current?.name ?? spec.measure, description: current?.description ?? '' },
    validators: { onDynamic: schema },
    ...REWARD_EARLY,
    onSubmit: async ({ value, formApi }) => {
      try {
        const saved = await tenantQueryMutations.save(
          slug,
          { name: value.name.trim(), description: value.description.trim() || undefined, spec },
          current?.id
        )
        toast.success(t('queries.saved.done', { name: saved.name }))
        onSaved(saved)
      } catch (e) {
        applyServerErrors(formApi, e, t('common.errors.generic'))
      }
    },
  })

  return (
    <Modal title={t(current ? 'queries.saved.replace' : 'queries.save')} isOpen onDismiss={onClose}>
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
                label={t('queries.saved.name')}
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
          <form.Field name="description">
            {(field) => (
              <Field
                label={t('queries.saved.description')}
                htmlFor={field.name}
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
          <form.Subscribe selector={(s) => [s.isSubmitting, s.errorMap.onServer] as const}>
            {([pending, error]) => (
              <FormActions
                end
                label={t('common.actions.save')}
                pending={pending}
                error={error}
                onCancel={onClose}
              />
            )}
          </form.Subscribe>
        </Stack>
      </form>
    </Modal>
  )
}
