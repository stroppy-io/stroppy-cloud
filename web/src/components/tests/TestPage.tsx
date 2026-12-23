import { packQueries } from '@api/queries/packs'
import { testQueries } from '@api/queries/tests'
import { ErrorState } from '@app/ErrorState'
import { Page, PageFill } from '@app/Page'
import { PageHeader } from '@app/PageHeader'
import { Combobox } from '@components/Combobox'
import { browseVersion } from '@components/packs/list-model'
import {
  Badge,
  Button,
  Dropdown,
  EmptyState,
  LoadingPlaceholder,
  Menu,
  Tab,
  TabsBar,
} from '@grafana/ui'
import { wordIn } from '@helpers/pack-texts'
import { testName } from '@helpers/test-address'
import { useTenant } from '@hooks/useTenant'
import { useQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'
import { CopyTestModal } from './CopyTestModal'
import { TestLaunchDrawer } from './TestLaunchDrawer'
import { TestOverview } from './TestOverview'
import { TestPresets } from './TestPresets'
import { TestRuns } from './TestRuns'

const TABS = ['overview', 'presets', 'runs'] as const
const TAB_LABELS = { overview: 'tests.overview', presets: 'nav.presets', runs: 'nav.runs' } as const

// The page's address: the release shown (the newest when absent), the open
// tab and whether the launch form is open.
export const testPageSearch = z.object({
  version: z.string().optional().catch(undefined),
  tab: z.enum(TABS).optional().catch(undefined),
  launch: z.boolean().optional().catch(undefined),
})
export type TestPageSearch = z.infer<typeof testPageSearch>

const noTexts: ReadonlyMap<string, string> = new Map()

// A test: what it does and what it is put together from, its presets, its
// runs, and the way to launch it, read its code or make a copy of it.
export function TestPage({
  slug,
  owner,
  name,
  search,
  onSearchChange,
}: {
  slug: string
  owner: string
  name: string
  search: TestPageSearch
  onSearchChange: (next: Partial<TestPageSearch>) => void
}) {
  const { t, i18n } = useTranslation()
  const navigate = useNavigate()
  const { can } = useTenant()
  const [copying, setCopying] = useState(false)
  const entry = useQuery(testQueries.detail(slug, owner, name))
  const test = entry.data?.test
  const version = search.version ?? (test && browseVersion(test))
  const release = useQuery({
    ...packQueries.release(slug, owner, name, version ?? ''),
    enabled: !!version,
  })
  const words = useQuery({
    ...packQueries.texts(slug, owner, name, version ?? '', i18n.language),
    enabled: !!version,
  })
  const tab = search.tab ?? 'overview'
  const failed = [entry, release, words].find((query) => query.isError)
  if (failed)
    return (
      <Page width="wide">
        <ErrorState error={failed.error} onRetry={() => void failed.refetch()} />
      </Page>
    )
  if (!test)
    return (
      <Page width="wide">
        <LoadingPlaceholder text={t('common.misc.loading')} />
      </Page>
    )

  const manifest = release.data?.test
  const texts = words.data ?? noTexts
  const runnable = can('run') && !!manifest && !release.data?.yanked
  const openCode = () =>
    void navigate({ to: '/t/$slug/tests/edit', params: { slug }, search: { owner, name, version } })
  return (
    <Page width="wide" fill>
      <PageHeader
        icon="vial"
        title={texts.get('title') ?? (wordIn(test.title, i18n.language) || name)}
        subtitle={`${owner}/${name}`}
        badge={release.data?.yanked && <Badge color="orange" text={t('packs.release.yanked')} />}
        actions={
          <>
            <Combobox
              aria-label={t('packs.list.columns.versions')}
              width={16}
              value={version ?? null}
              options={test.versions.map((one) => ({ value: one.version, label: one.version }))}
              onChange={(one) => onSearchChange({ version: one.value })}
            />
            <Button
              variant="secondary"
              icon="brackets-curly"
              onClick={openCode}
              disabled={!version}
            >
              {t('packs.list.edit')}
            </Button>
            <Button
              icon="play"
              disabled={!runnable}
              onClick={() => onSearchChange({ launch: true })}
            >
              {t('packs.launch.action')}
            </Button>
            {can('edit-library') && version && (
              <Dropdown
                overlay={
                  <Menu>
                    <Menu.Item
                      icon="copy"
                      label={t('tests.copy.title')}
                      onClick={() => setCopying(true)}
                    />
                  </Menu>
                }
              >
                <Button
                  variant="secondary"
                  icon="ellipsis-v"
                  aria-label={t('common.actions.more')}
                />
              </Dropdown>
            )}
          </>
        }
      />
      <TabsBar>
        {TABS.map((id) => (
          <Tab
            key={id}
            label={t(TAB_LABELS[id])}
            active={id === tab}
            counter={id === 'runs' ? entry.data?.usage.runs : undefined}
            onChangeTab={() => onSearchChange({ tab: id === 'overview' ? undefined : id })}
          />
        ))}
      </TabsBar>
      {tab === 'runs' ? (
        <TestRuns slug={slug} test={testName(test)} />
      ) : tab === 'presets' ? (
        <TestPresets slug={slug} test={test} />
      ) : (
        <PageFill scroll>
          {!version ? (
            <EmptyState variant="completed" message={t('tests.noRelease')} />
          ) : !release.data || !manifest || words.isPending ? (
            <LoadingPlaceholder text={t('common.misc.loading')} />
          ) : (
            <TestOverview slug={slug} release={release.data} test={manifest} texts={texts} />
          )}
        </PageFill>
      )}
      {search.launch && manifest && version && (
        <TestLaunchDrawer
          key={version}
          address={{ slug, owner, name, version }}
          test={manifest}
          texts={texts}
          onClose={() => onSearchChange({ launch: undefined })}
        />
      )}
      {copying && version && (
        <CopyTestModal
          slug={slug}
          source={{ owner, name, version }}
          onClose={() => setCopying(false)}
        />
      )}
    </Page>
  )
}
