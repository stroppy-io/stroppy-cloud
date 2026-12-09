import { describe, expect, it } from 'vitest'
import { runCaption } from './run-caption'

const t = (key: string) => `<${key}>`
const pack = { test: 'demo/x@v0/0.1.0/x', closure_sha256: 'sha256:0' }

describe('runCaption', () => {
  it.each([
    ['a failure reason first', { name: 'n', status_reason: 'boom', pack }, 'boom'],
    [
      'the stand operation on the stand it is named after',
      { name: 'lab', stand_op: { stand: 'lab', kind: 'enroll' as const } },
      '<stands.opKind.enroll>',
    ],
    [
      'the stand operation under another name',
      { name: 'Add px-1', stand_op: { stand: 'lab', kind: 'enroll' as const } },
      '<stands.opKind.enroll> · lab',
    ],
    ['the pinned test under a preset name', { name: 'Nightly', pack }, 'demo/x@v0/0.1.0/x'],
    ['nothing when the name is the test', { name: 'demo/x@v0/0.1.0/x', pack }, undefined],
    ['nothing for a bare run', { name: 'n' }, undefined],
  ])('%s', (_, run, want) => {
    expect(runCaption(run, t)).toBe(want)
  })
})
