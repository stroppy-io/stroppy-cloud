import {
  type DataFrame,
  FieldColorModeId,
  FieldType,
  formatLabels,
  outerJoinDataFrames,
} from '@grafana/data'

const percent = new Intl.NumberFormat('en', {
  style: 'percent',
  maximumSignificantDigits: 17,
  useGrouping: false,
})

// A quantile is a label on an already measured series. Never infer missing
// ranks from values, or band across different transactions or units.
export function percentileBands(frames: DataFrame[], stroke: string): DataFrame[] | undefined {
  const groups = new Map<string, { title: string; ranks: Map<number, DataFrame> }>()
  for (const frame of frames) {
    if (!frame.length) continue
    const time = frame.fields.find((f) => f.type === FieldType.time)
    for (const field of frame.fields) {
      if (field.type !== FieldType.number) continue
      const { quantile, ...labels } = field.labels ?? {}
      if (!time || !quantile || !/^(?:\d+\.?\d*|\.\d+)(?:e[+-]?\d+)?$/i.test(quantile)) return
      const rank = Number(quantile)
      if (!(rank >= 0 && rank <= 1)) return
      const unit = field.config.unit ?? ''
      const key = JSON.stringify([
        unit,
        Object.keys(labels)
          .sort()
          .map((k) => [k, labels[k]]),
      ])
      const group = groups.get(key) ?? {
        title: [formatLabels(labels, '', true), unit].filter(Boolean).join(' · '),
        ranks: new Map<number, DataFrame>(),
      }
      if (group.ranks.has(rank)) return
      const name = `p${percent.format(rank).slice(0, -1)}`
      group.ranks.set(rank, {
        ...frame,
        fields: [
          { ...time, state: { ...time.state } },
          {
            ...field,
            name,
            config: { ...field.config, displayName: name },
            state: { ...field.state, displayName: name },
          },
        ],
      })
      groups.set(key, group)
    }
  }
  const bands: DataFrame[] = []
  for (const [, group] of [...groups].sort(([a], [b]) => (a < b ? -1 : a > b ? 1 : 0))) {
    let previous: string | undefined
    const ordered = [...group.ranks]
      .sort(([a], [b]) => a - b)
      .map(([, frame], i, ranks) => {
        const field = frame.fields[1]
        field.config = {
          ...field.config,
          color: { mode: FieldColorModeId.Fixed, fixedColor: stroke },
          custom: {
            ...field.config.custom,
            lineWidth: 2,
            lineStyle: {
              fill: i === ranks.length - 1 ? 'solid' : i === 0 ? 'dot' : 'dash',
              dash: i === 0 ? [2, 4] : [6, 4],
            },
            lineInterpolation: 'linear',
            spanNulls: false,
            fillBelowTo: previous,
            fillOpacity: previous ? 18 : 0,
          },
        }
        previous = field.name
        return frame
      })
    const joined = outerJoinDataFrames({ frames: ordered })
    if (joined)
      bands.push({
        ...joined,
        name: group.title,
        fields: joined.fields.map((field) =>
          field.values.includes(undefined)
            ? { ...field, values: Array.from(field.values, (v) => v ?? null) }
            : field
        ),
      })
  }
  return bands
}
