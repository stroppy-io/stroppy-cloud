import type { Schemas } from '@api/types'
import type { DataFrame, GrafanaTheme2 } from '@grafana/data'
import { createDataFrame, createTheme, FieldType } from '@grafana/data'
import { describe, expect, it } from 'vitest'
import { configureFrames } from './field-config'
import { gaugeValues } from './gauges'

function gaugesOf(frames: DataFrame[], opts: Schemas['PackWidget']['field'], theme: GrafanaTheme2) {
  const prepared = configureFrames(frames, opts, theme)
  return prepared && gaugeValues(prepared, theme)
}

const theme = createTheme()
function frame(name: string, values: (number | null)[], unit = 'reqps') {
  return createDataFrame({ fields: [{ name, type: FieldType.number, values, config: { unit } }] })
}

describe('package bar gauges', () => {
  it('uses one scale from the latest readings of the same unit, not the history', () => {
    const gauges = gaugesOf(
      [frame('db', [1000, 20]), frame('runner', [100]), frame('disk', [4096], 'bytes')],
      undefined,
      theme
    )
    expect(gauges?.map((g) => [g.label, g.value.numeric, g.config.min, g.config.max])).toEqual([
      ['db', 20, 0, 100],
      ['runner', 100, 0, 100],
      ['disk', 4096, 0, 4096],
    ])
  })
  it('honours the manifest scale, suffix, decimals and threshold boundary without changing source fields', () => {
    const source = frame('score', [5])
    const [g] =
      gaugesOf(
        [source],
        {
          unit: 'tpmC',
          decimals: 2,
          min: 0,
          max: 10,
          thresholds: [
            [8, 'red'],
            [5, 'yellow'],
          ],
        },
        theme
      ) ?? []
    expect([g.config.min, g.config.max, g.value.text, g.value.suffix]).toEqual([
      0,
      10,
      '5.00',
      ' tpmC',
    ])
    expect(g.value.color).toBe(theme.visualization.getColorByName('yellow'))
    expect(source.fields[0].config).toEqual({ unit: 'reqps' })
  })
  it('does not mark a value below the first threshold with that threshold’s colour', () => {
    const [g] = gaugesOf([frame('db', [0])], { thresholds: [[1, 'red']] }, theme) ?? []
    expect(g.value.color).not.toBe(theme.visualization.getColorByName('red'))
    expect(g.value.numeric).toBe(0)
    expect(g.config.max).toBeGreaterThan(0)
  })
  it('uses the displayed bar scale for percentage thresholds', () => {
    const bars = gaugesOf(
      [frame('a', [60]), frame('b', [100])],
      {
        thresholds: {
          mode: 'percentage',
          steps: [
            { value: null, color: 'green' },
            { value: 50, color: 'orange' },
          ],
        },
      },
      theme
    )
    expect(bars?.[0].value.color).toBe(theme.visualization.getColorByName('orange'))
  })
  it('keeps the sign and leaves a gap missing instead of showing the previous value', () => {
    const [negative, gap] =
      gaugesOf([frame('a', [-2]), frame('b', [99, null])], undefined, theme) ?? []
    expect([negative.config.min, negative.config.max]).toEqual([-2, 0])
    expect(gap.value.text).toBe('—')
    expect(gap.value.numeric).toBeNaN()
  })
  it('applies matching Grafana field overrides after the widget defaults', () => {
    const two = [frame('a', [0.25]), frame('b', [0.25])]
    const out = gaugesOf(
      two,
      {
        decimals: 2,
        unit: 'none',
        overrides: [
          {
            matcher: { id: 'byName', options: 'b' },
            properties: [
              { id: 'unit', value: 'percentunit' },
              { id: 'decimals', value: 0 },
            ],
          },
        ],
      },
      theme
    )
    expect(out?.map((g) => g.value.text + (g.value.suffix ?? ''))).toEqual(['0.25', '25%'])
  })
  it.each([
    { min: 10, max: 5 },
    { min: 3, max: 3 },
    { decimals: -1 },
    { thresholds: [['bad', 'red']] },
  ])('rejects invalid scale options: %j', (options) => {
    expect(gaugesOf([frame('a', [1])], options, theme)).toBeUndefined()
  })
})
