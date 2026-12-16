import { expect, it } from 'vitest'
import { boardState } from './board-state'

it.each([
  ['success', false, 'pending', 'empty'],
  ['pending', false, 'pending', 'loading'],
  ['error', false, 'pending', 'error'],
  ['success', true, 'pending', 'loading'],
  ['success', true, 'error', 'error'],
  ['success', true, 'success', 'ready'],
] as const)('rated %s with name=%s and rows %s gives %s', (rated, name, rows, want) =>
  expect(boardState(rated, name, rows)).toBe(want)
)
