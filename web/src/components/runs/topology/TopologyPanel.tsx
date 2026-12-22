import type { Run, RunOverview } from '@api/types'
import { AppLink } from '@app/AppLink'
import { CopyText } from '@components/CopyText'
import { KeyValueList, type KV } from '@components/KeyValueList'
import { RelativeTime } from '@components/RelativeTime'
import { StatusBadge } from '@components/StatusBadge'
import { css } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import { Badge, Button, Icon, IconButton, Stack, Text, useStyles2 } from '@grafana/ui'
import { machineShape } from '@helpers/machine'
import { useTenant } from '@hooks/useTenant'
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { useTopologyLive } from './context'
import type { TopoNode } from './layout'
import { AGENT, type Component, containerOf, type Link, type TopologyModel } from './model'
import { StateDot, stateText } from './StateDot'

const getStyles = (theme: GrafanaTheme2) => ({
  panel: css({
    flex: '0 0 320px',
    overflow: 'auto',
    padding: theme.spacing(2),
    background: theme.colors.background.primary,
    borderLeft: `1px solid ${theme.colors.border.weak}`,
  }),
  head: css({
    display: 'flex',
    alignItems: 'center',
    gap: theme.spacing(1),
    marginBottom: theme.spacing(2),
    '& h2': { flex: 1, minWidth: 0, margin: 0, overflowWrap: 'anywhere' },
  }),
  title: css({ fontSize: theme.typography.h5.fontSize }),
  list: css({
    listStyle: 'none',
    margin: 0,
    '& li': {
      display: 'flex',
      alignItems: 'center',
      flexWrap: 'wrap',
      gap: theme.spacing(0, 1),
      padding: theme.spacing(0.25, 0),
    },
  }),
  mono: css({
    fontFamily: theme.typography.fontFamilyMonospace,
    fontSize: theme.typography.bodySmall.fontSize,
    color: theme.colors.text.secondary,
  }),
})

export interface PanelProps {
  node: Extract<TopoNode, { type?: 'frame' | 'card' }>
  model: TopologyModel
  overview: RunOverview
  run: Run
  onShell: (machine: string) => void
  onClose: () => void
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <Stack direction="column" gap={0.5}>
      <Text variant="bodySmall" color="secondary" element="h3">
        {title}
      </Text>
      {children}
    </Stack>
  )
}

function Links({ title, links, from }: { title: string; links: Link[]; from?: boolean }) {
  const styles = useStyles2(getStyles)
  const { t } = useTranslation()
  const live = useTopologyLive()
  if (!links.length) return null
  return (
    <Section title={title}>
      <ul className={styles.list}>
        {links.map((l) => (
          <li key={`${l.from}/${l.to}/${l.port}/${l.label}`}>
            {live.nameOf(from ? l.from : l.to)}
            <span className={styles.mono}>
              {l.protocol}
              {l.port ? ` :${l.port}` : ''}
            </span>
            {l.label && <Text color="secondary">{l.label}</Text>}
            {l.local && <Text color="secondary">{t('runs.topology.panel.sameMachine')}</Text>}
          </li>
        ))}
      </ul>
    </Section>
  )
}

/** What stands somewhere, each with its state. */
function States({ items }: { items: { name: string; machine: string; key?: string }[] }) {
  const styles = useStyles2(getStyles)
  const { t } = useTranslation()
  const live = useTopologyLive()
  return (
    <ul className={styles.list}>
      {items.map((item) => {
        const states = live.states([item.machine], item.key)
        return (
          <li key={`${item.machine}/${item.key}`}>
            <StateDot states={states} />
            {item.name}
            <Text color="secondary">{stateText(t, states)}</Text>
          </li>
        )
      })}
    </ul>
  )
}

function MachineFacts({
  machine,
  run,
  onShell,
}: {
  machine: RunOverview['machines'][number]
  run: Run
  onShell: () => void
}) {
  const { t } = useTranslation()
  const { slug, can } = useTenant()
  const standUp = !['completed', 'failed', 'cancelled'].includes(run.status) || run.stand_kept
  const f = (k: string) => t(`runs.topology.fields.${k}`)
  const items: (KV | false)[] = [
    { label: f('role'), value: machine.role },
    { label: f('status'), value: <StatusBadge status={machine.status} /> },
    { label: f('presence'), value: <StatusBadge status={machine.presence} /> },
    !!machine.last_heartbeat_at && {
      label: f('heartbeat'),
      value: <RelativeTime value={machine.last_heartbeat_at} refresh={5000} />,
    },
    { label: f('machine'), value: machineShape(t, machine) ?? '—' },
    { label: f('platform'), value: machine.platform ?? '—' },
    !!machine.cpu_model && { label: f('cpuModel'), value: machine.cpu_model },
    !!machine.hw_class && {
      label: f('hwClass'),
      value: <Badge text={machine.hw_class} color="darkgrey" />,
    },
    !!machine.address && { label: f('address'), value: <CopyText value={machine.address} /> },
    !!machine.public_ip && { label: f('publicIp'), value: <CopyText value={machine.public_ip} /> },
    !!machine.provider_resource_id && {
      label: f('resource'),
      value: <CopyText value={machine.provider_resource_id} />,
    },
  ]
  return (
    <>
      <KeyValueList items={items.filter((x) => x !== false)} />
      {can('run') && standUp && (!run.pack || machine.agent_id) && (
        <div>
          <Button icon="brackets-curly" variant="secondary" onClick={onShell}>
            {t('runs.topology.actions.shell')}
          </Button>
        </div>
      )}
      <Stack direction="column" gap={1}>
        <AppLink
          to="/t/$slug/runs/$id/logs"
          params={{ slug, id: run.id }}
          search={{ machine: [machine.name] }}
        >
          <Icon name="file-alt" /> {t('runs.topology.actions.logsMachine')}
        </AppLink>
        <AppLink to="/t/$slug/runs/$id/metrics" params={{ slug, id: run.id }}>
          <Icon name="chart-line" /> {t('runs.topology.actions.metrics')}
        </AppLink>
      </Stack>
    </>
  )
}

function FrameDetails({
  machines,
  model,
  overview,
  run,
  onShell,
}: { machines: string[] } & Pick<PanelProps, 'model' | 'overview' | 'run' | 'onShell'>) {
  const { t } = useTranslation()
  const live = useTopologyLive()
  const parts = (machine: string) =>
    [...model.components, ...model.exporters.values(), ...model.platform]
      .filter((c) => c.machines.includes(machine))
      .map((c) => ({ name: live.titleOf(c), machine, key: c.key }))
      .concat({ name: AGENT, machine, key: AGENT })
  const only = machines.length === 1 ? machines[0] : undefined
  const facts = overview.machines.find((m) => m.name === only)
  if (only)
    return (
      <>
        {facts && <MachineFacts machine={facts} run={run} onShell={() => onShell(only)} />}
        <Section title={t('runs.topology.panel.runs')}>
          <States items={parts(only)} />
        </Section>
      </>
    )
  return machines.map((machine) => (
    <Section key={machine} title={machine}>
      <States items={parts(machine)} />
    </Section>
  ))
}

function ComponentDetails({
  component,
  machines,
  model,
  run,
}: { component: Component; machines: string[] } & Pick<PanelProps, 'model' | 'run'>) {
  const styles = useStyles2(getStyles)
  const { t } = useTranslation()
  const { slug } = useTenant()
  const live = useTopologyLive()
  const p = (k: string) => t(`runs.topology.panel.${k}`)
  const { key } = component
  const watched = [...model.exporters].find(([, e]) => e.key === key)?.[0]
  const exporter = model.exporters.get(key)
  const scraped = [...model.components, ...model.exporters.values(), ...model.platform].filter(
    (c) => (c.scrape || c.load) && c.machines.some((m) => machines.includes(m))
  )
  // The containers whose lines to read: a program inside another one writes to that one's log.
  const containers = machines.map((m) => containerOf(run.id, m, component.within ?? key))
  return (
    <>
      <KeyValueList
        items={[
          ...(component.image
            ? [{ label: p('image'), value: <CopyText value={component.image} /> }]
            : []),
          ...(component.within
            ? [{ label: p('within'), value: live.nameOf(component.within) }]
            : []),
          ...(component.scrape
            ? [
                {
                  label: p('scrape'),
                  value: <span className={styles.mono}>{component.scrape}</span>,
                },
              ]
            : exporter
              ? [{ label: p('scrape'), value: exporter.key }]
              : []),
        ]}
      />
      <Section title={p('machines')}>
        <States items={machines.map((machine) => ({ name: machine, machine, key }))} />
      </Section>
      {key === AGENT ? (
        <Section title={p('scrapes')}>
          <ul className={styles.list}>
            {scraped.map((c) => (
              <li key={c.key}>
                {live.titleOf(c)}
                <span className={styles.mono}>{c.scrape}</span>
              </li>
            ))}
          </ul>
        </Section>
      ) : watched ? (
        <Section title={p('connectsTo')}>{live.nameOf(watched)}</Section>
      ) : (
        <>
          <Links title={p('connectsTo')} links={model.links.filter((l) => l.from === key)} />
          <Links
            from
            title={p('connectedFrom')}
            links={model.links.filter((l) => l.to === key && l.from !== key)}
          />
        </>
      )}
      <Stack direction="column" gap={1}>
        {key !== AGENT && !component.load && (
          <AppLink
            to="/t/$slug/runs/$id/logs"
            params={{ slug, id: run.id }}
            search={{ container: containers }}
          >
            <Icon name="file-alt" /> {t('runs.topology.actions.logsContainer')}
          </AppLink>
        )}
        <AppLink
          to="/t/$slug/runs/$id/logs"
          params={{ slug, id: run.id }}
          search={{ machine: machines }}
        >
          <Icon name="file-alt" /> {t('runs.topology.actions.logsMachine')}
        </AppLink>
      </Stack>
    </>
  )
}

/** What is selected on the scheme, beside it: the scheme stays in sight. */
export function TopologyPanel({ node, model, overview, run, onShell, onClose }: PanelProps) {
  const styles = useStyles2(getStyles)
  const { t } = useTranslation()
  const live = useTopologyLive()
  const title = node.type === 'card' ? live.titleOf(node.data.component) : node.data.title
  return (
    <aside className={styles.panel} aria-label={title}>
      <div className={styles.head}>
        <h2 className={styles.title}>{title}</h2>
        <IconButton name="times" tooltip={t('runs.topology.panel.close')} onClick={onClose} />
      </div>
      <Stack direction="column" gap={2}>
        {node.type === 'card' ? (
          <ComponentDetails
            component={node.data.component}
            machines={node.data.machines}
            model={model}
            run={run}
          />
        ) : (
          <FrameDetails
            machines={node.data.machines}
            model={model}
            overview={overview}
            run={run}
            onShell={onShell}
          />
        )}
      </Stack>
    </aside>
  )
}
