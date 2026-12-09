import type { PackRunSurface } from '@api/queries/pack-runs'
import type { Schemas } from '@api/types'
import { type PageTabs, pageTabsSearch, visibleChildren } from '@components/pack-pages/layout'
import { telemetrySearchSchema } from '@components/runs/detail/telemetry-search'
import type { z } from 'zod'

// The request limits come from PackRenderRequest in OpenAPI.
const maxTabs = 64
const maxTabKeyLength = 256

export function packRenderRequest(
  surface: PackRunSurface,
  selection: PageTabs,
  language: string
): Schemas['PackRenderRequest'] {
  const tabs = Object.entries(selection ?? {})
    .filter(
      ([path, key]) =>
        (path === surface || path.startsWith(`${surface}/`)) && key.length <= maxTabKeyLength
    )
    .slice(0, maxTabs)
  return {
    locale: language.split('-')[0] === 'ru' ? 'ru' : 'en',
    ...(tabs.length ? { tabs: Object.fromEntries(tabs) } : {}),
  }
}

export function showsPackSteps(
  widget: Schemas['PackWidget'] | undefined,
  path: string,
  selection: PageTabs
): boolean {
  if (!widget) return false
  return (
    widget.kind === 'steps' ||
    visibleChildren(widget, path, selection).some((child) =>
      showsPackSteps(child.widget, child.path, selection)
    )
  )
}

// URL of a run page: the shared telemetry window (the server renders the page
// inside it), the refresh interval and the selected page tabs.
export const packResultsSearchSchema = telemetrySearchSchema.extend(pageTabsSearch.shape)
export type PackResultsSearch = z.infer<typeof packResultsSearchSchema>

// The telemetry window a page is rendered in, as the range hook resolves it.
export type PackRenderRange = { start?: string; end?: string; isDefault: boolean }

// Only a window the user chose goes to the server: the default one is the
// server's to pick, since a run that took no time has no non-empty window of
// its own. A window ending at "now" stays open: the server extends it to the
// run's end.
export function packRenderWindow(
  range: PackRenderRange | undefined
): Pick<Schemas['PackRenderRequest'], 'start' | 'end'> {
  if (!range || range.isDefault || !range.start) return {}
  return { start: range.start, ...(range.end ? { end: range.end } : {}) }
}
