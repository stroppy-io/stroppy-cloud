import { dashboardQueries } from '@api/queries/results'
import { AppLink } from '@app/AppLink'
import { Alert } from '@grafana/ui'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'

// Cloud machines that outlived their run keep costing money and nothing else shows them: Graphene
// can lose a run's workers and leave its cloud objects up. The list names each run and its machines.
export function LeaksBanner({ slug }: { slug: string }) {
  const { t } = useTranslation()
  const { data } = useQuery(dashboardQueries.leaks(slug))
  const leaks = data?.data ?? []
  if (leaks.length === 0) return null
  const machines = leaks.reduce((n, l) => n + l.machines.length, 0)
  return (
    <Alert severity="error" title={t('dashboard.leaks.title', { count: machines })}>
      <p>{t('dashboard.leaks.body')}</p>
      <ul>
        {leaks.map((leak) => (
          <li key={leak.run}>
            {leak.run_id ? (
              <AppLink to="/t/$slug/runs/$id" params={{ slug, id: leak.run_id }}>
                {leak.run}
              </AppLink>
            ) : (
              leak.run
            )}
            {' — '}
            {t(`dashboard.leaks.reason.${leak.reason}`)}
            {': '}
            {leak.machines.map((m) => m.name).join(', ')}
          </li>
        ))}
      </ul>
    </Alert>
  )
}
