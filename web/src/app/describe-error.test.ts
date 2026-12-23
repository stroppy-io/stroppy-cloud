import { ApiError, NetworkError } from '@api/errors'
import { i18n } from '@lib/i18n'
import { afterAll, beforeAll, describe, expect, it } from 'vitest'
import { describeError } from './describe-error'

describe('describeError', () => {
  const initial = i18n.language
  beforeAll(() => i18n.changeLanguage('en'))
  afterAll(() => i18n.changeLanguage(initial))

  it('titles a failure by its reason, never by the server title, and drops the English detail', () => {
    const e = new ApiError({
      status: 422,
      code: 'invalid',
      title: 'Invalid request',
      detail: 'test refused the bound stand',
      reason: 'pack_start_refused',
      request_id: 'rid-1',
    })

    expect(describeError(e)).toEqual({
      title: 'The test cannot start with these settings',
      detail: undefined,
      issues: [],
      requestId: 'rid-1',
      status: 422,
    })
  })

  it('titles a failure without a reason by its code and keeps the English detail', () => {
    const e = new ApiError({
      status: 409,
      code: 'odd_code',
      title: 'Conflict',
      detail: 'the run is already finished',
    })

    expect(describeError(e)).toEqual({
      title: 'Not possible in the current state',
      detail: 'the run is already finished',
      issues: [],
      requestId: undefined,
      status: 409,
    })
  })

  it('says the words of the declared refusals first, in the package texts, before field faults', () => {
    const e = new ApiError({
      status: 422,
      code: 'invalid',
      reason: 'pack_start_refused',
      refusals: [
        { key: 'tier_needs_machines', params: { replication_factor: '2', machines: '1' } },
        { key: 'ineligible_scale', field: 'scale_factor' },
        { key: 'nobody_wrote_me' },
      ],
      validation: {
        errors: [
          {
            path: 'runs[0].vus',
            code: 'ERROR_CODE_GTE_VIOLATED',
            constraint: 'gte',
            message: 'must be >= 1',
            severity: 'ERROR',
          },
        ],
      },
    })
    const texts = new Map([
      [
        'refusals.tier_needs_machines',
        'A tier keeps each replica set on {replication_factor} machines, and the launch has {machines}',
      ],
      ['refusals.ineligible_scale', 'This mode takes a standard scale factor'],
    ])

    expect(describeError(e, texts).issues).toEqual([
      'A tier keeps each replica set on 2 machines, and the launch has 1',
      'This mode takes a standard scale factor',
      'runs[0].vus: At least 1',
    ])
  })

  it('keeps a refusal without a word out: the reason alone is said', () => {
    const e = new ApiError({
      status: 422,
      code: 'invalid',
      reason: 'pack_start_refused',
      refusals: [{ key: 'nobody_wrote_me' }],
    })

    expect(describeError(e, new Map()).issues).toEqual([])
  })

  it('names a network failure, a foreign error and a plain string', () => {
    expect(describeError(new NetworkError(new TypeError('fetch failed'))).title).toBe(
      'Network error. Check the connection'
    )
    expect(describeError(new TypeError('e is undefined')).title).toBe('Something went wrong')
    expect(describeError(new Error('boom'))).toEqual({
      title: 'Something went wrong',
      detail: 'boom',
      issues: [],
    })
    expect(describeError('plain').title).toBe('plain')
    expect(describeError(undefined).title).toBe('Something went wrong')
  })
})
