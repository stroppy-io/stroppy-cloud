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
const DEF = /^def\s+(test_\w+)\s*\(/

// discoverTests finds the checks of a package or a test as stroppy runs
// them: a `test_*` function of a *_test.star file.
export function discoverTests(files: Record<string, string>): DiscoveredTest[] {
  const out: DiscoveredTest[] = []
  for (const file of Object.keys(files).sort()) {
    if (!TEST_FILE.test(file)) continue
    files[file]?.split('\n').forEach((text, at) => {
      const name = DEF.exec(text)?.[1]
      if (name) out.push({ file, name, line: at + 1 })
    })
  }
  return out
}

// messageOf is what the panel shows under a test: the error, then the detail.
export function messageOf(test: TestCase): string {
  return [test.error, test.detail]
    .filter((part) => typeof part === 'string' && part !== '')
    .join('\n')
}

export const testKey = (file: string, name: string): string => `${file}::${name}`
