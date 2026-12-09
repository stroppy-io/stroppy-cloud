import type { SeriesInput } from '@helpers/dataframe'
import { z } from 'zod'

const matrix = z.object({
  status: z.literal('success'),
  data: z.object({
    resultType: z.literal('matrix'),
    result: z.array(
      z.object({
        metric: z.record(z.string(), z.string()),
        values: z.array(z.tuple([z.number(), z.string()])),
      })
    ),
  }),
})

// The visible window a PromQL answer is drawn in.
export interface RawWindow {
  start: string
  end: string
}

// Victoria preserves Prometheus's seconds and string-valued samples on the raw door.
// Returns the series to draw and the window they actually cover (the bounds grow to the
// observed points when the caller asked for the run's whole life).
export function readPromRange(
  raw: unknown,
  window: RawWindow,
  requested: Partial<RawWindow> = window
): { window: RawWindow; series: SeriesInput[] } {
  const parsed = matrix.safeParse(raw)
  if (!parsed.success) throw new Error('Invalid PromQL range response')

  let start = Date.parse(window.start)
  let end = Date.parse(window.end)
  const series = parsed.data.data.result.map(({ metric, values }): SeriesInput => {
    const labels = Object.entries(metric).sort(([a], [b]) => a.localeCompare(b))
    const visible = labels
      .filter(
        ([key]) => key !== '__name__' && key !== 'graphene.run' && key !== 'graphene.namespace'
      )
      .map(([key, value]) => `${key}=${JSON.stringify(value)}`)
      .join(', ')
    const points = values.flatMap(([time, text]) => {
      const value = Number(text)
      if (!text.trim() || !Number.isFinite(value)) return []
      const timestamp = time * 1000
      if (requested.start === undefined) start = Math.min(start, timestamp)
      if (requested.end === undefined) end = Math.max(end, timestamp)
      return [[timestamp, value]]
    })
    return {
      name: `${metric.__name__ ?? ''}${visible ? `{${visible}}` : ''}` || 'series',
      points,
    }
  })
  return {
    window: {
      start: start < Date.parse(window.start) ? new Date(start).toISOString() : window.start,
      end: end > Date.parse(window.end) ? new Date(end).toISOString() : window.end,
    },
    series,
  }
}
