import type { Share } from '@api/types'
import { toast } from '@app/Toaster'
import { CopyText } from '@components/CopyText'
import { FormActions } from '@components/FormActions'
import {
  Alert,
  Button,
  Field,
  Input,
  Modal,
  RadioButtonGroup,
  Stack,
  Text,
  TextLink,
} from '@grafana/ui'
import { firstError } from '@helpers/form'
import { formatDateTime } from '@helpers/time'
import { useForm } from '@tanstack/react-form'
import { useMutation } from '@tanstack/react-query'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'

export interface ShareInput {
  scope: Share['scope']
  ttl: string
  title: string
}

const allScopes: readonly Share['scope'][] = ['overview', 'metrics', 'configs']

// Create a public share link (run, suite run or comparison). Shows the link with copy once created.
// `configs` says whether the target has config files to share: a package run has none.
export function ShareModal({
  isOpen,
  onClose,
  defaultTitle,
  onCreate,
  configs = true,
}: {
  isOpen: boolean
  onClose: () => void
  defaultTitle: string
  onCreate: (input: ShareInput) => Promise<Share>
  configs?: boolean
}) {
  const { t } = useTranslation()
  const [created, setCreated] = useState<Share | undefined>()
  const scopes = configs ? allScopes : allScopes.filter((s) => s !== 'configs')
  // ShareCreate.ttl: Go duration, `0s` = never (openapi ShareCreate)
  const schema = useMemo(
    () =>
      z.object({
        scope: z.enum(['overview', 'metrics', 'configs']),
        ttl: z.string().regex(/^(\d+(h|m|d)|0s)$/, t('runs.share.ttlHint')),
        title: z
          .string()
          .trim()
          .max(120, t('common.validation.max', { max: 120 })),
      }),
    [t]
  )
  const m = useMutation({
    mutationFn: onCreate,
    onSuccess: (s) => {
      setCreated(s)
      toast.success(t('runs.share.created'))
    },
    onError: (e) => toast.error(e),
  })
  const form = useForm({
    defaultValues: { scope: 'overview', ttl: '7d', title: defaultTitle } as ShareInput,
    validators: { onSubmit: schema },
    onSubmit: ({ value }) => m.mutateAsync(value),
  })
  const close = () => {
    setCreated(undefined)
    form.reset()
    onClose()
  }
  const absolute = created
    ? created.url.startsWith('http')
      ? created.url
      : `${window.location.origin}${created.url}`
    : ''
  return (
    <Modal title={t('runs.share.title')} isOpen={isOpen} onDismiss={close}>
      {created ? (
        <Stack direction="column" gap={2}>
          <Alert severity="success" title={t('runs.share.ready')}>
            {created.expires_at
              ? t('runs.share.expiresAt', { time: formatDateTime(created.expires_at) })
              : t('runs.share.neverExpires')}
          </Alert>
          <CopyText value={absolute} />
          <Text color="secondary" variant="bodySmall">
            {t('runs.share.scopeLabel')}: {t(`runs.share.scope.${created.scope}`)} ·{' '}
            <TextLink href={absolute} external>
              {t('common.actions.open')}
            </TextLink>
          </Text>
          <Modal.ButtonRow>
            <Button onClick={close}>{t('common.actions.close')}</Button>
          </Modal.ButtonRow>
        </Stack>
      ) : (
        <form
          onSubmit={(e) => {
            e.preventDefault()
            void form.handleSubmit()
          }}
        >
          <form.Field name="scope">
            {(field) => (
              <Field
                label={t('runs.share.scopeLabel')}
                description={t(configs ? 'runs.share.scopeHint' : 'runs.share.scopeHintNoConfigs')}
                htmlFor={field.name}
              >
                <RadioButtonGroup
                  id={field.name}
                  value={field.state.value}
                  options={scopes.map((s) => ({
                    value: s,
                    label: t(`runs.share.scope.${s}`),
                  }))}
                  onChange={(v) => field.handleChange(v)}
                />
              </Field>
            )}
          </form.Field>
          <form.Subscribe selector={(s) => s.values.scope}>
            {(scope) => <Text color="secondary">{t(`runs.share.preview.${scope}`)}</Text>}
          </form.Subscribe>
          <form.Field name="ttl">
            {(field) => (
              <Field
                label={t('runs.share.ttl')}
                description={t('runs.share.ttlHint')}
                htmlFor={field.name}
                invalid={!!firstError(field.state.meta)}
                error={firstError(field.state.meta)}
              >
                <Stack gap={1}>
                  <Input
                    id={field.name}
                    width={14}
                    value={field.state.value}
                    onBlur={field.handleBlur}
                    onChange={(e) => field.handleChange(e.currentTarget.value.trim())}
                  />
                  <RadioButtonGroup
                    size="sm"
                    value={field.state.value}
                    options={['1d', '7d', '30d', '0s'].map((v) => ({
                      value: v,
                      label: v === '0s' ? t('runs.share.never') : v,
                    }))}
                    onChange={(v) => field.handleChange(v)}
                  />
                </Stack>
              </Field>
            )}
          </form.Field>
          <form.Field name="title">
            {(field) => (
              <Field
                label={t('runs.share.titleField')}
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
                label={t('runs.share.create')}
                icon="share-alt"
                pending={pending}
                error={error}
                onCancel={close}
              />
            )}
          </form.Subscribe>
        </form>
      )}
    </Modal>
  )
}
