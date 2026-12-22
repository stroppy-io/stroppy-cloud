// @vitest-environment jsdom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { describe, expect, it, vi } from 'vitest'
import '@lib/i18n'

vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
// jsdom has no matchMedia; @grafana/ui asks it while its modules load.
vi.stubGlobal('matchMedia', () => ({
  matches: false,
  addEventListener() {},
  removeEventListener() {},
}))
const { FailureOutput } = await import('./FailureOutput')

const lines = (n: number) => Array.from({ length: n }, (_, i) => `line ${i + 1}`)

function render(output: string) {
  const host = document.createElement('div')
  act(() => createRoot(host).render(<FailureOutput output={output} />))
  return {
    text: () => host.querySelector('pre')?.textContent?.split('\n'),
    button: () => host.querySelector('button'),
  }
}

describe('FailureOutput', () => {
  it('shows the last lines, and all of them on demand', () => {
    const view = render(lines(20).join('\n'))
    expect(view.text()).toEqual(['line 17', 'line 18', 'line 19', 'line 20'])
    act(() => view.button()?.click())
    expect(view.text()).toEqual(lines(20))
  })

  it('has nothing to unfold for a short output', () => {
    const view = render(lines(2).join('\n'))
    expect(view.text()).toEqual(lines(2))
    expect(view.button()).toBeNull()
  })
})
