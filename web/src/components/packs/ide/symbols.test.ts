import { describe, expect, it } from 'vitest'
import { outlineOf, pathAt, SYMBOL_KIND } from './symbols'

const range = (line: number, endLine: number) => ({
  start: { line, character: 0 },
  end: { line: endLine, character: 0 },
})

describe('outlineOf', () => {
  it('keeps the tree of document symbols at their names', () => {
    const outline = outlineOf([
      {
        name: 'run',
        detail: 'def run(ctx, i, st)',
        kind: SYMBOL_KIND.function,
        range: range(23, 30),
        selectionRange: { start: { line: 23, character: 4 }, end: { line: 23, character: 7 } },
        children: [
          {
            name: 'r',
            kind: SYMBOL_KIND.variable,
            range: range(24, 25),
            selectionRange: range(24, 24),
          },
        ],
      },
    ])
    expect(outline).toEqual([
      {
        name: 'run',
        detail: 'def run(ctx, i, st)',
        kind: SYMBOL_KIND.function,
        line: 23,
        character: 4,
        endLine: 30,
        children: [
          {
            name: 'r',
            detail: undefined,
            kind: SYMBOL_KIND.variable,
            line: 24,
            character: 0,
            endLine: 25,
            children: [],
          },
        ],
      },
    ])
  })

  it('flat symbols become one level; no answer is no outline', () => {
    expect(
      outlineOf([
        {
          name: 'tps',
          kind: SYMBOL_KIND.variable,
          location: { uri: 'file:///x', range: range(3, 3) },
        },
      ])
    ).toEqual([
      { name: 'tps', kind: SYMBOL_KIND.variable, line: 3, character: 0, endLine: 3, children: [] },
    ])
    expect(outlineOf(null)).toEqual([])
  })
})

describe('pathAt', () => {
  const outline = [
    { name: 'a', kind: 12, line: 0, character: 0, endLine: 1, children: [] },
    {
      name: 'run',
      kind: 12,
      line: 3,
      character: 0,
      endLine: 9,
      children: [{ name: 'inner', kind: 12, line: 5, character: 0, endLine: 6, children: [] }],
    },
  ]

  it.each([
    [0, ['a']],
    [4, ['run']],
    [5, ['run', 'inner']],
    [2, []],
  ])('line %i is inside %j', (line, names) => {
    expect(pathAt(outline, line).map((symbol) => symbol.name)).toEqual(names)
  })
})
