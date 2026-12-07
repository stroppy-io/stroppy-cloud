import type { Schemas } from '@api/types'
import { z } from 'zod'

export const pageTabsSearch = z.object({
  pageTabs: z.record(z.string(), z.string()).optional().catch(undefined),
})
export type PageTabs = z.infer<typeof pageTabsSearch>['pageTabs']

export function activeTab(tabs: readonly Schemas['PackTab'][], key: string | undefined) {
  return tabs.find((tab) => tab.key === key) ?? tabs[0]
}

// The page and its data query walk the same branches. In kv, tabs are
// named entries of a single widget, not alternative views.
export function visibleChildren(widget: Schemas['PackWidget'], path: string, selection: PageTabs) {
  const children = (widget.children ?? []).map((child, i) => ({
    widget: child,
    path: `${path}/${i}`,
  }))
  const tabs = widget.tabs ?? []
  const selected = widget.kind === 'tabs' ? activeTab(tabs, selection?.[path]) : undefined
  for (const [i, tab] of tabs.entries()) {
    if (widget.kind !== 'tabs' || tab === selected)
      children.push({ widget: tab.widget, path: `${path}/t${i}` })
  }
  return children
}

export function withPageTab(tabs: PageTabs, path: string, key: string, first: string): PageTabs {
  const next = { ...tabs, [path]: key }
  if (key === first) delete next[path]
  return Object.keys(next).length ? next : undefined
}

export function gridColumns(widget: Schemas['PackWidget']) {
  const cols = widget.params?.cols
  const count = widget.children?.length ?? 0
  return typeof cols === 'number' && Number.isSafeInteger(cols) && cols > 0 && count > 0
    ? Math.min(cols, count)
    : undefined
}
