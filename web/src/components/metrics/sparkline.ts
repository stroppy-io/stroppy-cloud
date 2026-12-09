import type { Field } from '@grafana/data'

// sparklineField is the value field as Grafana's Sparkline reads it: its
// range is taken from `state.range`, which a field built outside a panel
// does not carry, and without which the line is not drawn at all. Null when
// fewer than two finite values make no line.
export function sparklineField(y: Field): Field | null {
  let min = Number.POSITIVE_INFINITY
  let max = Number.NEGATIVE_INFINITY
  let finite = 0
  for (const value of y.values) {
    if (typeof value !== 'number' || !Number.isFinite(value)) continue
    finite++
    min = Math.min(min, value)
    max = Math.max(max, value)
  }
  if (finite < 2) return null
  return { ...y, state: { ...y.state, range: { min, max, delta: max - min } } }
}
