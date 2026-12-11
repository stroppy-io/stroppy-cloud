import { describe, expect, it } from 'vitest'
import { keepActionBlocker } from './run-status'

describe('stand retention actions', () => {
  it.each([
    { canRun: false, kept: true, reason: 'runs.actions.noPermission' },
    { canRun: false, kept: false, reason: 'runs.actions.noPermission' },
    { canRun: true, kept: false, reason: 'runs.keep.notKeptShort' },
    { canRun: true, kept: true, reason: undefined },
  ])(
    'returns $reason for permission $canRun and a kept stand $kept',
    ({ canRun, kept, reason }) => {
      expect(keepActionBlocker({ stand_kept: kept }, canRun)).toBe(reason)
    }
  )
})
