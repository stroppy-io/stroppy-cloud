import { describe, expect, it } from 'vitest'
import { scheduleFormDefaults, toScheduleWrite } from './schedule-form'

describe('schedule targets', () => {
  it('defaults to a package preset without changing an explicit target', () => {
    expect(scheduleFormDefaults().targetKind).toBe('preset')
    expect(scheduleFormDefaults(undefined, { kind: 'matrix', target: 'matrix-id' })).toMatchObject({
      targetKind: 'matrix',
      targetId: 'matrix-id',
    })
  })

  it.each(['preset', 'matrix'] as const)('writes only overrides supported by %s', (targetKind) => {
    const defaults = scheduleFormDefaults(undefined, { kind: targetKind, target: 'target-id' })
    expect(
      toScheduleWrite({
        ...defaults,
        providerId: 'profile-id',
        keep: '2h0m0s',
      })
    ).toMatchObject({
      target: { kind: targetKind, id: 'target-id' },
      overrides: { provider_profile_id: 'profile-id', keep: '2h0m0s' },
    })
    expect(toScheduleWrite(defaults).overrides).toBeUndefined()
  })
})
