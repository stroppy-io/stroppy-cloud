import type { Schemas } from '@api/types'
import { hashKey } from '@tanstack/react-query'
import { type PageTabs, visibleChildren } from './layout'

type Source = Schemas['PackSource']
type Widget = Schemas['PackWidget']

// The placeholder identifies a position in a fmt, not a different query.
function queryOf(source: Source): Source {
  const { placeholder: _placeholder, ...query } = source
  return query
}

// Identity within one run and time window, not a tenant-wide query key.
// Label names are data, including names such as __proto__.
export function sourceKey(source: Source): string {
  const labels = source.labels
  return hashKey([
    {
      ...queryOf(source),
      labels:
        labels &&
        Object.keys(labels)
          .sort()
          .map((key) => [key, labels[key]]),
    },
  ])
}

export function pageSources(root: Widget, path: string, selection: PageTabs): Source[] {
  const sources = new Map<string, Source>()
  function visit(widget: Widget, path: string) {
    for (const source of widget.sources ?? []) {
      const key = sourceKey(source)
      if (!sources.has(key)) sources.set(key, queryOf(source))
    }
    for (const child of visibleChildren(widget, path, selection)) visit(child.widget, child.path)
  }
  visit(root, path)
  return [...sources.values()]
}
