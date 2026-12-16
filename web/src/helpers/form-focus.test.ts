// @vitest-environment jsdom
import { expect, it } from 'vitest'
import { focusFirstInvalid } from './form'

it('focuses the invalid field that comes first on the page, whatever order the form lists them', () => {
  document.body.innerHTML = '<input id="target"><input id="cron"><input id="name">'
  focusFirstInvalid(['name', 'target'], document)
  expect(document.activeElement?.id).toBe('target')
})

it('skips a field that has no control by its name', () => {
  document.body.innerHTML = '<input id="name">'
  focusFirstInvalid(['missing', 'name'], document)
  expect(document.activeElement?.id).toBe('name')
})
