import { expect, it } from 'vitest'
import { rerunBody } from './rerun-model'

it('changes only name and keep on a new run of the pinned test', () => {
  expect(rerunBody({ name: ' next run ', keep: ' 1h0m0s ' })).toEqual({
    name: 'next run',
    keep: '1h0m0s',
  })
})

it('passes an explicitly cleared keep instead of inheriting the old value', () => {
  expect(rerunBody({ name: 'next run', keep: ' ' })).toEqual({ name: 'next run', keep: '' })
})
