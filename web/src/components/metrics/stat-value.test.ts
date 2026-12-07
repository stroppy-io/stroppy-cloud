import {
  createTheme,
  type Field,
  FieldColorModeId,
  FieldType,
  formattedValueToString,
  ThresholdsMode,
} from '@grafana/data'
import { describe, expect, it } from 'vitest'
import { statValue } from './stat-value'

const theme = createTheme()
const field: Field<number | null> = {
  name: 'latency',
  type: FieldType.number,
  values: [1, 25],
  config: {
    unit: 'ms',
    decimals: 1,
    color: { mode: FieldColorModeId.Thresholds },
    thresholds: {
      mode: ThresholdsMode.Absolute,
      steps: [
        { value: Number.NEGATIVE_INFINITY, color: 'green' },
        { value: 20, color: 'red' },
      ],
    },
  },
}

describe('stat value', () => {
  it('uses the last sample and the numeric field’s formatter and thresholds', () => {
    const result = statValue(field, theme)
    expect(formattedValueToString(result)).toBe('25.0 ms')
    expect(result.color).toBe(theme.visualization.getColorByName('red'))
  })

  it('keeps zero as a measurement', () => {
    const result = statValue({ ...field, values: [25, 0] }, theme)
    expect(result.numeric).toBe(0)
    expect(result.color).toBe(theme.visualization.getColorByName('green'))
  })

  it.each([
    [],
    [null],
    [7, null],
    [Number.NaN],
    [Number.POSITIVE_INFINITY],
  ])('does not report an absent or invalid last value as a measurement (%j)', (...values) => {
    const result = statValue({ ...field, values }, theme)
    expect(result.text).toBe('—')
    expect(result.color).toBeUndefined()
  })

  it('honours the display processor already installed on the field', () => {
    const result = statValue({ ...field, display: () => ({ numeric: 25, text: 'mapped' }) }, theme)
    expect(result.text).toBe('mapped')
  })
})
