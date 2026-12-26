import type { RunOverview, RunTraceItem, TraceSpan } from '@api/types'
import { describe, expect, it } from 'vitest'
import {
  buildTrace,
  buildTraces,
  emptyReason,
  filterTraces,
  firstFailure,
  formatMs,
  phaseBands,
  spanSearch,
  stepBands,
} from './trace-model'

function span(
  id: string,
  parent: string | undefined,
  startMs: number,
  durationMs: number,
  extra: Partial<TraceSpan> = {}
): TraceSpan {
  return {
    trace_id: 't',
    span_id: id,
    parent_id: parent,
    service: 'svc',
    operation: `op ${id}`,
    start: new Date(startMs).toISOString(),
    duration_ms: durationMs,
    attributes: {},
    events: [],
    failed: false,
    ...extra,
  }
}

const item: RunTraceItem = {
  trace_id: 't',
  start: new Date(1000).toISOString(),
  duration_ms: 100,
  services: ['pipeline', 'agent'],
  // Deliberately out of order: the model sorts by start.
  spans: [
    span('c', 'a', 1100, 10),
    span('a', undefined, 1000, 50),
    span('b', 'a', 1050, 20, { failed: true }),
  ],
}

describe('buildTrace', () => {
  it('nests children under parents in time order with offsets from the trace start', () => {
    const model = buildTrace(item)
    expect(model.rows.map((r) => r.span.span_id)).toEqual(['a', 'b', 'c'])
    expect(model.rows.map((r) => r.depth)).toEqual([0, 1, 1])
    expect(model.rows[2].offsetMs).toBe(100)
    expect(model.startMs).toBe(1000)
    expect(model.durationMs).toBe(110)
    expect(model.failed).toBe(true)
  })

  it('roots a span whose parent is outside the answer', () => {
    const orphan = { ...item, spans: [span('x', 'gateway', 2000, 5), span('y', 'x', 2010, 5)] }
    const model = buildTrace(orphan)
    expect(model.rows.map((r) => [r.span.span_id, r.depth])).toEqual([
      ['x', 0],
      ['y', 1],
    ])
  })

  it('matches role, agent and step window on the same span', () => {
    const model = buildTrace({
      ...item,
      spans: [
        span('first', undefined, 1000, 10, {
          attributes: { 'graphene.role': 'db', 'graphene.agent': 'db-1' },
        }),
        span('second', undefined, 1020, 10, {
          attributes: { 'graphene.role': 'runner', 'graphene.agent': 'runner-1' },
        }),
      ],
    })
    expect(
      filterTraces([model], { role: 'db', agent: 'db-1', stepWindows: [{ from: 1000, to: 1020 }] })
    ).toEqual([model])
    expect(filterTraces([model], { role: 'db', agent: 'runner-1' })).toEqual([])
    expect(
      filterTraces([model], { role: 'runner', stepWindows: [{ from: 1000, to: 1020 }] })
    ).toEqual([])
    expect(filterTraces([model], { stepWindows: [] })).toEqual([])
  })

  it('matches status and search on the same span', () => {
    const models = [buildTrace(item)]
    expect(filterTraces(models, { status: 'failed', text: 'op b' })).toEqual(models)
    expect(filterTraces(models, { status: 'failed', text: 'op a' })).toEqual([])
    expect(filterTraces(models, { status: 'ok', text: 'op a' })).toEqual(models)
    expect(filterTraces(models, { status: 'ok', text: 'op b' })).toEqual([])
  })

  it('builds every trace and filters by service and text', () => {
    const models = buildTraces({
      window: { start: '', end: '' },
      traces: [item, { ...item, trace_id: 'u', services: ['other'] }],
      truncated: false,
    })
    expect(models.map((m) => m.traceId)).toEqual(['t', 'u'])
    expect(filterTraces(models, { service: 'agent' }).map((m) => m.traceId)).toEqual(['t'])
    expect(filterTraces(models, { text: 'OP B' }).map((m) => m.traceId)).toEqual(['t', 'u'])
    expect(filterTraces(models, { text: 'zzz' })).toEqual([])
  })
})

describe('step bands', () => {
  const at = (ms: number) => new Date(ms).toISOString()

  it('clips observed steps but never fabricates a band outside the selected window', () => {
    const bands = stepBands(
      [
        { key: 'before', started_at: at(0), finished_at: at(800) },
        { key: 'load', started_at: at(800), finished_at: at(1500) },
        { key: 'measure', started_at: at(1500) },
      ],
      1000,
      2000,
      false,
      'load'
    )
    expect(bands).toMatchObject([
      { id: 'load', status: 'failed', from: 0, to: 0.5, fromMs: 800, toMs: 1500 },
      { id: 'measure', status: 'running', from: 0.5, to: 1 },
    ])
  })

  it('does not invent the finish of a closed run', () => {
    expect(stepBands([{ key: 'load', started_at: at(1100) }], 1000, 2000, true)).toEqual([])
  })
})

describe('phaseBands', () => {
  const phases: RunOverview['phases'] = [
    {
      id: 'provisioning',
      title: 'provisioning',
      status: 'completed',
      started_at: new Date(900).toISOString(),
      finished_at: new Date(1000).toISOString(),
    },
    {
      id: 'workload',
      title: 'workload',
      status: 'running',
      started_at: new Date(1500).toISOString(),
      finished_at: null,
    },
    { id: 'done', title: 'done', status: 'pending', started_at: null, finished_at: null },
  ]

  it('clips phases to the window and leaves unbounded ones open', () => {
    const bands = phaseBands(phases, 1000, 2000)
    expect(bands[0]).toMatchObject({ id: 'provisioning', from: 0, to: 0 })
    expect(bands[1]).toMatchObject({ id: 'workload', from: 0.5, to: null })
    expect(bands[2]).toMatchObject({ id: 'done', from: null, to: null })
  })
})

describe('span windows', () => {
  it('gives a span its own from/to for telemetry links', () => {
    expect(spanSearch(span('a', undefined, 5000, 250))).toEqual({ from: '5000', to: '5250' })
    expect(spanSearch(span('a', undefined, 5000, 0))).toEqual({ from: '5000', to: '5001' })
  })

  it('formats durations', () => {
    expect(formatMs(0.25)).toBe('250 µs')
    expect(formatMs(12.4)).toBe('12 ms')
    expect(formatMs(1500)).toBe('1.50 s')
  })
})

describe('buildTrace with the wire shape', () => {
  it('treats an empty parent_id as a root: the contract always carries the field', () => {
    const model = buildTrace({
      ...item,
      spans: [span('a', '', 1000, 50), span('b', 'a', 1050, 20)],
    })
    expect(model.rows.map((r) => [r.span.span_id, r.depth])).toEqual([
      ['a', 0],
      ['b', 1],
    ])
  })
})

it('finds the first failure by time, not tree order', () => {
  const parent = span('root', undefined, 0, 50)
  const late = span('late', 'root', 20, 5, { failed: true })
  const early = span('early', 'root', 10, 4, { failed: true })
  expect(firstFailure([late, parent, early])?.span_id).toBe('early')
  expect(firstFailure([parent])).toBeUndefined()
})

describe('emptyReason', () => {
  it.each([
    ['an ended run over its whole time', {}, true, 'none'],
    ['a run that still goes', {}, false, 'empty'],
    ['a window of its own', { from: '1', to: '2' }, true, 'empty'],
    ['a filter', { service: 'trino' }, true, 'noMatches'],
    ['a filter in a window', { step: 'load', from: '1' }, true, 'noMatches'],
  ] as const)('%s', (_, narrowed, terminal, reason) => {
    expect(emptyReason(narrowed, terminal)).toBe(reason)
  })
})
