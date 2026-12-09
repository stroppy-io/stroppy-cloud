import { describe, expect, it } from 'vitest'
import { readPromRange } from './prom-range'

const window = { start: '2026-12-07T16:08:19Z', end: '2026-12-07T16:09:35Z' }

describe('PromQL range response', () => {
  it('keeps distinct series and converts seconds and numeric strings', () => {
    const data = readPromRange(
      {
        status: 'success',
        data: {
          resultType: 'matrix',
          result: [
            {
              metric: { __name__: 'queue_depth', worker: 'a', 'graphene.run': 'run-a' },
              values: [
                [10.5, '0'],
                [11, 'NaN'],
                [12, '4.5'],
              ],
            },
            { metric: { __name__: 'queue_depth', worker: 'b' }, values: [[10.5, '-2']] },
          ],
        },
      },
      window
    )
    expect(data.window).toEqual(window)
    expect(data.series).toMatchObject([
      {
        name: 'queue_depth{worker="a"}',
        points: [
          [10500, 0],
          [12000, 4.5],
        ],
      },
      { name: 'queue_depth{worker="b"}', points: [[10500, -2]] },
    ])
    expect(data.series[0].name).not.toBe(data.series[1].name)
  })

  it('does not clip observed points outside the display rounding of a default window', () => {
    const timestamp = Date.parse(window.end) + 750
    const raw = {
      status: 'success',
      data: {
        resultType: 'matrix',
        result: [{ metric: { __name__: 'queue' }, values: [[timestamp / 1000, '1']] }],
      },
    }
    expect(readPromRange(raw, window, {}).window.end).toBe(new Date(timestamp).toISOString())
    expect(readPromRange(raw, window, window).window.end).toBe(window.end)
  })

  it('returns an empty chart only for a valid empty matrix', () => {
    expect(
      readPromRange({ status: 'success', data: { resultType: 'matrix', result: [] } }, window)
    ).toEqual({ window, series: [] })
    expect(() => readPromRange({ status: 'error' }, window)).toThrow()
  })
})
