import type { Run } from '@api/types'

type ProviderRun = Pick<Run, 'pack' | 'pack_spec' | 'summary'> & {
  snapshot: Pick<Run['snapshot'], 'provider_profile'>
}

export function providerView(run: ProviderRun) {
  const profile = run.snapshot.provider_profile
  const primary = [
    profile.name ?? run.summary?.provider_profile?.name ?? profile.id,
    run.summary?.provider_kind,
  ]
    .filter(Boolean)
    .join(' · ')
  // A package run names the machines its plan creates: role, size, count.
  // A run of the old path carries no sizes any more.
  const sizes = run.pack
    ? (run.pack_spec?.topology?.roles ?? []).flatMap((role) =>
        role.created > 0
          ? [
              `${role.key}:${role.size.toUpperCase()}${role.created > 1 ? ` × ${role.created}` : ''}`,
            ]
          : []
      )
    : []
  const secondary = sizes.join(' · ') || undefined
  return { primary, secondary, title: [primary, secondary].filter(Boolean).join('\n') }
}
