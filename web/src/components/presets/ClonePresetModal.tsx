import { type Preset, presetMutations } from '@api/queries/presets'
import { toast } from '@app/Toaster'
import { FormActions } from '@components/FormActions'
import { Field, Input, Modal } from '@grafana/ui'
import { applyServerErrors, firstError, REWARD_EARLY } from '@helpers/form'
import { useForm } from '@tanstack/react-form'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'

// A copy of a preset under a new name: the same test, inputs and binding.
export function ClonePresetModal({
  slug,
  preset,
  onClose,
  onCloned,
}: {
  slug: string
  preset: Preset
  onClose: () => void
  onCloned: (copy: Preset) => void
}) {
  const { t } = useTranslation()
  const schema = useMemo(
    () =>
      z.object({
        name: z
          .string()
          .trim()
          .min(1, t('presets.form.nameRequired'))
          .max(128, t('common.validation.max', { max: 128 })),
      }),
    [t]
  )
  const form = useForm({
    defaultValues: { name: `${preset.name} — ${t('presets.copySuffix')}` },
    validators: { onDynamic: schema },
    ...REWARD_EARLY,
    onSubmit: async ({ value, formApi }) => {
      try {
        const copy = await presetMutations.clone(slug, preset.id, value.name.trim())
        toast.success(t('presets.cloned', { name: copy.name }))
        onCloned(copy)
      } catch (e) {
        applyServerErrors(formApi, e, t('common.errors.generic'))
      }
    },
  })

  return (
    <Modal title={t('presets.cloneTitle', { name: preset.name })} isOpen onDismiss={onClose}>
      <form
        onSubmit={(e) => {
          e.preventDefault()
          void form.handleSubmit()
        }}
      >
        <form.Field name="name">
          {(field) => (
            <Field
              label={t('presets.form.name')}
              htmlFor="clone-name"
              required
              invalid={!!firstError(field.state.meta)}
              error={firstError(field.state.meta)}
            >
              <Input
                id="clone-name"
                value={field.state.value}
                autoFocus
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
              label={t('presets.clone')}
              icon="copy"
              pending={pending}
              error={error}
              onCancel={onClose}
            />
          )}
        </form.Subscribe>
      </form>
    </Modal>
  )
}
