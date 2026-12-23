import type { Schemas } from '@api/types'
import { describe, expect, it } from 'vitest'
import { cardInputs, inputRows, requiresRun } from './card'

const inputs: Schemas['PackInput'][] = [
  { key: 'enabled', kind: 'bool', default: false },
  { key: 'replicas', kind: 'int', default: 0 },
  { key: 'version', kind: 'choice', default: '17' },
  { key: 'length', kind: 'duration', default: '10m0s' },
  { key: 'nickname', kind: 'string', default: '' },
  { key: 'token', kind: 'string', default: 'private fixture' },
  { key: 'machine', kind: 'string' },
]
const fields = inputs.map((i) => ({ name: i.key, secret: i.key === 'token' }))
const texts = new Map([
  ['inputs.replicas', 'Реплики'],
  ['inputs.version.17', 'PostgreSQL 17'],
])
const words = { texts, yes: 'Да', no: 'Нет' }

describe('published input defaults', () => {
  it('shows the declaration order and keeps false, zero, empty and absent distinct', () => {
    const rows = inputRows(cardInputs(inputs, { fields }, words), texts)
    expect(rows.map((r) => r.value)).toEqual([
      'Нет',
      '0',
      'PostgreSQL 17',
      '10m',
      '""',
      '••••',
      '—',
    ])
    expect(rows[1].label).toBe('Реплики')
    expect(JSON.stringify(rows)).not.toContain('private fixture')
  })
  it('uses the explicit sidebar order and never invents an undeclared value', () => {
    expect(
      inputRows(cardInputs(inputs, { fields }, words), texts, ['replicas', 'enabled', 'unknown'])
    ).toEqual([
      { label: 'Реплики', value: '0' },
      { label: 'enabled', value: 'Нет' },
      { label: 'unknown', value: '—' },
    ])
  })
  it.each([
    undefined,
    {},
    { fields: [] },
    { fields: [{ name: 'token', secret: 'invalid' }] },
    { fields: [{ name: 'token' }, { name: 'token', secret: true }] },
  ])('does not expose defaults without unambiguous field metadata: %j', (schema) => {
    expect([...cardInputs(inputs, schema, words).values()]).not.toContain('private fixture')
  })
})

describe('release row preview', () => {
  const stat = { kind: 'stat', sources: [{ kind: 'measure_value' }] }
  it('reports a whole grid of run metrics once', () =>
    expect(requiresRun({ kind: 'grid', children: [stat, stat] })).toBe(true))
  it('does not collapse a grid with an input or partially bound text', () => {
    expect(requiresRun({ kind: 'grid', children: [stat, { kind: 'input', key: 'version' }] })).toBe(
      false
    )
    expect(requiresRun({ ...stat, kind: 'fmt' })).toBe(false)
  })
})
