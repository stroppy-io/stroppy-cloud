// @vitest-environment jsdom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { expect, it, vi } from 'vitest'

// React tells act() apart from a stray update only with this flag.
Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true })

// jsdom has none of these; @grafana/ui and its list ask for them.
Object.defineProperty(window, 'matchMedia', {
  value: () => ({ matches: false, addEventListener() {}, removeEventListener() {} }),
})
class Observer {
  observe() {}
  unobserve() {}
  disconnect() {}
}
Object.assign(globalThis, { ResizeObserver: Observer, IntersectionObserver: Observer })
Object.defineProperty(document, 'fonts', { value: { ready: Promise.resolve() } })
Object.assign(HTMLCanvasElement.prototype, {
  getContext: () => ({ measureText: () => ({ width: 0 }) }),
})
const { Combobox } = await import('./Combobox')

const options = ['alpha', 'beta', 'gamma'].map((value) => ({ value, label: value }))

it.each([
  ['chooses the only match while the first option is set', 'alpha', [['beta']]],
  ['chooses nothing when the highlight fell off the filtered list', 'gamma', []],
])('%s', async (_, value, chosen) => {
  const seen = vi.fn()
  const host = document.createElement('div')
  document.body.append(host)
  const root = createRoot(host)
  await act(async () =>
    root.render(
      <Combobox options={options} value={value} onChange={(option) => seen(option.value)} />
    )
  )
  const input = host.querySelector('input')
  await act(async () => input?.click())
  await act(async () => {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')?.set?.call(input, 'beta')
    input?.dispatchEvent(new Event('input', { bubbles: true }))
  })
  await act(async () => {
    input?.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }))
  })
  expect(seen.mock.calls).toEqual(chosen)
  await act(async () => root.unmount())
  host.remove()
})
