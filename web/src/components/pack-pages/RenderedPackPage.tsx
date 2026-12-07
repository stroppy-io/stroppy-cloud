import type { Schemas } from '@api/types'
import { Alert, Stack } from '@grafana/ui'
import { resolveRange } from '@helpers/time-range'
import { type ReactNode, useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { mergedBatch, type PackCompare } from './compare-model'
import type { PageTabs } from './layout'
import { PackDataWidget } from './PackDataWidget'
import { PackPageLayout } from './PackPageLayout'
import { renderedPageData } from './rendered-page'
import type { PackRunLinks } from './run-links'
import { pageSources, sourceKey } from './sources'

export function RenderedPackPage({
  page,
  path,
  selection,
  onSelect,
  run,
  steps,
  height,
  compact,
  compare,
}: {
  page: Schemas['PackRenderedPage']
  path: string
  selection: PageTabs
  onSelect: (next: PageTabs) => void
  // run: the run the page is read in; without it the page builds no link
  // into a tenant (a publication).
  run?: PackRunLinks
  steps?: ReactNode
  height: number
  // compact: a cell of the run table.
  compact?: boolean
  // compare: the page is read over a set of runs — one batch names each
  // run's series after the run, a stat and the checks become tables.
  compare?: PackCompare
}) {
  const { t } = useTranslation()
  const { widget, range } = page
  const { frames, checks, issues } = useMemo(() => renderedPageData(page), [page])
  const texts = useMemo(() => new Map(Object.entries(page.texts)), [page.texts])
  const batch = useMemo(
    () => (compare ? mergedBatch(compare, texts) : frames),
    [compare, frames, texts]
  )
  const locals = useMemo(
    () => ({
      input: new Map(Object.entries(page.locals.input ?? {})),
      label: new Map(Object.entries(page.locals.label ?? {})),
      step: new Map(Object.entries(page.locals.step ?? {})),
    }),
    [page.locals]
  )
  const appliedRange = useMemo(
    () => (range ? resolveRange({ from: range.start, to: range.end }) : undefined),
    [range]
  )
  if (!widget) return null
  return (
    <PackPageLayout
      widget={widget}
      path={path}
      selection={selection}
      onSelect={onSelect}
      title={(kind, key) => texts.get(`${kind === 'section' ? 'sections' : 'tabs'}.${key}`) ?? key}
      compact={compact}
      leaf={(widget, path) => {
        const failed = new Set(
          issues.size
            ? pageSources(widget, path, selection).flatMap((source) => {
                const status = issues.get(sourceKey(source))
                return status ? [status] : []
              })
            : []
        )
        return (
          <Stack direction="column" gap={1}>
            {[...failed].map((status) => (
              <Alert
                key={status}
                title={t(`packs.pages.sourceStatus.${status}`)}
                severity="warning"
                bottomSpacing={0}
              />
            ))}
            <PackDataWidget
              widget={widget}
              locals={locals}
              run={run}
              texts={texts}
              batch={batch}
              range={appliedRange}
              height={height}
              checks={checks.get(path)}
              steps={steps}
              compact={compact}
              compare={compare}
              path={path}
            />
          </Stack>
        )
      }}
    />
  )
}
