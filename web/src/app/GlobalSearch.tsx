import { type SearchHit, searchQuery } from '@api/queries/search'
import { css } from '@emotion/css'
import type { GrafanaTheme2, IconName } from '@grafana/data'
import { Input, Menu, Text, useStyles2 } from '@grafana/ui'
import { useTenant } from '@hooks/useTenant'
import { useDebouncedCallback } from '@tanstack/react-pacer'
import { useQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { forwardRef, useImperativeHandle, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

const GROUP_ICON: Record<SearchHit['group'], IconName> = {
  runs: 'play',
  presets: 'bookmark',
  matrices: 'table',
  tests: 'vial',
  packs: 'layers-alt',
}

const getStyles = (theme: GrafanaTheme2) => ({
  wrap: css({ position: 'relative', flex: 1, maxWidth: 520, minWidth: 200 }),
  // Positioned container for a grafana Menu; the menu itself brings its own surface styling.
  pop: css({
    position: 'absolute',
    top: `calc(100% + ${theme.spacing(0.5)})`,
    left: 0,
    right: 0,
    zIndex: theme.zIndex.dropdown,
    maxHeight: 480,
    overflowY: 'auto',
    borderRadius: theme.shape.radius.default,
    boxShadow: theme.shadows.z3,
  }),
  foot: css({
    padding: theme.spacing(0.75, 1.5),
    borderTop: `1px solid ${theme.colors.border.weak}`,
    background: theme.colors.background.elevated,
  }),
})

export interface GlobalSearchHandle {
  focus: () => void
}

const GROUPS = ['runs', 'tests', 'presets', 'matrices', 'packs'] as const

// Header search: debounced lookup across runs, tests, presets, matrices and packages of the current tenant,
// grouped Menu, arrow keys + Enter, Escape closes. Enter with no selection opens the runs list filtered.
export const GlobalSearch = forwardRef<GlobalSearchHandle>(function GlobalSearch(_props, ref) {
  const styles = useStyles2(getStyles)
  const { t } = useTranslation()
  const { slug } = useTenant()
  const navigate = useNavigate()
  const inputRef = useRef<HTMLInputElement>(null)
  const popRef = useRef<HTMLDivElement>(null)
  const [value, setValue] = useState('')
  const [q, setQ] = useState('')
  const [open, setOpen] = useState(false)
  // The highlighted hit belongs to the list it was picked in: a new list
  // starts at its first hit.
  const [picked, setPicked] = useState<{ list: SearchHit[] | undefined; index: number }>({
    list: undefined,
    index: 0,
  })
  useImperativeHandle(ref, () => ({ focus: () => inputRef.current?.focus() }))
  const debounced = useDebouncedCallback((v: string) => setQ(v.trim()), { wait: 250 })
  const hits = useQuery(searchQuery(slug, q))
  const items = hits.data ?? []
  const active = picked.list === hits.data ? picked.index : 0
  const setActive = (next: number | ((index: number) => number)) =>
    setPicked({
      list: hits.data,
      index: typeof next === 'function' ? next(active) : next,
    })

  const go = (h: SearchHit) => {
    setOpen(false)
    setValue('')
    setQ('')
    inputRef.current?.blur()
    void navigate(h.location)
  }
  const onKey = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'ArrowDown') {
      e.preventDefault()
      setActive((a) => Math.min(items.length - 1, a + 1))
    } else if (e.key === 'ArrowUp') {
      e.preventDefault()
      setActive((a) => Math.max(0, a - 1))
    } else if (e.key === 'Enter') {
      if (items[active]) go(items[active])
      else if (value.trim()) {
        setOpen(false)
        void navigate({
          to: '/t/$slug/runs' as never,
          params: { slug } as never,
          search: { search: value.trim() } as never,
        })
        inputRef.current?.blur()
      }
    } else if (e.key === 'Escape') {
      setOpen(false)
      inputRef.current?.blur()
    }
  }

  const grouped = GROUPS.map((g) => ({ g, list: items.filter((h) => h.group === g) })).filter(
    (x) => x.list.length
  )
  let idx = -1
  return (
    <div className={styles.wrap}>
      <Input
        ref={inputRef}
        value={value}
        placeholder={t('nav.search')}
        aria-label={t('common.actions.search')}
        suffix={
          <Text variant="bodySmall" color="secondary">
            /
          </Text>
        }
        loading={hits.isFetching}
        onChange={(e) => {
          setValue(e.currentTarget.value)
          debounced(e.currentTarget.value)
          setOpen(true)
        }}
        onFocus={() => setOpen(true)}
        onBlur={(e) => {
          // Focus moving onto a result (click on a Menu.Item) keeps the list open until it navigates.
          if (popRef.current?.contains(e.relatedTarget as Node | null)) return
          window.setTimeout(() => setOpen(false), 150)
        }}
        onKeyDown={onKey}
      />
      {open && q.length >= 2 && (
        <div className={styles.pop} ref={popRef}>
          <Menu ariaLabel={t('common.actions.search')}>
            {grouped.map(({ g, list }) => (
              <Menu.Group key={g} label={t(`nav.searchGroups.${g}`)}>
                {list.map((h) => {
                  idx += 1
                  const i = idx
                  const status = h.status ? t(`common.status.${h.status}`) : undefined
                  return (
                    <Menu.Item
                      key={`${h.group}-${h.id}`}
                      label={h.title}
                      description={[h.subtitle, status].filter(Boolean).join(' · ') || undefined}
                      icon={GROUP_ICON[h.group]}
                      active={i === active}
                      onClick={() => go(h)}
                    />
                  )
                })}
              </Menu.Group>
            ))}
            {!items.length && !hits.isFetching && (
              <Menu.Item label={t('nav.searchEmpty')} disabled />
            )}
          </Menu>
          {items.length > 0 && (
            <div className={styles.foot}>
              <Text variant="bodySmall" color="secondary">
                {t('nav.searchHintEnter')}
              </Text>
            </div>
          )}
        </div>
      )}
    </div>
  )
})
