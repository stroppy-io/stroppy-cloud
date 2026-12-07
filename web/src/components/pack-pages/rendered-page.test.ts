import type { Schemas } from '@api/types'
import { FieldType } from '@grafana/data'
import { describe, expect, it } from 'vitest'
import { checkStatus, renderedPageData } from './rendered-page'
import { sourceKey } from './sources'

const source: Schemas['PackSource'] = { kind: 'metric', expr: 'records' }

function page(overrides: Partial<Schemas['PackRenderedPage']>): Schemas['PackRenderedPage'] {
  return { frames: [], checks: [], texts: {}, locals: {}, ...overrides }
}

describe('rendered pack page', () => {
  it('preserves millisecond times, gaps, zeroes, labels and units in one frame', () => {
    const data = renderedPageData(
      page({
        frames: [
          {
            source,
            frames: [
              {
                fields: [
                  { name: 'T', type: 'time', values: [1000, 2000] },
                  {
                    name: 'value',
                    type: 'number',
                    unit: 'tpmC',
                    labels: { tx: 'write' },
                    values: [0, null],
                  },
                ],
              },
            ],
          },
        ],
      })
    )
    const frame = data.frames.get(sourceKey(source))?.[0]
    expect(frame?.length).toBe(2)
    expect(frame?.fields[0]).toMatchObject({ type: FieldType.time, values: [1000, 2000] })
    expect(frame?.fields[1]).toMatchObject({
      type: FieldType.number,
      config: { unit: 'suffix:tpmC' },
      labels: { tx: 'write' },
      values: [0, null],
    })
  })

  it('distinguishes missing data from source errors and ties decisions to widget paths', () => {
    const empty: Schemas['PackSource'] = { kind: 'metric', expr: 'empty' }
    const data = renderedPageData(
      page({
        frames: [
          { source, frames: [], status: 'limit_exceeded' },
          { source: empty, frames: [] },
        ],
        checks: [
          { path: 'results/0', items: [{ label: 'attempt', ok: false }] },
          { path: 'results/1', items: [{ label: 'attempt', ok: true }, {}] },
        ],
      })
    )
    expect(data.issues.get(sourceKey(source))).toBe('limit_exceeded')
    expect(data.issues.get(sourceKey(empty))).toBeUndefined()
    expect(data.checks.get('results/0')).toEqual([{ label: 'attempt', ok: false }])
    expect(data.checks.get('results/1')).toEqual([{ label: 'attempt', ok: true }, {}])
  })

  it.each([
    { ok: true, status: 'passed' },
    { ok: false, status: 'failed' },
    { ok: undefined, status: 'undetermined' },
  ])('displays decision $ok as $status without evaluating CEL', ({ ok, status }) => {
    expect(checkStatus(ok)).toBe(status)
  })
})
