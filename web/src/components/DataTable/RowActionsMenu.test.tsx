// @vitest-environment jsdom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { expect, it, vi } from 'vitest'

// React tells act() apart from a stray update only with this flag.
Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true })

// jsdom has no matchMedia; @grafana/ui asks it while its modules load.
Object.defineProperty(window, 'matchMedia', {
  value: () => ({ matches: false, addEventListener() {}, removeEventListener() {} }),
})
const { RowActionsMenu } = await import('./RowActionsMenu')

const menuItems = () => document.querySelectorAll('[role="menuitem"]')

it('runs the chosen action and closes the menu', () => {
  const onCopy = vi.fn()
  const host = document.createElement('div')
  document.body.append(host)
  const root = createRoot(host)
  act(() =>
    root.render(
      <RowActionsMenu title="run" actions={[{ key: 'copy', label: 'Copy ID', onClick: onCopy }]} />
    )
  )
  act(() => host.querySelector('button')?.click())
  const item = [...menuItems()].find((e) => e.textContent?.includes('Copy ID'))
  expect(item).toBeDefined()
  act(() => item?.dispatchEvent(new MouseEvent('click', { bubbles: true })))
  expect(onCopy).toHaveBeenCalledOnce()
  expect(menuItems()).toHaveLength(0)
  act(() => root.unmount())
  host.remove()
})
