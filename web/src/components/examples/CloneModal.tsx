import { keys } from '@api/queries/keys'
import { exampleMutations } from '@api/queries/results'
import type { Example, TenantMembership } from '@api/types'
import { toast } from '@app/Toaster'
import { Button, Field, Input, Modal, Stack, Text } from '@grafana/ui'
import { applyServerErrors, firstError, REWARD_EARLY } from '@helpers/form'
import { useForm } from '@tanstack/react-form'
import { useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'
import { TenantField } from './TenantField'

// The tenant the preset goes to; each keeps the example's test and inputs.
export function CloneModal({
  example,
  tenants,
  defaultSlug,
  onClose,
}: {
  example: Example
  tenants: TenantMembership[]
  defaultSlug?: string
  onClose: () => void
}) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const title = t(`examples.items.${example.id}.title`)
  const writable = tenants.filter((m) => m.role !== 'viewer')
  const [slug, setSlug] = useState(
    writable.find((m) => m.tenant.slug === defaultSlug)?.tenant.slug ?? writable[0]?.tenant.slug
  )
  const schema = z.object({
    name: z
      .string()
      .trim()
      .min(1, t('examples.clone.nameRequired'))
      .max(128, t('common.validation.max', { max: 128 })),
  })
  const form = useForm({
    defaultValues: { name: title },
    validators: { onDynamic: schema },
    ...REWARD_EARLY,
    onSubmit: async ({ value, formApi }) => {
      if (!slug) return
      try {
        const preset = await exampleMutations.clone(slug, example.id, value.name.trim())
        await qc.invalidateQueries({ queryKey: [...keys.t(slug), 'presets'] })
        toast.success(t('examples.clone.done', { tenant: slug }), {
          action: {
            label: t('examples.clone.open'),
            onClick: () =>
              void navigate({ to: '/t/$slug/presets/$id', params: { slug, id: preset.id } }),
          },
        })
        onClose()
      } catch (e) {
        applyServerErrors(formApi, e, t('common.errors.generic'))
      }
    },
  })

  return (
    <Modal title={t('examples.clone.title', { name: title })} isOpen onDismiss={onClose}>
      <form
        onSubmit={(e) => {
          e.preventDefault()
          void form.handleSubmit()
        }}
      >
        <Stack direction="column" gap={2}>
          {writable.length === 0 ? (
            <Text color="secondary">{t('examples.clone.noTenant')}</Text>
          ) : (
            <>
              <TenantField id="clone-tenant" tenants={writable} value={slug} onChange={setSlug} />
              <form.Field name="name">
                {(field) => (
                  <Field
                    label={t('examples.clone.name')}
                    description={t('examples.clone.nameHint')}
                    htmlFor="clone-name"
                    required
                    invalid={!!firstError(field.state.meta)}
                    error={firstError(field.state.meta)}
                  >
                    <Input
                      id="clone-name"
                      value={field.state.value}
                      onBlur={field.handleBlur}
                      autoFocus
                      onChange={(e) => field.handleChange(e.currentTarget.value)}
                    />
                  </Field>
                )}
              </form.Field>
            </>
          )}
          <Modal.ButtonRow>
            <Button variant="secondary" onClick={onClose}>
              {t('common.actions.cancel')}
            </Button>
            <Button
              type="submit"
              icon={form.state.isSubmitting ? 'spinner' : 'save'}
              disabled={!slug || form.state.isSubmitting}
            >
              {t('examples.actions.clone')}
            </Button>
          </Modal.ButtonRow>
        </Stack>
      </form>
    </Modal>
  )
}
