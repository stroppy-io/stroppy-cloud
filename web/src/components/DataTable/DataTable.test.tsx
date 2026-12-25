// @vitest-environment jsdom
import { act, type ReactNode, useEffect } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

// React tells act() apart from a stray update only with this flag.
Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true })

// jsdom has no matchMedia; @grafana/ui asks it while its modules load.
Object.defineProperty(window, 'matchMedia', {
  value: () => ({ matches: false, addEventListener() {}, removeEventListener() {} }),
})
vi.stubGlobal(
  'ResizeObserver',
  class {
    observe() {}
    disconnect() {}
  }
)
// The lower edge as the test moves it: every observer hears it at once.
const edges = new Set<(entries: { isIntersecting: boolean }[]) => void>()
vi.stubGlobal(
  'IntersectionObserver',
  class {
    constructor(private readonly hear: (entries: { isIntersecting: boolean }[]) => void) {}
    observe() {
      edges.add(this.hear)
    }
    disconnect() {
      edges.delete(this.hear)
    }
  }
)
vi.mock('@tanstack/react-router', () => ({ useRouter: () => ({ history: { push() {} } }) }))

const { DataTable } = await import('./DataTable')
const { col } = await import('./columns')

interface Row {
  id: string
}

const mounted = vi.fn()
function Chart({ value }: { value: number }) {
  useEffect(() => mounted(), [])
  return <span>{value}</span>
}

let host: HTMLElement
let root: Root
const render = (node: ReactNode) => act(() => root.render(node))
const reachEnd = (isIntersecting = true) =>
  act(() => {
    for (const hear of [...edges]) hear([{ isIntersecting }])
  })

beforeEach(() => {
  host = document.createElement('div')
  document.body.append(host)
  root = createRoot(host)
})
afterEach(() => {
  act(() => root.unmount())
  host.remove()
})

it('keeps the cells mounted when the columns are made again', () => {
  const table = (value: number) => (
    <DataTable<Row>
      columns={[col.custom<Row>({ id: 'c', header: 'C', cell: () => <Chart value={value} /> })]}
      data={[{ id: 'a' }]}
      getRowId={(r) => r.id}
    />
  )
  render(table(1))
  render(table(2))
  expect(host.textContent).toContain('2')
  expect(mounted).toHaveBeenCalledOnce()
})

const more = (over: object = {}) => ({
  hasNextPage: true,
  isFetchingNextPage: false,
  isFetchNextPageError: false,
  fetchNextPage: vi.fn(),
  ...over,
})
const list = (query: ReturnType<typeof more>) => (
  <DataTable<Row>
    columns={[col.text<Row>({ id: 'id', header: 'ID', value: (r) => r.id })]}
    data={[{ id: 'a' }]}
    getRowId={(r) => r.id}
    more={query}
  />
)

it('loads the next page once the lower edge is reached', () => {
  const query = more()
  render(list(query))
  reachEnd(false)
  expect(query.fetchNextPage).not.toHaveBeenCalled()
  reachEnd()
  expect(query.fetchNextPage).toHaveBeenCalledOnce()
})

it('asks again only after the page came, while the edge is still in view', () => {
  render(list(more()))
  render(list(more({ isFetchingNextPage: true })))
  expect(edges.size).toBe(0)
  render(list(more()))
  expect(edges.size).toBe(1)
})

it('leaves a refused page to the button', () => {
  const query = more({ isFetchNextPageError: true })
  render(list(query))
  expect(edges.size).toBe(0)
  act(() => host.querySelector('button')?.click())
  expect(query.fetchNextPage).toHaveBeenCalledOnce()
})

it('has neither edge nor button on the last page', () => {
  render(list(more({ hasNextPage: false })))
  expect(edges.size).toBe(0)
  expect(host.querySelector('button')).toBeNull()
})
