import { createDataFrame, FieldType, toDataFrame } from '@grafana/data'
import { describe, expect, it } from 'vitest'
import {
  type CompareRun,
  compareChecks,
  compareLabels,
  compareStat,
  diffPct,
  lastValue,
  mergedBatch,
  mergedWindow,
  verdictOf,
} from './compare-model'
import { numericSeries } from './widget-frames'

const frame = (measure: string, values: number[], labels?: Record<string, string>) =>
  createDataFrame({
    name: measure,
    fields: [
      { name: 'time', type: FieldType.time, values: values.map((_v, at) => 1000 + at) },
      { name: measure, type: FieldType.number, values, labels },
    ],
  })

const run = (id: string, label: string, values: number[]): CompareRun => ({
  id,
  label,
  batch: new Map([['source', [frame('tps', values)]]]),
  checks: () => [],
})

const noTexts: ReadonlyMap<string, string> = new Map()

describe('what a compared run is called', () => {
  it('is its name, numbered where names repeat', () => {
    const labels = compareLabels([
      { run_id: 'a', name: 'nightly' },
      { run_id: 'b', name: 'nightly' },
      { run_id: 'c', name: 'weekly' },
      { run_id: 'd' },
    ])
    expect(labels.get('a')).toBe('nightly · 1')
    expect(labels.get('b')).toBe('nightly · 2')
    expect(labels.get('c')).toBe('weekly')
    expect(labels.get('d')).toBe('d')
  })
})

describe('the batch over every run', () => {
  const compare = {
    runs: [run('a', 'first', [1, 2]), run('b', 'second', [3, 4])],
    baselineId: 'b',
    deadbandPct: 1,
    higherIsBetter: () => true,
  }

  it('names each run series after its run, the baseline first', () => {
    const batch = mergedBatch(compare, noTexts)
    const labels = numericSeries(batch.get('source') ?? [], noTexts).map((s) => s.label)
    expect(labels).toEqual(['second · tps', 'first · tps'])
  })

  it('keeps the run own batches apart', () => {
    mergedBatch(compare, noTexts)
    expect(numericSeries(compare.runs[0].batch.get('source') ?? [], noTexts)[0].label).toBe('tps')
  })
})

describe('the window of every run', () => {
  it('spans them all; nothing when none has one', () => {
    expect(
      mergedWindow([
        { start: '2026-12-07T00:00:10Z', end: '2026-12-07T00:01:00Z' },
        undefined,
        { start: '2026-12-07T00:00:00Z', end: '2026-12-07T00:02:00Z' },
      ])
    ).toEqual({ start: '2026-12-07T00:00:00Z', end: '2026-12-07T00:02:00Z' })
    expect(mergedWindow([undefined])).toBeUndefined()
  })

  it('orders the ends as the instants they name, not as texts', () => {
    expect(
      mergedWindow([
        { start: '2026-12-07T00:00:00Z', end: '2026-12-07T00:02:00Z' },
        { start: '2026-12-07T01:00:00+03:00', end: '2026-12-07T05:30:00+03:00' },
      ])
    ).toEqual({ start: '2026-12-07T01:00:00+03:00', end: '2026-12-07T05:30:00+03:00' })
  })
})

describe('a difference from the baseline', () => {
  it.each([
    ['a gain', 101, 100, 1],
    ['a loss', -100.5, -100, -0.5],
    ['nothing against a zero baseline', 5, 0, undefined],
  ])('is in percent of it: %s', (_name, value, base, want) => {
    expect(diffPct(value, base)).toBe(want)
  })

  it.each([
    ['the same value', 100, 100, true, 'same'],
    ['inside the deadband', 100.9, 100, true, 'same'],
    ['higher, and higher is better', 102, 100, true, 'better'],
    ['higher, and lower is better', 102, 100, false, 'worse'],
    ['lower, and lower is better', 98, 100, false, 'better'],
    ['another value against a zero baseline', 1, 0, true, 'better'],
  ])('reads as %s', (_name, value, base, higher, want) => {
    expect(verdictOf(value, base, higher, 1)).toBe(want)
  })

  it('takes the last recorded number of a field', () => {
    const field = toDataFrame({ fields: [{ name: 'v', values: [1, null, 3] }] }).fields[0]
    expect(lastValue(field)).toBe(3)
    expect(
      lastValue(toDataFrame({ fields: [{ name: 'v', values: [null] }] }).fields[0])
    ).toBeUndefined()
  })
})

describe('a stat over the runs', () => {
  const higher = (measure: string) => (measure === 'tps' ? true : undefined)
  const seriesOf = (item: CompareRun) => numericSeries(item.batch.get('source') ?? [], noTexts)

  it('gives each measure a value per run and the difference from the baseline', () => {
    const runs = [run('base', 'base', [100]), run('up', 'up', [110]), run('flat', 'flat', [100.5])]
    const rows = compareStat(
      seriesOf,
      { runs, baselineId: 'base', deadbandPct: 1, higherIsBetter: higher },
      true
    )
    expect(rows).toHaveLength(1)
    expect(rows[0].label).toBe('tps')
    expect(rows[0].cells.get('base')).toEqual({ value: 100 })
    expect(rows[0].cells.get('up')).toEqual({ value: 110, diff: { pct: 10, verdict: 'better' } })
    expect(rows[0].cells.get('flat')).toEqual({ value: 100.5, diff: { pct: 0.5, verdict: 'same' } })
  })

  it('shows no difference for a measure without a better direction', () => {
    const runs = [run('base', 'base', [100]), run('up', 'up', [110])]
    const rows = compareStat(
      seriesOf,
      { runs, baselineId: 'base', deadbandPct: 1, higherIsBetter: () => undefined },
      undefined
    )
    expect([...rows[0].cells.values()]).toEqual([{ value: 100 }, { value: 110 }])
  })

  it('leaves out a run that recorded nothing', () => {
    const runs = [run('base', 'base', [100]), run('none', 'none', [])]
    const rows = compareStat(
      seriesOf,
      { runs, baselineId: 'base', deadbandPct: 1, higherIsBetter: () => undefined },
      undefined
    )
    expect([...rows[0].cells.keys()]).toEqual(['base'])
  })
})

describe('checks over the runs', () => {
  it('give each check a verdict per run', () => {
    const checks = {
      a: [{ label: 'rows', ok: true }, { ok: false }],
      b: [{ label: 'rows', ok: false }],
    }
    const runs = (['a', 'b'] as const).map((id) => ({
      ...run(id, id, [1]),
      checks: (path: string) => (path === 'p' ? checks[id] : undefined),
    }))
    const rows = compareChecks(
      { runs, baselineId: 'a', deadbandPct: 1, higherIsBetter: () => undefined },
      'p',
      (at) => `check ${at + 1}`
    )
    expect(rows).toEqual([
      {
        label: 'rows',
        cells: new Map([
          ['a', true],
          ['b', false],
        ]),
      },
      { label: 'check 2', cells: new Map([['a', false]]) },
    ])
  })
})
