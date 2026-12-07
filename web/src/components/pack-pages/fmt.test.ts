import type { Schemas } from '@api/types'
import { createDataFrame, createTheme, FieldType } from '@grafana/data'
import { describe, expect, it } from 'vitest'
import en from '../../../../packs/stroppy/postgres-tpcc@v0/locales/en.json'
import ru from '../../../../packs/stroppy/postgres-tpcc@v0/locales/ru.json'
import { formatPackText } from './content'
import { pageSources, sourceKey } from './sources'

const theme = createTheme()
const source: Schemas['PackSource'] = { kind: 'measure_value', measure: 'rate' }
const batch = new Map([
  [
    sourceKey(source),
    [
      createDataFrame({
        fields: [
          { name: 'rate', type: FieldType.number, config: { unit: 'reqps' }, values: [10, 0] },
        ],
      }),
    ],
  ],
])

describe('package text interpolation', () => {
  it.each([
    [en['texts.load'], 'TPC-C · 0 warehouses'],
    [ru['texts.load'], 'TPC-C · складов 0'],
  ])('uses the pinned dictionary template: %s', (template, expected) => {
    expect(
      formatPackText(
        template,
        { kind: 'fmt', params: { warehouses: { input: 'w' } } },
        { input: new Map([['w', '0']]) },
        batch,
        theme
      )
    ).toBe(expected)
  })
  it('resolves only named local references, never evaluates literals or expands a replacement recursively', () => {
    const params = {
      a: { label: 'cpu' },
      b: { step: 'load' },
      lit: { kind: 'metric', expr: 'q' },
      nested: '{b}',
      empty: '',
      flag: false,
      num: 0,
    }
    expect(
      formatPackText(
        '{a}|{b}|{lit}|{nested}|{empty}|{flag}|{num}|{absent}|{constructor}',
        { kind: 'fmt', params },
        { label: new Map([['cpu', 'xl']]), step: new Map([['load', 'Load']]) },
        batch,
        theme
      )
    ).toBe('xl|Load|{"kind":"metric","expr":"q"}|{b}||false|0|—|—')
  })
  it('batches one query but fills both named placeholders from its result', () => {
    const widget = {
      kind: 'fmt',
      sources: ['a', 'b'].map((placeholder) => ({ ...source, placeholder })),
    }
    expect(pageSources(widget, 'card', undefined)).toEqual([source])
    expect(formatPackText('{b} / {a} / {b}', widget, {}, batch, theme)).toBe(
      '0 req/s / 0 req/s / 0 req/s'
    )
    expect(formatPackText('{a}', widget, {}, new Map(), theme)).toBe('—')
  })
})
