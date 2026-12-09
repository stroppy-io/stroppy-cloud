import { ratingQueries } from '@api/queries/results'
import { useQueries } from '@tanstack/react-query'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

// The words of system package releases (`stroppy/<name>@<version>`) a public
// board shows: the titles of its tests, ranks and inputs, in the reader's
// language. One release is one query; a release without an answer reads by
// its keys.
export function usePublicPackTexts(addresses: readonly string[]) {
  const { i18n } = useTranslation()
  const releases = useMemo(() => [...new Set(addresses)], [addresses])
  return useQueries({
    queries: releases.map((address) => {
      const [, name = '', version = ''] = address.split(/[/@]/)
      // The public door serves system lines only: owner stroppy.
      return ratingQueries.publicTexts(name, version)
    }),
    combine: (results) =>
      new Map(
        releases.flatMap((release, index) => {
          const byLanguage = results[index]?.data?.texts
          const language = byLanguage?.[i18n.language.split('-')[0] === 'ru' ? 'ru' : 'en']
          const dictionary = language ?? byLanguage?.en
          return dictionary
            ? [
                [
                  release,
                  new Map(Object.entries(dictionary)) as ReadonlyMap<string, string>,
                ] as const,
              ]
            : []
        })
      ),
  })
}
