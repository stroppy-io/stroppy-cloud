import type { RunOverview, Schemas } from '@api/types'

// What the topology draws, told apart from how it is drawn: the roles with their machines, the
// components on them and who talks to whom. It comes from the plan the run was launched with; a run
// older than the plan's components is read from what it deployed.

type Plan = Schemas['PackRunTopology']
type Tree = Schemas['ResourceTree']

export type State = 'pending' | 'creating' | 'ready' | 'failed' | 'offline' | 'deleting' | 'deleted'

export interface Role {
  key: string
  machines: string[]
  vcpu?: number
  ramGb?: number
  disks: { key: string; gb: number; type?: string }[]
}

export interface Component {
  key: string
  machines: string[]
  image?: string
  ports: number[]
  scrape?: string
  /** The component whose container runs this program. */
  within?: string
  /** The load generator of its role: no service of the stand. */
  load?: boolean
}

export interface Link {
  from: string
  to: string
  protocol: string
  port?: number
  label?: string
  local: boolean
}

export interface TopologyModel {
  roles: Role[]
  components: Component[]
  /** The exporter of a component, by the component's key. */
  exporters: Map<string, Component>
  /** What the platform puts on every machine. */
  platform: Component[]
  links: Link[]
}

/** The agent on every machine: no container, so the plan does not list it. */
export const AGENT = 'graphene-agent'

const WORST: State[] = ['failed', 'offline', 'creating', 'deleting', 'pending', 'deleted', 'ready']

export const worstOf = (states: State[]): State => WORST.find((s) => states.includes(s)) ?? 'ready'

/** What the overview saw running: the scheme of a run whose plan names no components. */
type Deployed = Pick<RunOverview, 'run_id' | 'machines' | 'components'>

function rolesOf(plan: Plan | undefined, overview: Deployed): Role[] {
  if (plan?.roles.some((r) => r.machines?.length))
    return plan.roles
      .filter((r) => r.machines?.length)
      .map((r) => ({
        key: r.key,
        machines: r.machines ?? [],
        vcpu: r.vcpu,
        ramGb: r.ram_gb,
        disks: r.disks ?? [],
      }))
  return [...new Set(overview.machines.map((m) => m.role))].map((key) => {
    const own = overview.machines.filter((m) => m.role === key)
    return {
      key,
      machines: own.map((m) => m.name).sort((a, b) => a.localeCompare(b, 'en', { numeric: true })),
      vcpu: own[0]?.vcpu,
      ramGb: own[0]?.ram_gb,
      disks: [],
    }
  })
}

/** The name of a component's container on a machine, as the pipeline names it. */
export const containerOf = (runId: string, machine: string, key: string): string =>
  `${runId}-${machine}-${key}`

function deployedComponents(overview: Deployed): Component[] {
  const out = new Map<string, Component>()
  for (const c of overview.components) {
    const prefix = containerOf(overview.run_id, c.machine, '')
    const key = c.id.startsWith(prefix) ? c.id.slice(prefix.length) : c.id
    const known = out.get(key)
    if (known) known.machines.push(c.machine)
    else out.set(key, { key, machines: [c.machine], image: c.image, ports: [], scrape: c.scrape })
  }
  return [...out.values()]
}

export function topologyModel(plan: Plan | undefined, overview: Deployed): TopologyModel {
  const roles = rolesOf(plan, overview)
  const planned = plan?.components ?? []
  const all: Component[] = planned.length
    ? planned.map((c) => ({ ...c, ports: c.ports ?? [] }))
    : deployedComponents(overview)
  const platformKeys = new Set(planned.filter((c) => c.platform).map((c) => c.key))
  const services = all.filter((c) => !platformKeys.has(c.key))

  // The load comes from a role, not from a service: it stands on the role's first machine.
  const loads: Component[] = (plan?.roles ?? []).flatMap((r) => {
    const first = r.machines?.[0]
    return r.load && first ? [{ key: r.key, machines: [first], ports: [], load: true }] : []
  })
  const drawn = [...loads, ...services]
  const byKey = new Map(drawn.map((c) => [c.key, c] as const))

  // An end that is a role and not a load is what stands on it; a job is a preparation, not drawn.
  const endOf = (key: string): Component | undefined => {
    const named = byKey.get(key)
    if (named) return named
    const machines = roles.find((r) => r.key === key)?.machines ?? []
    return services.find((c) => machines.includes(c.machines[0] ?? ''))
  }
  const links = (plan?.links ?? []).flatMap((l): Link[] => {
    const from = endOf(l.from)
    const to = endOf(l.to)
    if (!from || !to) return []
    return [
      {
        from: from.key,
        to: to.key,
        protocol: l.protocol ?? 'tcp',
        port: l.port ?? to.ports[0],
        label: l.label,
        local: l.local ?? false,
      },
    ]
  })

  // An exporter only reads the one component beside it, and nobody talks to it.
  const exporters = new Map<string, Component>()
  for (const c of services) {
    const out = links.filter((l) => l.from === c.key)
    const only = out.length === 1 ? out[0] : undefined
    if (!only?.local || !c.scrape || only.to === c.key || exporters.has(only.to)) continue
    if (c.within || links.some((l) => l.to === c.key)) continue
    exporters.set(only.to, c)
  }
  const exporterKeys = new Set([...exporters.values()].map((c) => c.key))

  return {
    roles,
    components: drawn.filter((c) => !exporterKeys.has(c.key)),
    exporters,
    platform: all.filter((c) => platformKeys.has(c.key)),
    links: links.filter((l) => !exporterKeys.has(l.from)),
  }
}

/** The state of what stands on a machine: a component, the agent, or the machine itself. */
export type StateOf = (machine: string, key?: string) => State

const STATES: readonly State[] = ['creating', 'ready', 'failed', 'deleting', 'deleted']
const stateNamed = (phase: string | undefined): State =>
  STATES.find((s) => s === phase) ?? 'pending'

/**
 * The live states: the records of the run by their labels, the machines by the overview. What has no
 * record yet waits; once the run is over and its stand is gone, it is gone too.
 */
export function statesOf(
  model: TopologyModel,
  overview: RunOverview,
  tree: Tree | undefined,
  standUp: boolean
): StateOf {
  const known = new Map<string, State>()
  const at = (machine: string, key: string) => `${machine}/${key}`
  for (const c of overview.components) {
    const prefix = containerOf(overview.run_id, c.machine, '')
    if (c.id.startsWith(prefix))
      known.set(at(c.machine, c.id.slice(prefix.length)), stateNamed(c.status))
  }
  const walk = (node: Tree) => {
    const { machine, service } = node.labels ?? {}
    if (machine && service) known.set(at(machine, service), stateNamed(node.phase))
    else if (machine && /agent$/i.test(node.kind))
      known.set(at(machine, AGENT), stateNamed(node.phase))
    for (const child of node.children ?? []) walk(child)
  }
  if (tree) walk(tree)

  const machines = new Map(overview.machines.map((m) => [m.name, m] as const))
  const within = new Map(model.components.map((c) => [c.key, c.within] as const))
  const loads = new Set(model.components.filter((c) => c.load).map((c) => c.key))
  const workload = overview.phases.find((p) => p.id === 'workload')?.status

  return (machine, key) => {
    if (!standUp) return 'deleted'
    const m = machines.get(machine)
    if (key === undefined) return m ? stateNamed(m.status) : 'pending'
    // A machine whose agent is silent says nothing about what runs on it.
    if (m && (m.presence === 'offline' || m.presence === 'stale')) return 'offline'
    if (loads.has(key)) {
      if (workload === 'failed') return 'failed'
      return workload === 'running' || workload === 'completed' ? 'ready' : 'pending'
    }
    if (key === AGENT) return known.get(at(machine, key)) ?? (m ? stateNamed(m.status) : 'pending')
    return known.get(at(machine, within.get(key) ?? key)) ?? 'pending'
  }
}
