// What the Run button runs: every test, one file's cases or one case. The
// value is the selector the registry's check takes (host.Selection).
import type { TFunction } from 'i18next'
import { type DiscoveredTest, testKey } from './testing'

export interface RunTarget {
  label: string
  // '' is every test; a file name is its cases; file::name is one case.
  value: string
}

export const ALL_TESTS = ''

// runTargets lists the choices: all tests, then each test file with its cases.
export function runTargets(tests: DiscoveredTest[], t: TFunction): RunTarget[] {
  const files = [...new Set(tests.map((test) => test.file))].sort()
  const out: RunTarget[] = [{ label: t('packs.ide.toolbar.allTests'), value: ALL_TESTS }]
  for (const file of files) {
    out.push({ label: file, value: file })
    for (const test of tests.filter((candidate) => candidate.file === file)) {
      out.push({ label: `  ${test.name}`, value: testKey(file, test.name) })
    }
  }
  return out
}
