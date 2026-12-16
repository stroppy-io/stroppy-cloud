// @vitest-environment jsdom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { expect, it } from 'vitest'
import { useStableCallback } from './useStableCallback'

// React tells act() apart from a stray update only with this flag.
Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true })

const seen: ((row: number) => string)[] = []

function Probe({ label }: { label: string }) {
  seen.push(useStableCallback((row: number) => `${label} ${row}`))
  return null
}

it('keeps one function that calls the latest render', () => {
  const root = createRoot(document.createElement('div'))
  act(() => root.render(<Probe label="first" />))
  act(() => root.render(<Probe label="second" />))
  expect(seen[0]).toBe(seen[1])
  expect(seen[0]?.(7)).toBe('second 7')
  act(() => root.unmount())
})
