import type { Schemas } from '@api/types'
import { createDataFrame, FieldType } from '@grafana/data'
import { grafanaUnit } from '@helpers/format'
import { sourceKey } from './sources'

const fieldTypes: Record<Schemas['PackDataField']['type'], FieldType> = {
  number: FieldType.number,
  time: FieldType.time,
  string: FieldType.string,
  boolean: FieldType.boolean,
  other: FieldType.other,
}

export function renderedPageData(page: Schemas['PackRenderedPage']) {
  // Every frame has a reference id: the chart's field overrides key their
  // series by it.
  let refId = 0
  const frames = new Map(
    page.frames.map(({ source, frames }) => [
      sourceKey(source),
      frames.map(({ name, fields }) =>
        createDataFrame({
          name,
          refId: String(refId++),
          fields: fields.map(({ name, type, labels, unit, values }) => ({
            name,
            type: fieldTypes[type],
            labels,
            config: unit ? { unit: grafanaUnit(unit) } : {},
            values,
          })),
        })
      ),
    ])
  )
  const issues = new Map(
    page.frames.flatMap(({ source, status }) => (status ? [[sourceKey(source), status]] : []))
  )
  const checks = new Map(page.checks.map(({ path, items }) => [path, items]))
  return { frames, issues, checks }
}

export function checkStatus(ok: Schemas['PackCheckOutcome']['ok']) {
  if (ok === undefined) return 'undetermined'
  return ok ? 'passed' : 'failed'
}
