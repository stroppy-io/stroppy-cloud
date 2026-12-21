import { describe, expect, it } from 'vitest'
import { fitColumns } from './fit'

const cards = [
  { width: '28%', minWidth: 340, maxWidth: 560 },
  { width: '44%', minWidth: 400, maxWidth: 820 },
  { width: '28%', minWidth: 300, maxWidth: 520 },
  { width: 44 },
]

describe('fitColumns', () => {
  it.each([
    ['a column at its minimum leaves the rest to the others', 1174, [340, 450, 300, 44], 1174],
    ['a box below every minimum holds them all', 900, [340, 400, 300, 44], 1124],
    ['a middle box splits the room by shares', 1840, [491, 772, 491, 44], 1838],
    ['a wide box stops at the ceilings', 2500, [560, 820, 520, 44], 1984],
  ])('%s', (_, box, widths, table) => {
    expect(fitColumns(cards, 40, box)).toEqual({ widths, table })
  })

  it('leaves columns without a ceiling to the browser', () => {
    const plain = [{ width: '30%' }, { width: 120 }]
    expect(fitColumns(plain, 0, 1000)).toEqual({ widths: ['30%', 120] })
  })

  it('waits for a measured box', () => {
    expect(fitColumns(cards, 40, 0)).toEqual({ widths: cards.map((c) => c.width) })
  })

  it('lets a flexible column fill the table', () => {
    expect(fitColumns([{ width: '50%', maxWidth: 300 }, {}], 0, 1000)).toEqual({
      widths: [300, undefined],
    })
  })
})
