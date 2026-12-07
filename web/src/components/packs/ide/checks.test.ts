import { packCheckCodeValues } from '@api/enums'
import { i18n } from '@lib/i18n'
import { describe, expect, it } from 'vitest'
import { checkText, localizeDiagnostic } from './checks'

const en = i18n.getFixedT('en')
const ru = i18n.getFixedT('ru')

describe('checkText', () => {
  it('names the kind, the key and the place of a bad key', () => {
    expect(checkText(en, 'key_invalid', { kind: 'role', key: 'Db' }, 'x')).toBe(
      'The role key "Db" must match [a-z][a-z0-9_]*'
    )
    expect(checkText(en, 'key_invalid', { key: 'x' }, 'x')).toBe(
      'The test\'s key "x" is already an input\'s key'
    )
    expect(
      checkText(en, 'key_duplicate', { kind: 'step', key: 'run', first: 'tpcc.star:12' }, '')
    ).toBe('The step key "run" is already declared at tpcc.star:12')
    expect(checkText(ru, 'key_reserved', { kind: 'role', key: 'env' }, '')).toBe(
      'Ключ role "env" зарезервирован за стендом (env, machines, links)'
    )
  })

  it('reads the variable naming warning in words', () => {
    const text = checkText(
      en,
      'name_key_mismatch',
      { kind: 'service', name: 'primary', key: 'postgres' },
      'variable primary is the service with key "postgres": ...'
    )
    expect(text).toBe(
      'The variable primary is the service with the key "postgres": name it after the key (a kind prefix is fine, s_load for load)'
    )
  })

  it('tells the two shapes of not_in_test and params_mismatch apart by their params', () => {
    expect(
      checkText(en, 'not_in_test', { kind: 'measure', name: 'tps', param: 'measures' }, '')
    ).toBe('The measure tps is referenced but not passed to test(measures)')
    expect(checkText(en, 'not_in_test', { kind: 'role', name: 'db' }, '')).toBe(
      'The role db is referenced but not returned by stand'
    )
    expect(checkText(en, 'params_mismatch', { missing: 'a, b', extra: '' }, '')).toBe(
      'Parameters differ from the declaration: a, b not given'
    )
    expect(checkText(en, 'params_mismatch', { missing: '', extra: 'c' }, '')).toBe(
      'Parameters differ from the declaration: c not declared'
    )
    expect(checkText(en, 'params_mismatch', { missing: 'a', extra: 'c' }, '')).toBe(
      'Parameters differ from the declaration: a not given, c not declared'
    )
    expect(checkText(en, 'params_mismatch', { lang: 'ru', key: 'tests.x' }, 'mismatch')).toBe(
      'The placeholders of the text tests.x (ru) differ from its parameters'
    )
  })

  it('names the scope of an unknown field', () => {
    expect(checkText(en, 'field_unknown', { scope: 'inputs', field: 'warehouses' }, '')).toBe(
      'The input "warehouses" is not declared (i.warehouses)'
    )
    expect(checkText(en, 'field_unknown', { scope: 'stand', field: 'db' }, '')).toBe(
      'st.db is not declared by stand (roles, services, jobs, env, machines, links)'
    )
    expect(checkText(en, 'field_unknown', { scope: 'env', field: 'cloud' }, '')).toBe(
      'env.cloud is not a profile field (provider, profile, region, disk_classes)'
    )
  })

  it('shows the tool detail after the text, its first line only', () => {
    expect(checkText(en, 'evaluation_failed', undefined, 'undefined: x\nbacktrace')).toBe(
      'The package failed to evaluate: undefined: x'
    )
    expect(checkText(ru, 'test_failed', undefined, 'test_ok: != 1')).toBe(
      'Тест пакета не прошёл: test_ok: != 1'
    )
    expect(checkText(en, 'query_invalid', { expr: 'up' }, 'MetricsQL: unexpected token')).toBe(
      'The expression does not parse: MetricsQL: unexpected token'
    )
  })

  it('names why a logs query stayed unchecked, with the cause', () => {
    expect(
      checkText(
        en,
        'query_invalid',
        { expr: 'x', unchecked: 'victorialogs_unreachable' },
        'logs query was not validated: fetch failed'
      )
    ).toBe('The logs query was not checked: VictoriaLogs is unreachable (fetch failed)')
    expect(
      checkText(
        ru,
        'query_invalid',
        { expr: 'x', unchecked: 'no_victorialogs' },
        'logs query was not validated: no VictoriaLogs is configured'
      )
    ).toBe('Запрос логов не проверен: VictoriaLogs не настроен (no VictoriaLogs is configured)')
  })

  it('falls back to the message for a code it does not know', () => {
    expect(checkText(en, 'future_code', undefined, 'something new')).toBe('something new')
  })

  it.each(packCheckCodeValues)('has text in both languages for %s', (code) => {
    for (const t of [en, ru]) {
      const text = checkText(t, code, { kind: 'role', key: 'k', name: 'n', first: 'f' }, 'detail')
      expect(text).not.toContain('packs.checks')
      expect(text.length).toBeGreaterThan(0)
    }
  })
})

describe('localizeDiagnostic', () => {
  it('rewrites a check finding from its code and data', () => {
    const diagnostic = {
      code: 'text_missing',
      message: 'no ru text for "tests.x"',
      data: { code: 'text_missing', params: { lang: 'ru', key: 'tests.x' } },
    }
    localizeDiagnostic(en, diagnostic)
    expect(diagnostic.message).toBe('No ru text for tests.x')
  })

  it('leaves a diagnostic without a check code alone', () => {
    const diagnostic = { message: 'plain', data: undefined }
    localizeDiagnostic(en, diagnostic)
    expect(diagnostic.message).toBe('plain')
  })
})
