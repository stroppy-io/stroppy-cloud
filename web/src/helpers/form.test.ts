import { ApiError } from '@api/errors'
import { i18n } from '@lib/i18n'
import { afterAll, beforeAll, describe, expect, it } from 'vitest'
import { formSays, serverErrors } from './form'

const rule = (path: string, id: string) => ({
  path,
  code: 'ERROR_CODE_RULE_VIOLATED',
  rule_id: id,
  message: `rule ${id}`,
  severity: 'ERROR' as const,
})
const texts = new Map([
  ['rules.replication_needs_replica', 'This replication mode needs at least one replica'],
])

describe('serverErrors', () => {
  const initial = i18n.language
  beforeAll(() => i18n.changeLanguage('en'))
  afterAll(() => i18n.changeLanguage(initial))

  it('says a rule of the whole form in the package words, and nothing on a field', () => {
    const e = new ApiError({
      status: 422,
      code: 'invalid',
      reason: 'pack_inputs_invalid',
      detail: 'package inputs are invalid',
      validation: { errors: [rule('replication_needs_replica', 'replication_needs_replica')] },
    })

    expect(serverErrors(e, '', texts)).toEqual({
      form: 'This replication mode needs at least one replica',
      fields: {},
      rules: ['This replication mode needs at least one replica'],
    })
  })

  it('separates the words of two rules with a sentence break', () => {
    const e = new ApiError({
      status: 422,
      code: 'invalid',
      validation: {
        errors: [
          rule('replication_needs_replica', 'replication_needs_replica'),
          rule('acks_exceed_replicas', 'acks_exceed_replicas'),
        ],
      },
    })
    const said = serverErrors(e, '', texts)

    expect(said.rules[1]).toBe('The value fails a check')
    expect(said.form).toBe(
      'This replication mode needs at least one replica. The value fails a check'
    )
  })

  it('puts a field fault on the field and leaves the form unsaid', () => {
    const e = new ApiError({
      status: 422,
      code: 'invalid',
      validation: {
        errors: [
          {
            path: 'replicas',
            code: 'ERROR_CODE_GTE_VIOLATED',
            constraint: 'gte',
            message: 'must be >= 1',
            severity: 'ERROR',
          },
        ],
      },
    })
    const said = serverErrors(e, '', texts)

    expect(said.rules).toEqual([])
    expect(said.form).toBeUndefined()
    expect(said.fields.replicas).toBeTruthy()
  })

  it('falls to the reason of a failure the form cannot explain', () => {
    const e = new ApiError({
      status: 422,
      code: 'invalid',
      reason: 'package_launch_refused',
      detail: 'count five builds no stand',
      params: { message: 'count five builds no stand' },
    })

    expect(serverErrors(e, '', texts)).toEqual({
      form: 'The package refuses this launch: count five builds no stand',
      fields: {},
      rules: [],
    })
  })

  it('says a refusal the package declared in its words, filled with what is known', () => {
    const e = new ApiError({
      status: 422,
      code: 'invalid',
      reason: 'pack_start_refused',
      detail: 'test refused the bound stand',
      refusals: [
        {
          key: 'tier_needs_machines',
          params: { replication_factor: '2', per_machine: '2', machines: '1' },
        },
      ],
    })
    const words = new Map([
      [
        'refusals.tier_needs_machines',
        'A tier keeps each replica set on {replication_factor} machines, and the launch has {machines}',
      ],
    ])

    expect(serverErrors(e, '', words)).toEqual({
      form: 'A tier keeps each replica set on 2 machines, and the launch has 1',
      fields: {},
      rules: ['A tier keeps each replica set on 2 machines, and the launch has 1'],
    })
  })

  it('puts a refusal of one input on that input, in the package words', () => {
    const e = new ApiError({
      status: 422,
      code: 'invalid',
      reason: 'pack_start_refused',
      refusals: [{ key: 'ineligible_scale', field: 'scale_factor' }],
    })
    const words = new Map([
      ['refusals.ineligible_scale', 'This mode takes a standard scale factor'],
    ])
    const said = serverErrors(e, '', words)

    expect(said.fields.scale_factor).toBe('This mode takes a standard scale factor')
    expect(said.rules).toEqual([])
    expect(said.form).toBeUndefined()
  })

  it('falls to the reason when the package has no word for its refusal', () => {
    const e = new ApiError({
      status: 422,
      code: 'invalid',
      reason: 'pack_start_refused',
      refusals: [{ key: 'nobody_wrote_me' }],
    })

    expect(serverErrors(e, '', texts).rules).toEqual(['The test cannot start with these settings'])
  })

  it('keeps a failure that is not an API error as its own message', () => {
    expect(serverErrors(new Error('network down'), 'fallback', texts)).toEqual({
      form: 'network down',
      fields: {},
      rules: [],
    })
  })
})

describe('formSays', () => {
  it('is false when nothing of the failure is shown by the form itself', () => {
    expect(formSays(undefined)).toBe(false)
    expect(formSays({ form: 'Offline', fields: {}, rules: [] })).toBe(false)
  })

  it('is true for a rule of the whole form', () => {
    expect(formSays({ form: 'A rule', fields: {}, rules: ['A rule'] })).toBe(true)
  })

  it('is true for a fault of a field', () => {
    expect(formSays({ fields: { replicas: 'Must be 1 or more' }, rules: [] })).toBe(true)
  })
})
