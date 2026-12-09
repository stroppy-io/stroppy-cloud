import { packQueries } from '@api/queries/packs'
import { useQueries } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'

export function usePackDictionaries(slug: string, addresses: readonly string[]) {
  const { i18n } = useTranslation()
  const releases = [...new Set(addresses)]
  return useQueries({
    queries: releases.map((address) => {
      const [owner = '', name = '', version = ''] = address.split(/[/@]/)
      return packQueries.texts(slug, owner, name, version, i18n.language)
    }),
    combine: (results) =>
      new Map(
        releases.flatMap((release, index) => {
          const dictionary = results[index]?.data
          return dictionary ? [[release, dictionary] as const] : []
        })
      ),
  })
}
