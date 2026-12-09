import type { Schedule, Schemas } from '@api/types'
import { localTimeZone } from '@helpers/timezones'

export interface ScheduleFormValues {
  name: string
  targetKind: Schedule['target']['kind']
  targetId: string
  cron: string
  timezone: string
  enabled: boolean
  providerId: string
  keep: string
}

export function scheduleFormDefaults(
  s?: Schedule,
  preset?: { kind?: Schedule['target']['kind']; target?: string }
): ScheduleFormValues {
  return {
    name: s?.name ?? '',
    targetKind: s?.target.kind ?? preset?.kind ?? 'preset',
    targetId: s?.target.id ?? preset?.target ?? '',
    cron: s?.cron ?? '0 2 * * *',
    timezone: s?.timezone ?? localTimeZone(),
    enabled: s?.enabled ?? true,
    providerId: s?.overrides?.provider_profile_id ?? '',
    keep: s?.overrides?.keep ?? '',
  }
}

export function toScheduleWrite(v: ScheduleFormValues): Schemas['ScheduleWrite'] {
  const overrides: Schemas['ScheduleOverrides'] = {}
  if (v.providerId) overrides.provider_profile_id = v.providerId
  if (v.keep.trim()) overrides.keep = v.keep.trim()
  return {
    name: v.name.trim().replace(/\s+/g, ' '),
    target: { kind: v.targetKind, id: v.targetId },
    cron: v.cron.trim().replace(/\s+/g, ' '),
    timezone: v.timezone,
    enabled: v.enabled,
    overrides: Object.keys(overrides).length ? overrides : undefined,
  }
}
