import { css } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import { useStyles2 } from '@grafana/ui'
import { useTelemetryRange } from '@hooks/useTelemetryRange'
import { useTenant } from '@hooks/useTenant'
import { type PackResultsSearch, PackRunPage } from './PackRunPage'
import { TelemetryLayout } from './TelemetryLayout'
import { TelemetryToolbar } from './TelemetryToolbar'

const getStyles = (theme: GrafanaTheme2) => ({
  // The page is as long as the package made it; the tab body is the one scroll.
  body: css({
    flex: '1 1 auto',
    minHeight: 0,
    overflow: 'auto',
    display: 'flex',
    flexDirection: 'column',
    gap: theme.spacing(2),
  }),
})

// `pages.results` of the run's pinned test, in the window the telemetry tabs
// share. A step chooses its own window here.
export function PackRunResultsTab({
  id,
  search,
  onSearchChange,
}: {
  id: string
  search: PackResultsSearch
  onSearchChange: (next: Partial<PackResultsSearch>) => void
}) {
  const styles = useStyles2(getStyles)
  const { slug } = useTenant()
  const range = useTelemetryRange(slug, id, search, onSearchChange)
  return (
    <TelemetryLayout toolbar={<TelemetryToolbar range={range} />}>
      <div className={styles.body}>
        <PackRunPage
          slug={slug}
          id={id}
          surface="results"
          selection={search.pageTabs}
          onSelect={(next) => onSearchChange({ pageTabs: next })}
          start={range.start}
          end={range.end}
          height={320}
          timeline="widget"
          onStepWindow={(window) => onSearchChange(window)}
        />
      </div>
    </TelemetryLayout>
  )
}
