import type { RunOverview, RunTrace, RunTraceItem, TraceSpan } from '@api/types'

export interface SpanRow {
  span: TraceSpan
  depth: number
  /** Milliseconds from the trace start to the span start. */
  offsetMs: number
}

export interface TraceModel {
  traceId: string
  startMs: number
  durationMs: number
  services: string[]
  failed: boolean
  rows: SpanRow[]
}

export interface TraceFilter {
  service?: string
  text?: string
}

/**
 * Lays a trace out for a waterfall: spans in time order under their parents
 * (a parent missing from the answer makes the span a root), each with its
 * offset from the trace start.
 */
export function buildTrace(item: RunTraceItem): TraceModel {
  // The contract always carries parent_id; an empty one is a root.
  const spans = [...item.spans]
    .map((span) => ({ ...span, parent_id: span.parent_id || undefined }))
    .sort((a, b) => Date.parse(a.start) - Date.parse(b.start))
  const startMs = spans.length ? Date.parse(spans[0].start) : Date.parse(item.start)
  const byId = new Map(spans.map((s) => [s.span_id, s]))
  const children = new Map<string | undefined, TraceSpan[]>()
  for (const span of spans)
    children.set(span.parent_id, [...(children.get(span.parent_id) ?? []), span])
  const rows: SpanRow[] = []
  const walk = (parentId: string | undefined, depth: number) => {
    for (const span of children.get(parentId) ?? []) {
      if (parentId !== undefined && !byId.has(parentId)) continue
      rows.push({ span, depth, offsetMs: Date.parse(span.start) - startMs })
      walk(span.span_id, depth + 1)
    }
  }
  walk(undefined, 0)
  // A parent outside the answer (the gateway span) still anchors its children.
  for (const span of spans) {
    if (span.parent_id && !byId.has(span.parent_id) && !rows.some((r) => r.span === span)) {
      rows.push({ span, depth: 0, offsetMs: Date.parse(span.start) - startMs })
      walk(span.span_id, 1)
    }
  }
  return {
    traceId: item.trace_id,
    startMs,
    durationMs: Math.max(
      item.duration_ms,
      ...spans.map((s) => s.duration_ms + (Date.parse(s.start) - startMs))
    ),
    services: item.services,
    failed: spans.some((s) => s.failed),
    rows,
  }
}

export function buildTraces(trace: RunTrace): TraceModel[] {
  return trace.traces.map(buildTrace)
}

export function filterTraces(models: TraceModel[], filter: TraceFilter): TraceModel[] {
  const text = filter.text?.trim().toLowerCase()
  return models.filter((m) => {
    if (filter.service && !m.services.includes(filter.service)) return false
    if (!text) return true
    return m.rows.some(
      (r) =>
        r.span.operation.toLowerCase().includes(text) ||
        r.span.span_id.startsWith(text) ||
        r.span.service.toLowerCase().includes(text)
    )
  })
}

export interface PhaseBand {
  id: string
  status: RunOverview['phases'][number]['status']
  /** Fractions of the window, 0..1; null when the phase has no bound yet. */
  from: number | null
  to: number | null
  fromMs: number | null
  toMs: number | null
}

/** Places the run's phases on the window the traces are shown in. */
export function phaseBands(
  phases: RunOverview['phases'],
  startMs: number,
  endMs: number
): PhaseBand[] {
  const span = Math.max(endMs - startMs, 1)
  return phases.map((phase) => {
    const fromMs = phase.started_at ? Date.parse(phase.started_at) : null
    const toMs = phase.finished_at ? Date.parse(phase.finished_at) : null
    const clip = (ms: number | null) =>
      ms === null ? null : Math.min(Math.max((ms - startMs) / span, 0), 1)
    return {
      id: phase.id,
      status: phase.status,
      from: clip(fromMs),
      to: clip(toMs),
      fromMs,
      toMs,
    }
  })
}

/** The telemetry search of a span's own window, for links to logs and metrics. */
export function spanSearch(span: TraceSpan): { from: string; to: string } {
  const from = Date.parse(span.start)
  return { from: String(from), to: String(from + Math.max(span.duration_ms, 1)) }
}

/** A fraction of the window (0..1) for a point in time; clipped. */
export function fraction(ms: number, startMs: number, endMs: number): number {
  return Math.min(Math.max((ms - startMs) / Math.max(endMs - startMs, 1), 0), 1)
}

export function formatMs(ms: number): string {
  if (ms < 1) return `${Math.round(ms * 1000)} µs`
  if (ms < 1000) return `${Math.round(ms)} ms`
  return `${(ms / 1000).toFixed(ms < 10_000 ? 2 : 1)} s`
}
