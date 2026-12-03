import { readFileSync } from 'node:fs'
import { createRequire } from 'node:module'
import { dirname, join } from 'node:path'
import { describe, expect, test } from 'vitest'

// The stylesheet as the build inlines it (?inline); Vitest does not inline
// css imports, so the file is read as it is.
const layout = readFileSync(new URL('./layout.css', import.meta.url), 'utf8')

// The library augments the workbench container with its default markup and
// styles the parts; the boxes around the parts are ours (layout.css). Every
// box of the markup gets a rule, so a box the library adds is caught here.
// The markup is read from the installed library: importing its module pulls
// the whole workbench into the test environment.
function defaultBoxes(): string[] {
  const require = createRequire(import.meta.url)
  const lib = join(
    dirname(require.resolve('monaco-languageclient/vscodeApiWrapper')),
    'viewsService.js'
  )
  const source = readFileSync(lib, 'utf8')

  return [...source.matchAll(/id="([^"]+)"/g)].map((m) => m[1])
}

describe('the workbench layout', () => {
  test('the default markup has boxes to lay out', () => {
    const boxes = defaultBoxes()
    expect(boxes.length).toBeGreaterThan(5)
    expect(boxes).toContain('workbench-container')
  })

  test.each(defaultBoxes())('#%s has a rule', (id) => {
    expect(layout).toContain(`#${id}`)
  })

  test('the container fills its root and the top row shares the space', () => {
    const rule = (selector: string): string => {
      const start = layout.indexOf(`${selector} {`)
      expect(start, selector).toBeGreaterThan(-1)

      return layout.slice(start, layout.indexOf('}', start))
    }
    expect(rule('#workbench-container')).toMatch(/height: 100%/)
    expect(rule('#workbench-top')).toMatch(/display: flex/)
    expect(rule('#editorsDiv')).toMatch(/flex: 1 1 auto/)
    expect(rule('#editorsDiv')).toMatch(/min-width: 0/)
  })
})
