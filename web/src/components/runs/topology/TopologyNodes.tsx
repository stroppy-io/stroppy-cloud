import { css, cx } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import { Checkbox, useStyles2 } from '@grafana/ui'
import { formatNumber } from '@helpers/format'
import { Handle, type NodeProps, Position } from '@xyflow/react'
import type { TFunction } from 'i18next'
import { memo } from 'react'
import { useTranslation } from 'react-i18next'
import { useTopologyLive } from './context'
import type { TopoNode } from './layout'
import type { Role } from './model'
import { StateDot, stateText } from './StateDot'
import { imageText } from './software'

const getStyles = (theme: GrafanaTheme2) => {
  const oneLine = { overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' } as const
  const box = {
    boxSizing: 'border-box',
    width: '100%',
    height: '100%',
    borderRadius: theme.shape.radius.default,
  } as const
  return {
    handle: css({ '&&': { opacity: 0, pointerEvents: 'none' } }),
    // The dot and the name stand on the same two verticals here and in the cards.
    frame: css({
      ...box,
      padding: '12px 16px 0 23px',
      background: theme.colors.background.primary,
      border: `1px solid ${theme.colors.border.medium}`,
      fontSize: theme.typography.bodySmall.fontSize,
      lineHeight: '16px',
      color: theme.colors.text.secondary,
      '& p': { margin: '0 0 0 16px', ...oneLine },
    }),
    head: css({ display: 'flex', alignItems: 'center', gap: theme.spacing(1), height: 20 }),
    title: css({
      all: 'unset',
      flex: 1,
      minWidth: 0,
      ...oneLine,
      cursor: 'pointer',
      pointerEvents: 'all',
      fontSize: theme.typography.body.fontSize,
      fontWeight: theme.typography.fontWeightMedium,
      color: theme.colors.text.primary,
      '&:hover': { color: theme.colors.text.link },
      '&:focus-visible': { outline: `2px solid ${theme.colors.primary.border}` },
    }),
    every: css({ pointerEvents: 'all', fontSize: theme.typography.bodySmall.fontSize }),
    selected: css({ outline: `2px solid ${theme.colors.primary.border}` }),
    dimmed: css({ opacity: 0.25 }),
    card: css({
      all: 'unset',
      ...box,
      display: 'flex',
      flexDirection: 'column',
      justifyContent: 'center',
      padding: '0 8px 0 7px',
      cursor: 'pointer',
      pointerEvents: 'all',
      background: theme.colors.background.secondary,
      border: `1px solid ${theme.colors.border.medium}`,
      fontSize: theme.typography.bodySmall.fontSize,
      lineHeight: '18px',
      color: theme.colors.text.secondary,
      '&:hover': { borderColor: theme.colors.border.strong },
      '&:focus-visible': { outline: `2px solid ${theme.colors.primary.border}` },
    }),
    tinted: css({
      borderColor: 'color-mix(in srgb, var(--hue) 55%, transparent)',
      background: `color-mix(in srgb, var(--hue) 13%, ${theme.colors.background.primary})`,
      boxShadow: 'inset 4px 0 0 var(--hue)',
    }),
    exporter: css({
      borderStyle: 'dashed',
      borderColor: 'color-mix(in srgb, var(--hue) 55%, transparent)',
    }),
    row: css({ display: 'flex', alignItems: 'center', gap: theme.spacing(1) }),
    second: css({ paddingLeft: 16 }),
    name: css({
      flex: 1,
      minWidth: 0,
      ...oneLine,
      fontWeight: theme.typography.fontWeightMedium,
      color: theme.colors.text.primary,
    }),
    mono: css({ fontFamily: theme.typography.fontFamilyMonospace, whiteSpace: 'nowrap' }),
    image: css({ flex: 1, minWidth: 0, ...oneLine }),
    say: css({ whiteSpace: 'nowrap', color: theme.colors.text.primary }),
    bus: css({
      ...box,
      borderRadius: 12,
      border: '1px solid var(--hue)',
      background: theme.colors.background.secondary,
      color: theme.colors.text.primary,
      fontSize: theme.typography.bodySmall.fontSize,
      lineHeight: '22px',
      textAlign: 'center',
      whiteSpace: 'nowrap',
    }),
    servers: css({
      ...box,
      padding: '8px 16px',
      background: theme.colors.background.primary,
      border: `1px solid ${theme.colors.primary.border}`,
      fontWeight: theme.typography.fontWeightMedium,
    }),
    server: css({
      ...box,
      display: 'flex',
      alignItems: 'center',
      padding: '0 12px',
      background: theme.colors.background.secondary,
      border: `1px solid ${theme.colors.border.medium}`,
      fontWeight: theme.typography.fontWeightMedium,
      whiteSpace: 'nowrap',
    }),
  }
}

// The lines are drawn from measured points; React Flow only asks that both ends have a handle.
function Ends({ className }: { className: string }) {
  return (
    <>
      <Handle type="target" position={Position.Left} className={className} />
      <Handle type="source" position={Position.Right} className={className} />
    </>
  )
}

/** The disks of a role's machine: alike ones are counted. */
export function disksText(t: TFunction, role: Role): string {
  const kinds = new Map<string, { count: number; gb: string; type: string }>()
  for (const d of role.disks) {
    const gb = formatNumber(d.gb)
    const key = `${gb}/${d.type ?? ''}`
    const known = kinds.get(key)
    if (known) known.count++
    else kinds.set(key, { count: 1, gb, type: d.type ?? '' })
  }
  return [...kinds.values()].map((k) => t('runs.topology.disk', k).trim()).join(', ')
}

type Of<T extends TopoNode['type']> = NodeProps<Extract<TopoNode, { type?: T }>>

export const FrameNode = memo(function FrameNode({ id, data }: Of<'frame'>) {
  const styles = useStyles2(getStyles)
  const { t } = useTranslation()
  const live = useTopologyLive()
  const { role, machines, open } = data
  const states = live.states(machines)
  const first = role.machines.length > 1 && machines[0] === role.machines[0]
  return (
    <div className={cx(styles.frame, live.selected === id && styles.selected)}>
      <Ends className={styles.handle} />
      <div className={styles.head}>
        <StateDot states={states} />
        <button type="button" className={styles.title} onClick={() => live.select(id)}>
          {machines.length > 1 ? `${data.title} ×${machines.length}` : data.title}
        </button>
        <span className={styles.say}>{stateText(t, states)}</span>
        {first && (
          <Checkbox
            className={styles.every}
            value={open}
            label={t('runs.topology.every')}
            onChange={() => live.toggleRole(role.key)}
          />
        )}
      </div>
      {role.vcpu !== undefined && role.ramGb !== undefined && (
        <p>{t('common.machineShape', { vcpu: role.vcpu, ram: formatNumber(role.ramGb) })}</p>
      )}
      {role.disks.length > 0 && <p>{disksText(t, role)}</p>}
    </div>
  )
})

export const CardNode = memo(function CardNode({ id, data }: Of<'card'>) {
  const styles = useStyles2(getStyles)
  const { t } = useTranslation()
  const live = useTopologyLive()
  const { component, machines, role } = data
  const states = live.states(machines, component.key)
  const state = stateText(t, states)
  // A folded role says where a component stands when that is not on all of its machines.
  const partly = !data.open && machines.length < role.machines.length
  const where =
    partly && machines.length === 1
      ? t('runs.topology.onlyOn', { machine: machines[0] })
      : partly
        ? t('runs.topology.onSome', { count: machines.length, total: role.machines.length })
        : ''
  const image = imageText(component)
  const ports = data.ports.map((p) => `:${p}`).join(' ')
  const hue = data.platform ? undefined : live.colourOf(component.key)
  return (
    <button
      type="button"
      className={cx(
        styles.card,
        hue && (data.exporter ? styles.exporter : styles.tinted),
        live.selected === id && styles.selected,
        live.cardDimmed(component.key) && styles.dimmed
      )}
      style={hue ? { ['--hue' as string]: hue } : undefined}
      onClick={() => live.select(id)}
    >
      <Ends className={styles.handle} />
      <span className={styles.row}>
        <StateDot states={states} />
        <span className={styles.name}>{live.titleOf(component)}</span>
        {!image && <span className={styles.say}>{state || where}</span>}
        <span className={styles.mono}>{ports}</span>
      </span>
      {image && !component.within && (
        <span className={cx(styles.row, styles.second)}>
          <span className={cx(styles.mono, styles.image)}>{image}</span>
          <span className={styles.say}>{state || where}</span>
        </span>
      )}
    </button>
  )
})

export const BusNode = memo(function BusNode({ data }: Of<'bus'>) {
  const styles = useStyles2(getStyles)
  const live = useTopologyLive()
  return (
    <div
      className={cx(styles.bus, live.lineDimmed(data.keys) && styles.dimmed)}
      style={{ ['--hue' as string]: live.colourOf(data.to) }}
    >
      <Ends className={styles.handle} />
      {data.text}
    </div>
  )
})

export const ServerNode = memo(function ServerNode({ data }: Of<'server'>) {
  const styles = useStyles2(getStyles)
  return (
    <div className={styles.server}>
      <Ends className={styles.handle} />
      {data.title}
    </div>
  )
})

export const ServersNode = memo(function ServersNode() {
  const styles = useStyles2(getStyles)
  const { t } = useTranslation()
  return <div className={styles.servers}>{t('runs.topology.servers')}</div>
})

export const topologyNodeTypes = {
  frame: FrameNode,
  card: CardNode,
  bus: BusNode,
  server: ServerNode,
  servers: ServersNode,
}
