import { i18n } from '@lib/i18n'
import { afterAll, beforeAll, describe, expect, it } from 'vitest'
import { issueText, validationIssues } from './errors'

describe('issueText', () => {
  const initial = i18n.language
  beforeAll(() => i18n.changeLanguage('en'))
  afterAll(() => i18n.changeLanguage(initial))

  it('takes the number of a list bound, not the last word', () => {
    expect(
      issueText({
        path: 'zones',
        code: 'ERROR_CODE_MIN_ITEMS_VIOLATED',
        constraint: 'min_items',
        message: 'must have at least 3 items',
        severity: 'ERROR',
      })
    ).toBe('At least 3 items')
  })

  it('keeps a string bound whole', () => {
    expect(
      issueText({
        path: 'image',
        code: 'ERROR_CODE_PREFIX_MISMATCH',
        constraint: 'prefix',
        message: 'must start with "v2"',
        severity: 'ERROR',
      })
    ).toBe('Must start with v2')
  })
})

describe('validationIssues', () => {
  const rule = (path: string, id: string) => ({
    path,
    code: 'ERROR_CODE_RULE_VIOLATED',
    rule_id: id,
    message: `rule ${id}`,
    severity: 'ERROR' as const,
  })
  const texts = new Map([
    ['rules.sync_le_replicas', 'Synchronous replicas cannot be more than the replicas'],
    ['rules.constant_vus_needs_duration', 'A constant-vus run needs a duration'],
  ])

  it('names a rule of the whole form by its word, not by an id no field carries', () => {
    expect(
      validationIssues({ errors: [rule('sync_le_replicas', 'sync_le_replicas')] }, texts)
    ).toEqual({
      fields: {},
      rules: ['Synchronous replicas cannot be more than the replicas'],
    })
  })

  it('puts a rule of one field on that field, with its word', () => {
    expect(
      validationIssues({ errors: [rule('runs[0]', 'constant_vus_needs_duration')] }, texts)
    ).toEqual({
      fields: { 'runs[0]': 'A constant-vus run needs a duration' },
      rules: [],
    })
  })

  it('falls back to the generic check text when the package has no word for the rule', () => {
    expect(validationIssues({ errors: [rule('runs', 'nobody_wrote_me')] }, texts)).toEqual({
      fields: { runs: 'The value fails a check' },
      rules: [],
    })
  })

  it('leaves an ordinary check to its own text and skips warnings', () => {
    expect(
      validationIssues(
        {
          errors: [
            {
              path: 'zones',
              code: 'ERROR_CODE_MIN_ITEMS_VIOLATED',
              constraint: 'min_items',
              message: 'must have at least 3 items',
              severity: 'ERROR',
            },
            {
              path: 'quiet',
              code: 'ERROR_CODE_RULE_VIOLATED',
              rule_id: 'quiet',
              message: 'rule quiet',
              severity: 'WARNING',
            },
          ],
        },
        texts
      )
    ).toEqual({ fields: { zones: 'At least 3 items' }, rules: [] })
  })
})
