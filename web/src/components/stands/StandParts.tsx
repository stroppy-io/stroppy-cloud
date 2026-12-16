import { type Stand, standQueries } from '@api/queries/stands'
import { AppLink } from '@app/AppLink'
import { KeyValueList } from '@components/KeyValueList'
import { SimpleTable } from '@components/report/ReportPrimitives'
import type { IconName } from '@grafana/data'
import { Badge, Text } from '@grafana/ui'
import { formatDateTime } from '@helpers/time'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { calibrationText, machineSummary } from './stand-model'

// Never colour alone: a stand's state is a word with its icon.
const stateLook: Record<Stand['state'], { color: 'green' | 'orange' | 'red'; icon: IconName }> = {
  free: { color: 'green', icon: 'check-circle' },
  busy: { color: 'orange', icon: 'lock' },
  dirty: { color: 'red', icon: 'exclamation-triangle' },
}

export function StandStateBadge({ state }: { state: Stand['state'] | undefined }) {
  const { t } = useTranslation()
  if (!state) return null
  const look = stateLook[state]
  return (
    <Badge
      color={look.color}
      icon={look.icon}
      text={t(`stands.state.${state}`)}
      tooltip={t(`stands.stateHint.${state}`)}
    />
  )
}

export function StandOriginBadge({ origin }: { origin: Stand['origin'] | undefined }) {
  const { t } = useTranslation()
  if (!origin) return null
  return <Badge color="blue" text={t(`stands.origin.${origin}`)} />
}

// The facts of a stand: what holds it, since when, and why it is in its state.
export function StandFacts({ slug, stand }: { slug: string; stand: Stand }) {
  const { t } = useTranslation()
  const runLink = (label: string, id: string | undefined) =>
    id
      ? [
          {
            label,
            value: (
              <AppLink to="/t/$slug/runs/$id" params={{ slug, id }}>
                {t('stands.facts.openRun')}
              </AppLink>
            ),
          },
        ]
      : []
  return (
    <KeyValueList
      items={[
        { label: t('stands.facts.state'), value: <StandStateBadge state={stand.state} /> },
        { label: t('stands.facts.origin'), value: <StandOriginBadge origin={stand.origin} /> },
        {
          label: t('stands.facts.labels'),
          value:
            Object.entries(stand.labels ?? {})
              .map(([key, value]) => (value ? `${key}=${value}` : key))
              .join(', ') || '—',
        },
        ...(stand.keep_until
          ? [{ label: t('stands.facts.keepUntil'), value: formatDateTime(stand.keep_until) }]
          : []),
        ...runLink(t('stands.facts.fromRun'), stand.from_run),
        ...runLink(t('stands.facts.leasedTo'), stand.leased_to),
        ...(stand.dirty_by ? [{ label: t('stands.facts.dirtyBy'), value: stand.dirty_by }] : []),
        { label: t('stands.facts.created'), value: formatDateTime(stand.created_at) },
      ]}
    />
  )
}

// The machines of a stand as its agents describe them.
export function StandMachines({ machines }: { machines: NonNullable<Stand['machines']> }) {
  const { t } = useTranslation()
  if (!machines.length) return <Text color="secondary">{t('stands.machines.empty')}</Text>
  return (
    <SimpleTable>
      <thead>
        <tr>
          <th>{t('stands.machines.name')}</th>
          <th>{t('stands.machines.agent')}</th>
          <th>{t('stands.machines.address')}</th>
          <th>{t('stands.machines.size')}</th>
          <th>{t('stands.machines.dataDir')}</th>
          <th className="num">{t('stands.machines.calibration')}</th>
          <th>{t('stands.machines.services')}</th>
        </tr>
      </thead>
      <tbody>
        {machines.map((machine) => (
          <tr key={machine.name}>
            <td className="mono">{machine.name}</td>
            <td>
              <Badge
                color={machine.agent ? 'green' : 'darkgrey'}
                text={machine.agent ? t('stands.machines.connected') : t('stands.machines.offline')}
              />
            </td>
            <td className={machine.ip ? 'mono' : undefined}>{machine.ip || '—'}</td>
            <td>{machineSummary(machine) || '—'}</td>
            <td className={machine.data_dir ? 'mono' : undefined}>{machine.data_dir || '—'}</td>
            <td className="num">{calibrationText(machine)}</td>
            <td>{(machine.services ?? []).map((service) => service.key).join(', ') || '—'}</td>
          </tr>
        ))}
      </tbody>
    </SimpleTable>
  )
}

export function useStand(slug: string, id: string) {
  return useQuery(standQueries.detail(slug, id))
}
