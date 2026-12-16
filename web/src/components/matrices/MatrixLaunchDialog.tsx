import { keys } from '@api/queries/keys'
import { type Matrix, type MatrixLaunch, presetMutations } from '@api/queries/presets'
import { settingsQueries } from '@api/queries/settings'
import { ErrorState } from '@app/ErrorState'
import { ServerErrorAlert } from '@components/ServerErrorAlert'
import { Button, Checkbox, Field, Input, LoadingPlaceholder, Modal, Stack } from '@grafana/ui'
import { useForm } from '@tanstack/react-form'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useRef } from 'react'
import { useTranslation } from 'react-i18next'
import { cellCount } from './matrix-model'

export function MatrixLaunchDialog({
  slug,
  matrix,
  onClose,
}: {
  slug: string
  matrix: Matrix
  onClose: () => void
}) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const navigate = useNavigate()
  const defaults = useQuery(settingsQueries.settings(slug))
  const lastLaunch = useRef<{ payload: string; key: string } | undefined>(undefined)
  const launch = useMutation({
    mutationFn: (body: MatrixLaunch) => {
      const payload = JSON.stringify(body)
      if (lastLaunch.current?.payload !== payload) {
        lastLaunch.current = { payload, key: crypto.randomUUID() }
      }
      return presetMutations.runMatrix(slug, matrix.id, lastLaunch.current.key, body)
    },
    onSuccess: async (submission) => {
      await client.invalidateQueries({ queryKey: keys.t(slug) })
      onClose()
      void navigate({ to: '/t/$slug/matrix-runs/$id', params: { slug, id: submission.id } })
    },
  })
  const initial: { keep: string; ratingTenant: boolean | undefined } = {
    keep: '',
    ratingTenant: undefined,
  }
  const form = useForm({
    defaultValues: initial,
    onSubmit: async ({ value }) => {
      if (!defaults.data) return
      await launch
        .mutateAsync({
          keep: value.keep.trim() || undefined,
          rating_tenant: value.ratingTenant ?? defaults.data.default_rating.tenant ?? false,
        })
        .catch(() => undefined)
    },
  })

  return (
    <Modal
      isOpen
      title={t('matrices.launchOptions.title', { name: matrix.name })}
      onDismiss={() => {
        if (!launch.isPending) onClose()
      }}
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
                label={t('matrices.launchOptions.keep')}
                htmlFor="matrix-launch-keep"
                description={t('matrices.launchOptions.keepHint')}
              >
                <Input
                  id="matrix-launch-keep"
                  value={field.state.value}
                  placeholder="2h"
                  disabled={launch.isPending}
                  onBlur={field.handleBlur}
                  onChange={(e) => field.handleChange(e.currentTarget.value)}
                />
              </Field>
            )}
          </form.Field>
          {defaults.isPending && <LoadingPlaceholder text={t('common.misc.loading')} />}
          {defaults.isError && (
            <ErrorState error={defaults.error} onRetry={() => void defaults.refetch()} compact />
          )}
          {defaults.data && (
            <form.Field name="ratingTenant">
              {(field) => (
                <Checkbox
                  label={t('matrices.launchOptions.rating')}
                  value={field.state.value ?? defaults.data?.default_rating.tenant ?? false}
                  disabled={launch.isPending}
                  onChange={(e) => field.handleChange(e.currentTarget.checked)}
                />
              )}
            </form.Field>
          )}
          {launch.isError && <ServerErrorAlert error={launch.error} />}
        </Stack>
        <Modal.ButtonRow>
          <Button
            variant="secondary"
            fill="outline"
            type="button"
            disabled={launch.isPending}
            onClick={onClose}
          >
            {t('common.actions.cancel')}
          </Button>
          <Button
            icon={launch.isPending ? 'spinner' : 'play'}
            type="submit"
            disabled={!defaults.data || launch.isPending}
          >
            {t('matrices.launch')} · {cellCount(matrix)}
          </Button>
        </Modal.ButtonRow>
      </form>
    </Modal>
  )
}
