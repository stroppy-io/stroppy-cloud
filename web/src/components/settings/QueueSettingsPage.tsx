import { settingsMutations, settingsQueries } from '@api/queries/settings'
import type { Schemas } from '@api/types'
import { toast } from '@app/Toaster'
import { FormActions } from '@components/FormActions'
import { css } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import { Alert, Button, Field, IconButton, Input, Stack, useStyles2 } from '@grafana/ui'
import { applyServerErrors, firstError, REWARD_EARLY } from '@helpers/form'
import { useTenant } from '@hooks/useTenant'
import { useForm } from '@tanstack/react-form'
import { useMutation, useQueryClient, useSuspenseQuery } from '@tanstack/react-query'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'
import { ReadOnlyNotice } from './ReadOnlyNotice'

const getStyles = (theme: GrafanaTheme2) => ({
  form: css({ maxWidth: 720 }),
  limits: css({ display: 'flex', flexDirection: 'column', gap: theme.spacing(1) }),
  // An error stands under its own input: the row keeps to the top.
  limit: css({ display: 'flex', alignItems: 'flex-start', gap: theme.spacing(1) }),
  remove: css({ height: theme.spacing(4), display: 'flex', alignItems: 'center' }),
})

// The server pauses the queue itself after failures, so an open page looks again.
const PAUSE_POLL = 15_000

export function QueueSettingsPage() {
  const { slug, can } = useTenant()
  const queue = useSuspenseQuery({
    ...settingsQueries.settings(slug),
    refetchInterval: PAUSE_POLL,
  }).data.queue
  const canEdit = can('manage-settings')
  return (
    <Stack direction="column" gap={2}>
      {!canEdit && <ReadOnlyNotice />}
      <QueuePause queue={queue} canEdit={canEdit} />
      <QueueRules queue={queue} canEdit={canEdit} />
    </Stack>
  )
}

function QueuePause({ queue, canEdit }: { queue: Schemas['QueueSettings']; canEdit: boolean }) {
  const { t } = useTranslation()
  const { slug } = useTenant()
  const qc = useQueryClient()
  const pause = useMutation({
    mutationFn: (paused: boolean) => settingsMutations.patchSettings(slug, { queue: { paused } }),
    onSuccess: (saved) => {
      qc.setQueryData(settingsQueries.settings(slug).queryKey, saved)
      toast.success(
        t(saved.queue.paused ? 'settings.queue.pausedNow' : 'settings.queue.resumedNow')
      )
    },
    onError: (e) => toast.error(e),
  })
  return (
    <Alert
      severity={queue.paused ? 'warning' : 'success'}
      title={t(
        queue.pause_reason
          ? `settings.queue.reason.${queue.pause_reason}`
          : 'settings.queue.goingTitle'
      )}
    >
      <Stack direction="column" gap={1} alignItems="flex-start">
        <span>{t(queue.paused ? 'settings.queue.pausedBody' : 'settings.queue.goingBody')}</span>
        {canEdit && (
          <Button
            variant="secondary"
            icon={pause.isPending ? 'spinner' : queue.paused ? 'play' : 'pause'}
            disabled={pause.isPending}
            onClick={() => pause.mutate(!queue.paused)}
          >
            {t(queue.paused ? 'settings.queue.resume' : 'settings.queue.pause')}
          </Button>
        )}
      </Stack>
    </Alert>
  )
}

function QueueRules({ queue, canEdit }: { queue: Schemas['QueueSettings']; canEdit: boolean }) {
  const { t } = useTranslation()
  const styles = useStyles2(getStyles)
  const { slug } = useTenant()
  const qc = useQueryClient()

  const schema = useMemo(() => {
    const whole = (min: number, max: number) => {
      const error = t('settings.queue.range', { min, max })
      return z.number({ error }).int(error).min(min, error).max(max, error)
    }
    return z.object({
      spare_machines: whole(0, 10_000),
      creating_at_once: whole(0, 10_000),
      stop_after_failures: whole(0, 100),
      at_once: z
        .array(
          z.object({
            system: z.string().trim().min(1, t('settings.queue.systemEmpty')).max(64),
            runs: whole(1, 1000),
          })
        )
        .superRefine((limits, ctx) => {
          const names = limits.map((l) => l.system.toLowerCase())
          for (const [i, name] of names.entries())
            if (name && names.indexOf(name) < i)
              ctx.addIssue({
                code: 'custom',
                path: [i, 'system'],
                message: t('common.errors.reasons.queue_system_twice', {
                  system: limits[i]?.system,
                }),
              })
        }),
    })
  }, [t])

  const form = useForm({
    defaultValues: {
      spare_machines: queue.spare_machines,
      creating_at_once: queue.creating_at_once,
      stop_after_failures: queue.stop_after_failures,
      at_once: queue.at_once,
    },
    ...REWARD_EARLY,
    validators: { onDynamic: schema },
    onSubmit: async ({ value, formApi }) => {
      try {
        const saved = await settingsMutations.patchSettings(slug, { queue: value })
        qc.setQueryData(settingsQueries.settings(slug).queryKey, saved)
        formApi.reset(value)
        toast.success(t('settings.general.saved'))
      } catch (e) {
        applyServerErrors(formApi, e, t('common.errors.generic'))
      }
    },
  })

  return (
    <form
      className={styles.form}
      onSubmit={(e) => {
        e.preventDefault()
        void form.handleSubmit()
      }}
    >
      {(['spare_machines', 'creating_at_once', 'stop_after_failures'] as const).map((name) => (
        <form.Field key={name} name={name}>
          {(field) => (
            <Field
              label={t(`settings.queue.${name}`)}
              description={t(`settings.queue.${name}_hint`)}
              invalid={!!firstError(field.state.meta)}
              error={firstError(field.state.meta)}
              htmlFor={field.name}
            >
              <Input
                id={field.name}
                type="number"
                min={0}
                width={16}
                value={field.state.value}
                disabled={!canEdit}
                onBlur={field.handleBlur}
                onChange={(e) => field.handleChange(e.currentTarget.valueAsNumber)}
              />
            </Field>
          )}
        </form.Field>
      ))}
      <form.Field name="at_once" mode="array">
        {(limits) => (
          <Field label={t('settings.queue.atOnce')} description={t('settings.queue.atOnceHint')}>
            <div className={styles.limits}>
              {limits.state.value.map((_, i) => (
                <div key={`limit-${String(i)}`} className={styles.limit}>
                  <form.Field name={`at_once[${i}].system`}>
                    {(field) => (
                      <Field
                        noMargin
                        invalid={!!firstError(field.state.meta)}
                        error={firstError(field.state.meta)}
                      >
                        <Input
                          width={32}
                          aria-label={t('settings.queue.system')}
                          placeholder="YDB"
                          value={field.state.value}
                          disabled={!canEdit}
                          onBlur={field.handleBlur}
                          onChange={(e) => field.handleChange(e.currentTarget.value)}
                        />
                      </Field>
                    )}
                  </form.Field>
                  <form.Field name={`at_once[${i}].runs`}>
                    {(field) => (
                      <Field
                        noMargin
                        invalid={!!firstError(field.state.meta)}
                        error={firstError(field.state.meta)}
                      >
                        <Input
                          type="number"
                          min={1}
                          width={16}
                          aria-label={t('settings.queue.runs')}
                          suffix={t('settings.queue.runsUnit')}
                          value={field.state.value}
                          disabled={!canEdit}
                          onBlur={field.handleBlur}
                          onChange={(e) => field.handleChange(e.currentTarget.valueAsNumber)}
                        />
                      </Field>
                    )}
                  </form.Field>
                  {canEdit && (
                    <div className={styles.remove}>
                      <IconButton
                        name="trash-alt"
                        tooltip={t('settings.queue.removeLimit')}
                        onClick={() => limits.removeValue(i)}
                      />
                    </div>
                  )}
                </div>
              ))}
              {canEdit && (
                <div>
                  <Button
                    type="button"
                    variant="secondary"
                    icon="plus"
                    onClick={() => limits.pushValue({ system: '', runs: 1 })}
                  >
                    {t('settings.queue.addLimit')}
                  </Button>
                </div>
              )}
            </div>
          </Field>
        )}
      </form.Field>
      <form.Subscribe selector={(s) => [s.isSubmitting, s.errorMap.onServer] as const}>
        {([isSubmitting, serverError]) =>
          canEdit && (
            <FormActions
              label={t('common.actions.save')}
              pending={isSubmitting}
              error={serverError}
            />
          )
        }
      </form.Subscribe>
    </form>
  )
}
