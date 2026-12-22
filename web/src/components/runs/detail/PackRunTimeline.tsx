import { packRunQueries } from '@api/queries/pack-runs'
import type { Schemas } from '@api/types'
import { AppLink } from '@app/AppLink'
import { ErrorState } from '@app/ErrorState'
import { SectionTitle } from '@app/PageHeader'
import { StatusBadge } from '@components/StatusBadge'
import { Alert, Button, Stack, Text } from '@grafana/ui'
import { formatDuration } from '@helpers/format'
import { packFailureText, refusalWord } from '@helpers/pack-texts'
import { failedWindowIndex, packStepWindow, packWindowLabel } from '@helpers/step-window'
import { formatDateTime } from '@helpers/time'
import { useQuery } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { FailureOutput } from './FailureOutput'

const liveRefresh = 10_000

export interface PackStepWindowSearch {
  from: string
  to: string
}

// Test steps of a pack run: the unit of time for the whole platform, read
// while the run is live.
export function PackRunTimeline({
  slug,
  id,
  terminal,
  texts,
  phases = false,
  steps = true,
  onWindow,
}: {
  slug: string
  id: string
  terminal: boolean
  texts?: Schemas['PackRenderedPage']['texts']
  phases?: boolean
  // steps: false for a stand operation, which runs no test steps.
  steps?: boolean
  onWindow?: (window: PackStepWindowSearch) => void
}) {
  const { t } = useTranslation()
  const query = useQuery({
    ...packRunQueries.timeline(slug, id, terminal),
    refetchInterval: terminal ? false : liveRefresh,
  })
  if (!query.data) {
    return query.isError ? (
      <ErrorState error={query.error} onRetry={() => void query.refetch()} compact />
    ) : (
      <Text color="secondary">{t('common.misc.loading')}</Text>
    )
  }

  // A step with observed bounds links to its window in Logs and Metrics, and
  // reports that window to the owner when it asks for it.
  return (
    <PackSteps
      timeline={query.data}
      terminal={terminal}
      texts={texts}
      phases={phases}
      steps={steps}
      windowActions={(window) => (
        <>
          <AppLink to="/t/$slug/runs/$id/logs" params={{ slug, id }} search={window}>
            {t('runs.tabs.logs')}
          </AppLink>
          <AppLink to="/t/$slug/runs/$id/metrics" params={{ slug, id }} search={window}>
            {t('runs.tabs.metrics')}
          </AppLink>
          {onWindow && (
            <Button
              size="sm"
              variant="secondary"
              icon="clock-nine"
              onClick={() => onWindow(window)}
            >
              {t('runs.pack.stepWindow')}
            </Button>
          )}
        </>
      )}
    />
  )
}

// The steps of a timeline as they were recorded: each step, its status, when
// it ran and how long it was expected to take; the failure, the refusal and
// the alerts on top. `windowActions` is what a reader may do with the window
// of a step that has observed bounds; a publication offers none.
export function PackSteps({
  timeline,
  terminal,
  texts,
  phases = false,
  steps: showSteps = true,
  windowActions,
}: {
  timeline: Schemas['PackRunTimeline']
  terminal: boolean
  texts?: Schemas['PackRenderedPage']['texts']
  phases?: boolean
  steps?: boolean
  windowActions?: (window: PackStepWindowSearch) => ReactNode
}) {
  const { t } = useTranslation()
  // The refusal is worded from the same lookup the forms and toasts read.
  const words = useMemo(() => new Map(Object.entries(texts ?? {})), [texts])
  const { steps, failure, refusal } = timeline
  const failedIndex = failedWindowIndex(steps, failure?.step)
  return (
    <Stack direction="column" gap={2}>
      {showSteps && <SectionTitle>{t('runs.pack.steps')}</SectionTitle>}
      {failure && <FailureAlert failure={failure} texts={texts} />}
      {refusal && (
        <Alert severity="warning" title={t('runs.pack.refusal')} bottomSpacing={0}>
          {refusalWord(refusal, words) ?? refusal.key}
        </Alert>
      )}
      {timeline.alerts?.map((alert) => (
        <Alert
          key={`${alert.key}/${alert.at}`}
          severity={alert.level === 'fail' ? 'error' : 'warning'}
          title={texts?.[`alerts.${alert.key}`] ?? alert.key}
          bottomSpacing={0}
        >
          {t('runs.pack.alertSample', { value: alert.value })}
        </Alert>
      ))}
      {showSteps && steps.length === 0 && <Text color="secondary">{t('runs.pack.noSteps')}</Text>}
      {steps.map((step, index) => {
        const window = packStepWindow(step, terminal)
        const status =
          step.timed_out || index === failedIndex
            ? 'failed'
            : step.finished_at
              ? 'completed'
              : terminal
                ? 'cancelled'
                : 'running'
        return (
          <Stack
            key={`${step.key}/${step.name ?? ''}/${step.started_at}`}
            alignItems="center"
            gap={1}
            wrap="wrap"
          >
            <Text weight="medium">{packWindowLabel(step, texts?.[`steps.${step.key}`])}</Text>
            <StatusBadge
              status={status}
              label={step.timed_out ? t('runs.pack.stepTimeout') : undefined}
            />
            <Text color="secondary" variant="bodySmall">
              {formatDateTime(step.started_at)}
              {step.finished_at ? ` – ${formatDateTime(step.finished_at)}` : ''}
            </Text>
            {step.expected_ms !== undefined && step.expected_ms > 0 && (
              <Text color="secondary" variant="bodySmall">
                {t('runs.pack.expected', { duration: formatDuration(step.expected_ms / 1000) })}
              </Text>
            )}
            {window && windowActions?.(window)}
          </Stack>
        )
      })}
      {phases && timeline.phases.length > 0 && (
        <Stack direction="column" gap={1}>
          <SectionTitle>{t('runs.overview.phases')}</SectionTitle>
          {timeline.phases.map((phase) => (
            <details key={phase.id}>
              <summary>
                {t(`common.phase.${phase.id}`, { defaultValue: phase.id })} ·{' '}
                {t(`common.status.${phase.status}`, { defaultValue: phase.status })}
              </summary>
              <ul>
                {phase.activities.map((activity) => (
                  <li key={activity.id}>
                    {activity.title} ·{' '}
                    {t(`common.status.${activity.status}`, {
                      defaultValue: activity.status,
                    })}
                    {activity.attempt && activity.attempt > 1
                      ? ` · ${t('runs.events.attempt', { n: activity.attempt })}`
                      : ''}
                  </li>
                ))}
              </ul>
            </details>
          ))}
        </Stack>
      )}
    </Stack>
  )
}

// Why the run failed, and where: the step and the place the failure names.
function FailureAlert({
  failure,
  texts,
}: {
  failure: Schemas['PackRunTimelineFailure']
  texts?: Schemas['PackRenderedPage']['texts']
}) {
  const { t } = useTranslation()
  const { title, detail, output } = packFailureText(failure, texts, t)
  const step = failure.step ? (texts?.[`steps.${failure.step}`] ?? failure.step) : undefined
  return (
    <Alert severity="error" title={t('runs.detail.failedReason')} bottomSpacing={0}>
      <Stack direction="column" gap={0.5}>
        <span>{title}</span>
        {(step || detail) && (
          <Text color="secondary" variant="bodySmall">
            {[step && t('runs.pack.failedStep', { step }), detail].filter(Boolean).join(' · ')}
          </Text>
        )}
        {output && <FailureOutput output={output} />}
      </Stack>
    </Alert>
  )
}
