import type { Run } from '@api/types'
import type { TFunction } from 'i18next'
import { machineShape } from './machine'

type ProviderRun = Pick<Run, 'pack' | 'pack_spec' | 'summary'> & {
  snapshot: Pick<Run['snapshot'], 'provider_profile'>
}

export function providerView(t: TFunction, run: ProviderRun) {
  const profile = run.snapshot.provider_profile
  const primary = [
    profile.name ?? run.summary?.provider_profile?.name ?? profile.id,
    run.summary?.provider_kind,
  ]
    .filter(Boolean)
    .join(' · ')
  // A package run names the machines its plan creates: role, machine, count.
  // A run of the old path carries no machines.
  const machines = run.pack
    ? (run.pack_spec?.topology?.roles ?? []).flatMap((role) => {
        const shape = machineShape(t, role)
        return role.created > 0 && shape
          ? [`${role.key}: ${shape}${role.created > 1 ? ` × ${role.created}` : ''}`]
          : []
      })
    : []
  const secondary = machines.join(' · ') || undefined
  return { primary, secondary, title: [primary, secondary].filter(Boolean).join('\n') }
}
