import { describe, expect, it } from 'vitest'
import { runTitle, type TitledRun } from './run-title'

const t = (key: string) => `<${key}>`
const id = '5b2d9e4e-1e49-4505-9667-4d7c0e5b8ebb'
const pack = (title: Record<string, string>): TitledRun => ({
  id,
  pack: { test: 'demo/x@1.0.0', title, closure_sha256: 'sha256:0' },
})

describe('runTitle', () => {
  it.each<[string, TitledRun, string, string]>([
    ['the title of its test', pack({ en: 'Orders', ru: 'Заказы' }), 'ru-RU', 'Заказы'],
    ['English where the language has no word', pack({ en: 'Orders' }), 'ru', 'Orders'],
    ['the name of a test without a title', pack({}), 'en', 'demo/x'],
    [
      'the stand operation and its stand',
      { id, stand_op: { stand: 'lab', kind: 'enroll' } },
      'en',
      '<stands.opKind.enroll> · lab',
    ],
    ['the start of the id when nothing else is known', { id }, 'en', '5b2d9e4e'],
  ])('is %s', (_, run, language, want) => {
    expect(runTitle(run, language, t)).toBe(want)
  })
})
