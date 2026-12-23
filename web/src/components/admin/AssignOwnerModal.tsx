import { type AdminTenant, adminMutations, adminQueries } from '@api/queries/admin'
import { toast } from '@app/Toaster'
import { Combobox } from '@components/Combobox'
import { FormActions } from '@components/FormActions'
import { Alert, Box, Field, Modal, Text } from '@grafana/ui'
import { applyServerErrors, firstError, REWARD_EARLY } from '@helpers/form'
import { useForm } from '@tanstack/react-form'
import { useInfiniteQuery } from '@tanstack/react-query'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'

export function AssignOwnerModal({
  tenant: tn,
  onClose,
  onSaved,
}: {
  tenant: AdminTenant
  onClose: () => void
  onSaved: () => Promise<void>
}) {
  const { t } = useTranslation()
  const users = useInfiniteQuery(adminQueries.users())
  const schema = useMemo(
    () => z.object({ user_id: z.string().min(1, t('admin.tenants.pickUserRequired')) }),
    [t]
  )
  const form = useForm({
    defaultValues: { user_id: '' },
    validators: { onDynamic: schema },
    ...REWARD_EARLY,
    onSubmit: async ({ value, formApi }) => {
      try {
        const next = await adminMutations.assignOwner(tn.slug, value.user_id)
        toast.success(t('admin.tenants.ownerAssigned', { name: next.owner.display_name ?? '' }))
        await onSaved()
      } catch (e) {
        applyServerErrors(formApi, e, t('common.errors.generic'))
      }
    },
  })
  const options =
    users.data?.pages
      .flatMap((p) => p.data)
      .map((u) => ({
        label: u.display_name,
        value: u.id,
        description: `${u.email}${u.owned_tenant ? ` · ${t('admin.tenants.ownsAlready', { name: u.owned_tenant.name })}` : ''}`,
      })) ?? []
  return (
    <Modal isOpen title={t('admin.tenants.assignOwner')} onDismiss={onClose}>
      <form
        onSubmit={(e) => {
          e.preventDefault()
          void form.handleSubmit()
        }}
      >
        <Box marginBottom={2}>
          <Text color="secondary">
            {t('admin.tenants.assignOwnerHint', {
              name: tn.name,
              owner: tn.owner.display_name ?? '—',
            })}
          </Text>
        </Box>
        {tn.status === 'orphaned' && (
          <Alert severity="warning" title={t('admin.tenants.orphanedTitle')}>
            {t('admin.tenants.orphanedBody')}
          </Alert>
        )}
        <form.Field name="user_id">
          {(field) => (
            <Field
              label={t('admin.tenants.newOwner')}
              htmlFor={field.name}
              required
              invalid={!!firstError(field.state.meta)}
              error={firstError(field.state.meta)}
            >
              <Combobox
                id={field.name}
                options={options}
                value={field.state.value || null}
                isClearable
                loading={users.isPending}
                placeholder={t('admin.tenants.pickUser')}
                onBlur={field.handleBlur}
                onChange={(o) => field.handleChange(o?.value ?? '')}
              />
            </Field>
          )}
        </form.Field>
        <form.Subscribe selector={(s) => [s.isSubmitting, s.errorMap.onServer] as const}>
          {([pending, error]) => (
            <FormActions
              end
              label={t('admin.tenants.assignOwner')}
              icon="user"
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
