import { keys } from '@api/queries/keys'
import { packQueries } from '@api/queries/packs'
import { type Preset, presetMutations, presetQueries } from '@api/queries/presets'
import { exampleQueries } from '@api/queries/results'
import { providerQueries } from '@api/queries/settings'
import type { Example } from '@api/types'
import { ChoiceCard, choiceGrid } from '@components/ChoiceCard'
import type { CellLink } from '@components/DataTable/cells'
import { col } from '@components/DataTable/columns'
import { DataTable } from '@components/DataTable/DataTable'
import { DataTableToolbar } from '@components/DataTable/Toolbar'
import { ExampleGroups } from '@components/examples/ExampleGroups'
import { QuickRunModal } from '@components/examples/QuickRunModal'
import { browseLink, browseVersion, filterPackages } from '@components/packs/list-model'
import { filterPresets } from '@components/presets/preset-list-model'
import { css } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import { Button, EmptyState, Icon, LoadingPlaceholder, Tab, TabsBar, useStyles2 } from '@grafana/ui'
import { inputEntries } from '@helpers/test-address'
import { useInputWords } from '@hooks/useInputWords'
import { useMe } from '@hooks/useMe'
import { useTenant } from '@hooks/useTenant'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { type ReactNode, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'
import { AppLink } from './AppLink'
import { ErrorState } from './ErrorState'
import { Page, PageFill } from './Page'
import { PageHeader } from './PageHeader'
import { toast } from './Toaster'

const sources = ['presets', 'examples', 'packs'] as const
export const launchSearch = z.object({
  source: z.enum(sources).optional().catch(undefined),
  q: z.string().optional().catch(undefined),
})
type Search = z.infer<typeof launchSearch>

const getStyles = (theme: GrafanaTheme2) => ({
  grid: css([choiceGrid(theme), { paddingBottom: theme.spacing(2) }]),
})

// Where a run starts: a saved preset in one click, an example as it is or
// opened in the editor first, or a test of a package.
export function LaunchPage({
  slug,
  search,
  onChange,
}: {
  slug: string
  search: Search
  onChange: (search: Search) => void
}) {
  const { t } = useTranslation()
  const presets = useQuery(presetQueries.list(slug, undefined))
  const source =
    search.source ?? (presets.isSuccess && !presets.data.items.length ? 'examples' : 'presets')
  const q = search.q ?? ''
  return (
    <Page width="wide" fill>
      <PageHeader title={t('nav.launch')} subtitle={t('nav.launchSource')} icon="play" />
      <TabsBar>
        {sources.map((item) => (
          <Tab
            key={item}
            label={t(`nav.${item}`)}
            active={item === source}
            onChangeTab={() => onChange({ source: item })}
          />
        ))}
      </TabsBar>
      <DataTableToolbar
        key={source}
        search={q}
        onSearch={(text) => onChange({ source, q: text || undefined })}
        searchPlaceholder={t('nav.findSource')}
      />
      {source === 'presets' && (
        <PresetChoices
          slug={slug}
          q={q}
          onClear={() => onChange({ source })}
          onExamples={() => onChange({ source: 'examples' })}
        />
      )}
      {source === 'examples' && (
        <ExampleChoices slug={slug} q={q} onClear={() => onChange({ source })} />
      )}
      {source === 'packs' && <PackChoices slug={slug} q={q} onClear={() => onChange({ source })} />}
    </Page>
  )
}

function PresetChoices({
  slug,
  q,
  onClear,
  onExamples,
}: {
  slug: string
  q: string
  onClear: () => void
  onExamples: () => void
}) {
  const { t } = useTranslation()
  const styles = useStyles2(getStyles)
  const navigate = useNavigate()
  const client = useQueryClient()
  const { can } = useTenant()
  const list = useQuery(presetQueries.list(slug, undefined))
  const providers = useQuery(providerQueries.list(slug))
  const inputName = useInputWords(slug, list.data?.items.map((preset) => preset.test) ?? [])
  const launch = useMutation({
    mutationFn: (preset: Preset) => presetMutations.run(slug, preset.id, crypto.randomUUID()),
    onSuccess: async ({ id }) => {
      await client.invalidateQueries({ queryKey: keys.t(slug) })
      void navigate({ to: '/t/$slug/runs/$id', params: { slug, id } })
    },
    onError: (e) => toast.error(e),
  })
  if (list.isPending) return <LoadingPlaceholder text={t('common.misc.loading')} />
  if (list.isError) return <ErrorState error={list.error} onRetry={() => void list.refetch()} />
  const shown = filterPresets(list.data.items, q)
  if (!shown.length)
    return (
      <Nothing
        message={t(q ? 'common.empty.filtered' : 'presets.list.empty')}
        filtered={!!q}
        onClear={onClear}
        action={
          <Button icon="book-open" onClick={onExamples}>
            {t('nav.pickExample')}
          </Button>
        }
      />
    )
  return (
    <PageFill scroll>
      <div className={styles.grid}>
        {shown.map((preset) => {
          const profile = providers.data?.data.find((p) => p.id === preset.provider_profile_id)
          const starting = launch.isPending && launch.variables?.id === preset.id
          return (
            <ChoiceCard
              key={preset.id}
              title={
                <AppLink to="/t/$slug/presets/$id" params={{ slug, id: preset.id }}>
                  {preset.name}
                </AppLink>
              }
              meta={preset.test}
              description={profile && t('nav.launchProfile', { name: profile.name })}
              values={inputEntries(preset.inputs).map(([key, value]) => [
                inputName(preset.test, key),
                value,
              ])}
              actions={
                <>
                  {can('run') && (
                    <Button
                      size="sm"
                      variant="secondary"
                      icon={starting ? 'spinner' : 'play'}
                      disabled={launch.isPending}
                      onClick={() => launch.mutate(preset)}
                    >
                      {t('presets.run')}
                    </Button>
                  )}
                  <Button
                    size="sm"
                    variant="secondary"
                    fill="text"
                    icon="pen"
                    onClick={() =>
                      void navigate({ to: '/t/$slug/presets/$id', params: { slug, id: preset.id } })
                    }
                  >
                    {t('nav.configure')}
                  </Button>
                </>
              }
            />
          )
        })}
      </div>
    </PageFill>
  )
}

function ExampleChoices({ slug, q, onClear }: { slug: string; q: string; onClear: () => void }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const me = useMe()
  const { can } = useTenant()
  const list = useQuery(exampleQueries.list())
  const inputName = useInputWords(slug, list.data?.data.map((example) => example.test) ?? [])
  const [quick, setQuick] = useState<Example>()
  if (list.isPending) return <LoadingPlaceholder text={t('common.misc.loading')} />
  if (list.isError) return <ErrorState error={list.error} onRetry={() => void list.refetch()} />
  const needle = q.trim().toLowerCase()
  const shown = list.data.data.filter((e) =>
    `${t(`examples.items.${e.id}.title`)} ${e.test}`.toLowerCase().includes(needle)
  )
  if (!shown.length)
    return (
      <Nothing
        message={t(q ? 'common.empty.filtered' : 'examples.empty.none')}
        filtered={!!q}
        onClear={onClear}
      />
    )
  return (
    <PageFill scroll>
      <ExampleGroups
        examples={shown}
        inputName={inputName}
        actions={(example) => (
          <>
            {can('run') && (
              <Button size="sm" variant="secondary" icon="play" onClick={() => setQuick(example)}>
                {t('examples.actions.quickRun')}
              </Button>
            )}
            <Button
              size="sm"
              variant="secondary"
              fill="text"
              icon="pen"
              onClick={() =>
                void navigate({
                  to: '/t/$slug/presets/$id',
                  params: { slug, id: 'new' },
                  search: { example: example.id },
                })
              }
            >
              {t('nav.configure')}
            </Button>
          </>
        )}
      />
      {quick && (
        <QuickRunModal
          example={quick}
          tenants={me.tenants}
          defaultSlug={slug}
          onClose={() => setQuick(undefined)}
        />
      )}
    </PageFill>
  )
}

type PackRow = { id: string; name: string; version: string; description: string; link: CellLink }

function PackChoices({ slug, q, onClear }: { slug: string; q: string; onClear: () => void }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const packs = useQuery(packQueries.list(slug))
  const rows = filterPackages(packs.data?.data ?? [], q).flatMap((p): PackRow[] => {
    const version = browseVersion(p)
    return version
      ? [
          {
            id: `${p.owner}/${p.name}`,
            name: `${p.owner}/${p.name}`,
            version,
            description: p.description ?? '',
            link: browseLink(slug, p),
          },
        ]
      : []
  })
  return (
    <DataTable<PackRow>
      fill
      loading={packs.isPending}
      error={packs.error}
      onRetry={() => void packs.refetch()}
      columns={[
        col.identity<PackRow>({
          id: 'name',
          header: t('nav.packs'),
          render: (row) => ({ title: row.name, subtitle: row.version, link: row.link }),
        }),
        col.text<PackRow>({
          id: 'description',
          header: t('presets.form.description'),
          value: (row) => row.description || '—',
        }),
        col.custom<PackRow>({
          id: 'open',
          header: '',
          width: 160,
          cell: (row) => (
            <Button
              size="sm"
              variant="secondary"
              data-no-row-click
              onClick={() => void navigate(row.link)}
            >
              {t('nav.tests')}
            </Button>
          ),
        }),
      ]}
      data={rows}
      getRowId={(row) => row.id}
      filtered={!!q}
      onClearFilters={onClear}
      empty={{ message: t('packs.list.empty') }}
      aria-label={t('nav.packs')}
    />
  )
}

// Nothing to choose: either the search hid it, or there is nothing yet.
function Nothing({
  message,
  filtered,
  onClear,
  action,
}: {
  message: string
  filtered: boolean
  onClear: () => void
  action?: ReactNode
}) {
  const { t } = useTranslation()
  return (
    <EmptyState
      variant={filtered ? 'not-found' : 'call-to-action'}
      message={message}
      image={<Icon name="play" size="xxxl" />}
      button={
        filtered ? (
          <Button variant="secondary" icon="times" onClick={onClear}>
            {t('common.empty.clearFilters')}
          </Button>
        ) : (
          action
        )
      }
    />
  )
}
