import type { Run, Schemas } from '@api/types'
import type { RunLive } from './store'

/** The records of a run as Graphene names them: what stands on a machine carries its labels. */
export function treeOf(run: Run, live: RunLive): Schemas['ResourceTree'] {
  return {
    ref: `run/${run.id}`,
    kind: 'run',
    phase: run.status,
    keep_until: run.keep_until,
    children: live.overview.machines.map((m) => ({
      ref: `k8s/${m.name}`,
      kind: 'k8s.compute.yandex-cloud.jet.crossplane.io/v1alpha1.Instance',
      phase: m.status,
      labels: { machine: m.name, role: m.role },
      children: [
        {
          ref: `agent/${m.name}`,
          kind: 'agent',
          phase: m.presence === 'online' ? 'ready' : 'creating',
          labels: { machine: m.name },
        },
        ...live.overview.components
          .filter((c) => c.machine === m.name)
          .map((c) => ({
            ref: `docker/${c.id}`,
            kind: 'docker',
            phase: c.status,
            labels: { machine: m.name, role: m.role, service: c.engine ?? c.id },
          })),
      ],
    })),
  }
}
