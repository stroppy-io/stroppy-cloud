import { meQueries } from '@api/queries/me'
import { Page } from '@app/Page'
import { PageHeader } from '@app/PageHeader'
import { useTenant } from '@hooks/useTenant'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'
import { PackRatingBoard } from './PackRatingBoard'

export const ratingSearchSchema = z.object({
  period: z.enum(['7d', '30d', '90d', '1y', 'all']).default('30d').catch('30d'),
  pack: z.string().optional().catch(undefined),
  packScope: z.enum(['tenant', 'global']).optional().catch(undefined),
  packOrigin: z.enum(['brought', 'provisioned']).optional().catch(undefined),
})
export type RatingSearch = z.infer<typeof ratingSearchSchema>

export function RatingPage({
  search,
  onSearchChange,
}: {
  search: RatingSearch
  onSearchChange: (next: Partial<RatingSearch>) => void
}) {
  const { t } = useTranslation()
  const { slug } = useTenant()
  const config = useQuery(meQueries.publicConfig())
  const globalEnabled = config.data?.public_rating_enabled ?? false
  return (
    <Page width="wide" fill>
      <PageHeader title={t('results.rating.title')} icon="star" />
      <PackRatingBoard
        slug={slug}
        search={search}
        onSearchChange={onSearchChange}
        globalEnabled={globalEnabled}
      />
    </Page>
  )
}
