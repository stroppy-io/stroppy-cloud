import { css } from '@emotion/css'
import { Button, Stack } from '@grafana/ui'
import type { InfiniteQueryObserverBaseResult } from '@tanstack/react-query'
import { useEffect, useRef } from 'react'
import { useTranslation } from 'react-i18next'

// The part of an infinite query a list needs to go on.
export type MoreQuery = Pick<
  InfiniteQueryObserverBaseResult,
  'hasNextPage' | 'isFetchingNextPage' | 'isFetchNextPageError'
> & { fetchNextPage: () => unknown }

// How far above the end of the list the next page is asked for, in pixels.
const AHEAD = 600

const edge = css({ position: 'relative' })
const reach = css({
  position: 'absolute',
  bottom: 0,
  width: 1,
  height: AHEAD,
  pointerEvents: 'none',
})

function Edge({ onReach }: { onReach: () => void }) {
  const ref = useRef<HTMLDivElement>(null)
  const latest = useRef(onReach)
  latest.current = onReach
  useEffect(() => {
    if (!ref.current) return
    const observer = new IntersectionObserver((entries) => {
      if (entries.some((entry) => entry.isIntersecting)) latest.current()
    })
    observer.observe(ref.current)
    return () => observer.disconnect()
  }, [])
  return (
    <div className={edge} aria-hidden>
      <div ref={ref} className={reach} />
    </div>
  )
}

// Stands at the end of the scrolled rows and asks for the next page when it
// comes into view. It is gone while a page is on its way, so a page that does
// not fill the screen brings the next one; a refused page waits for the button.
export function ListEdge({ query }: { query: MoreQuery }) {
  if (!query.hasNextPage || query.isFetchingNextPage || query.isFetchNextPageError) return null
  return <Edge onReach={() => void query.fetchNextPage()} />
}

// The same by hand: how many rows are shown and the button for more.
export function LoadMoreButton({ query, count }: { query: MoreQuery; count?: number }) {
  const { t } = useTranslation()
  if (!query.hasNextPage) return null
  return (
    <Stack justifyContent={count === undefined ? 'center' : 'space-between'} alignItems="center">
      {count !== undefined && <span>{t('common.misc.showing', { count })}</span>}
      <Button
        size="sm"
        variant="secondary"
        icon={query.isFetchingNextPage ? 'spinner' : undefined}
        onClick={() => void query.fetchNextPage()}
        disabled={query.isFetchingNextPage}
      >
        {t('common.actions.loadMore')}
      </Button>
    </Stack>
  )
}

// Both for a list that is not a table.
export function LoadMore({ query }: { query: MoreQuery }) {
  if (!query.hasNextPage) return null
  return (
    <div>
      <ListEdge query={query} />
      <LoadMoreButton query={query} />
    </div>
  )
}
