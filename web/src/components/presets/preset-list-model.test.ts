import { describe, expect, it } from 'vitest'
import { filterPresets } from './preset-list-model'

const preset = (name: string, test: string, description?: string) => ({
  id: name,
  created_at: '2026-12-07T00:00:00Z',
  updated_at: '2026-12-07T00:00:00Z',
  name,
  test,
  description,
})

describe('the search of the presets list', () => {
  const presets = [
    preset('nightly', 'stroppy/postgres-tpcc@v0/tpcc', 'Every night'),
    preset('quick', 'acme/check@v1/smoke'),
  ]

  it.each([
    ['everything', undefined, 2],
    ['nothing narrowed', '  ', 2],
    ['a name', 'NIGHT', 1],
    ['a description', 'night', 1],
    ['a test', 'acme', 1],
    ['what is not there', 'mysql', 0],
  ])('keeps %s', (_name, q, count) => {
    expect(filterPresets(presets, q)).toHaveLength(count)
  })
})
