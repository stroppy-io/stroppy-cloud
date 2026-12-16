import { type AdminTenant, adminMutations } from '@api/queries/admin'
import { toast } from '@app/Toaster'
import { FormActions } from '@components/FormActions'
import { Alert, Field, Modal, Stack, TextArea } from '@grafana/ui'
import { applyServerErrors, REWARD_EARLY } from '@helpers/form'
import { useForm } from '@tanstack/react-form'
import { useTranslation } from 'react-i18next'

export function SuspendModal({
  tenant: tn,
  onClose,
  onSaved,
}: {
  tenant: AdminTenant
  onClose: () => void
  onSaved: () => Promise<void>
}) {
  const { t } = useTranslation()
  const form = useForm({
    defaultValues: { reason: '' },
    ...REWARD_EARLY,
    onSubmit: async ({ value, formApi }) => {
      try {
        await adminMutations.suspendTenant(tn.slug, value.reason.trim() || undefined)
        toast.success(t('admin.tenants.suspended', { name: tn.name }))
        await onSaved()
      } catch (e) {
        applyServerErrors(formApi, e, t('common.errors.generic'))
      }
    },
  })
  const live = tn.counters?.runs_running ?? 0
  return (
    <Modal isOpen title={t('admin.tenants.suspendTitle', { name: tn.name })} onDismiss={onClose}>
      <form
        onSubmit={(e) => {
          e.preventDefault()
          void form.handleSubmit()
        }}
      >
        <Stack direction="column" gap={0}>
          <Alert severity="warning" title={t('admin.tenants.suspendWarnTitle')}>
            {t('admin.tenants.suspendWarnBody')}
            {live > 0 ? ` ${t('admin.tenants.suspendLive', { count: live })}` : ''}
          </Alert>
          <form.Field name="reason">
            {(field) => (
              <Field
                label={t('admin.tenants.suspendReason')}
                description={t('admin.tenants.suspendReasonHint')}
                htmlFor="suspend-reason"
              >
                <TextArea
                  id="suspend-reason"
                  rows={3}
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
                destructive
                label={t('admin.tenants.suspend')}
                icon="pause"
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
