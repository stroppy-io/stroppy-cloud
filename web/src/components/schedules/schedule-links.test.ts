import { describe, expect, it } from 'vitest'
import { scheduleRunLink, scheduleTargetLink } from './schedule-links'

const params = { slug: 'demo', id: 'test-id' }

describe('scheduled destinations', () => {
  it.each([
    ['preset', '/t/$slug/presets/$id'],
    ['matrix', '/t/$slug/matrices/$id'],
  ] as const)('links to the %s definition', (kind, to) => {
    expect(scheduleTargetLink(params.slug, { kind, id: params.id })).toEqual({ to, params })
  })

  it.each([
    ['run', '/t/$slug/runs/$id'],
    ['matrix_run', '/t/$slug/matrix-runs/$id'],
  ] as const)('links to the %s execution', (kind, to) => {
    expect(scheduleRunLink(params.slug, { kind, id: params.id })).toEqual({ to, params })
  })
})
