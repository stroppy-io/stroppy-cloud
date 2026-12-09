import type { Run } from '@api/types'

type ProviderRun = Pick<Run, 'pack' | 'pack_spec' | 'summary'> & {
  snapshot: Pick<Run['snapshot'], 'provider_profile' | 'sizes'>
}

export function providerView(run: ProviderRun) {
  const profile = run.snapshot.provider_profile
  const primary = [
    profile.name ?? run.summary?.provider_profile?.name ?? profile.id,
    run.summary?.provider_kind,
  ]
    .filter(Boolean)
    .join(' · ')
  // Borrowed machines are part of the topology, not this provider's demand.
  const sizes = run.pack
    ? (run.pack_spec?.topology?.roles ?? []).flatMap((role) =>
        role.created > 0
          ? [
              `${role.key}:${role.size.toUpperCase()}${role.created > 1 ? ` × ${role.created}` : ''}`,
            ]
          : []
      )
    : Object.entries(run.snapshot.sizes).map(([role, size]) => `${role}:${size.size}`)
  const secondary = sizes.join(' · ') || undefined
  return { primary, secondary, title: [primary, secondary].filter(Boolean).join('\n') }
}
