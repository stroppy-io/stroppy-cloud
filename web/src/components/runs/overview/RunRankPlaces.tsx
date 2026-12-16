import { ratingQueries } from '@api/queries/results'
import { AppLink } from '@app/AppLink'
import { KeyValueList } from '@components/KeyValueList'
import { inputWord } from '@helpers/pack-texts'
import { representedRanks } from '@helpers/run-ranking'
import { inputSummary, type TestAddress } from '@helpers/test-address'
import { usePackDictionaries } from '@hooks/usePackDictionaries'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'

export function RunRankPlaces({
  slug,
  test,
  runId,
}: {
  slug: string
  test: TestAddress
  runId: string
}) {
  const { t } = useTranslation()
  const ranking = useQuery(
    ratingQueries.packagePreview(slug, { owner: test.owner, name: test.name, test: test.key })
  )
  const places = representedRanks(ranking.data?.data ?? [], runId)
  const texts = usePackDictionaries(
    slug,
    places.map((place) => place.pack)
  )
  if (!places.length) return null

  return (
    <KeyValueList
      title={t('runs.overview.rating.places')}
      items={places.map((place) => {
        const context = inputSummary(
          { ...place.labels, ...place.compare, ...place.partition },
          3,
          (key) => inputWord(texts.get(place.pack), place.test, key)
        )
        return {
          label: texts.get(place.pack)?.get(`ranks.${place.key}`) ?? place.key,
          value: (
            <AppLink
              to="/t/$slug/rating"
              params={{ slug }}
              search={{ pack: `${test.owner}/${test.name}` }}
            >
              {t('runs.overview.rating.place', { rank: place.rank })}
              {context && ` · ${context}`}
            </AppLink>
          ),
        }
      })}
    />
  )
}
