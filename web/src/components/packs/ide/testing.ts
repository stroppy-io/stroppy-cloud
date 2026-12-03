// The run panel's model: which functions of a package are tests, and how
// the registry's check answer (`:check`, the same §7.3 checks and the
// *_test.star runs a publish does) reads as test results.

import type { Schemas } from '@api/types'

export type TestCase = Schemas['PackTestCase']
export type CheckResult = Schemas['PackPublishResult']

export interface DiscoveredTest {
  file: string
  name: string
  // 1-based line of the `def`.
  line: number
}

const TEST_FILE = /_test\.star$/
const DEF = /^def\s+(\w+)\s*\(/
const DECORATED = /^@test\b/

// discoverTests finds the tests of a package as stroppy runs them: a
// `test_*` function of a *_test.star file, or any function under `@test`.
export function discoverTests(files: Record<string, string>): DiscoveredTest[] {
  const out: DiscoveredTest[] = []
  for (const file of Object.keys(files).sort()) {
    const lines = files[file]?.split('\n') ?? []
    const testFile = TEST_FILE.test(file)
    for (let i = 0; i < lines.length; i++) {
      const match = DEF.exec(lines[i] ?? '')
      const name = match?.[1]
      if (!name) continue

      const previous = lines[i - 1]?.trim() ?? ''
      const decorated =
        DECORATED.test(previous) ||
        (testFile && previous === '' && DECORATED.test(lines[i - 2]?.trim() ?? ''))
      if ((testFile && name.startsWith('test_')) || decorated) {
        out.push({ file, name, line: i + 1 })
      }
    }
  }
  return out
}

export type TestOutcome = 'passed' | 'failed'

export function outcomeOf(test: TestCase): TestOutcome {
  return test.ok ? 'passed' : 'failed'
}

// messageOf is what the panel shows under a test: the error, then the detail.
export function messageOf(test: TestCase): string {
  return [test.error, test.detail]
    .filter((part) => typeof part === 'string' && part !== '')
    .join('\n')
}

export const testKey = (file: string, name: string): string => `${file}::${name}`

// failedIn names the tests to rerun after a run: the ones that failed.
export function failedIn(result: CheckResult): string[] {
  return result.tests.filter((test) => !test.ok).map((test) => testKey(test.file, test.name))
}
