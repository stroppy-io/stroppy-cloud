import { keys } from '@api/queries/keys'
import { shareMutations } from '@api/queries/results'
import type { Share } from '@api/types'
import { toast } from '@app/Toaster'
import { FormActions } from '@components/FormActions'
import { Drawer, Field, Input, RadioButtonGroup, Select, Stack } from '@grafana/ui'
import { applyServerErrors, REWARD_EARLY } from '@helpers/form'
import { formatDateTime } from '@helpers/time'
import { useForm } from '@tanstack/react-form'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'

const TTL = ['never', '1d', '7d', '30d', '90d'] as const
type Ttl = (typeof TTL)[number]
const SCOPES: Share['scope'][] = ['overview', 'metrics', 'configs']

// Inline editor for a share: title, TTL (counted from now), scope.
export function ShareEditDrawer({
  slug,
  share,
  onClose,
}: {
  slug: string
  share: Share
  onClose: () => void
}) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  // The lifetime is unset until chosen: the share keeps its expiry.
  const initial: { title: string; ttl: Ttl | undefined; scope: Share['scope'] } = {
    title: share.title ?? '',
    ttl: undefined,
    scope: share.scope,
  }
  const form = useForm({
    defaultValues: initial,
    ...REWARD_EARLY,
    onSubmit: async ({ value, formApi }) => {
      try {
        await shareMutations.patch(slug, share.id, {
          title: value.title.trim() || null,
          scope: value.scope,
          ...(value.ttl ? { ttl: value.ttl === 'never' ? '0s' : value.ttl } : {}),
        })
        void qc.invalidateQueries({ queryKey: [...keys.t(slug), 'shares'] })
        toast.success(t('results.shares.actions.saved'))
        onClose()
      } catch (e) {
        applyServerErrors(formApi, e, t('common.errors.generic'))
      }
    },
  })
  return (
    <Drawer title={t('results.shares.edit.title')} subtitle={share.url} size="sm" onClose={onClose}>
      <form
        onSubmit={(e) => {
          e.preventDefault()
          void form.handleSubmit()
        }}
      >
        <Stack direction="column" gap={0}>
          <form.Field name="title">
            {(field) => (
              <Field label={t('results.shares.edit.titleField')} htmlFor="share-title">
                <Input
                  id="share-title"
                  value={field.state.value}
                  placeholder={t('results.shares.edit.titlePlaceholder')}
                  onBlur={field.handleBlur}
                  onChange={(e) => field.handleChange(e.currentTarget.value)}
                />
              </Field>
            )}
          </form.Field>
          <form.Field name="ttl">
            {(field) => (
              <Field
                label={t('results.shares.edit.ttl')}
                description={t('results.shares.edit.ttlHint')}
                htmlFor="share-ttl"
              >
                <Select
                  inputId="share-ttl"
                  options={TTL.map((v) => ({
                    label: t(`results.shares.edit.ttlOptions.${v}`),
                    value: v,
                  }))}
                  value={field.state.value ?? null}
                  placeholder={
                    share.expires_at
                      ? formatDateTime(share.expires_at)
                      : t('results.shares.edit.ttlOptions.never')
                  }
                  onChange={(o) => field.handleChange(o?.value)}
                  isClearable
                />
              </Field>
            )}
          </form.Field>
          <form.Field name="scope">
            {(field) => (
              <Field
                label={t('results.shares.edit.scope')}
                description={t(`results.shares.scopeHint.${field.state.value}`)}
              >
                <RadioButtonGroup
                  fullWidth
                  options={SCOPES.map((s) => ({ label: t(`results.shares.scope.${s}`), value: s }))}
                  value={field.state.value}
                  onChange={(next) => field.handleChange(next)}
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
    </Drawer>
  )
}
