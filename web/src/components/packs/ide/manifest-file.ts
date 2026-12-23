// The manifest of a release, read and written as text: `pack(...)` of
// pack.star names a package, `test(...)` of test.star a test.
type Texts = Readonly<Record<string, string>>
type Field = 'name' | 'version'

const MANIFESTS = ['test.star', 'pack.star'] as const
export type ManifestFile = (typeof MANIFESTS)[number]

export const isManifest = (path: string): boolean => MANIFESTS.some((file) => file === path)

// The manifest among the files; nothing when they hold none.
export function manifestFile(files: Texts): ManifestFile | undefined {
  return MANIFESTS.find((file) => file in files)
}

// test("owner/name", "X.Y.Z", …): the name and the version come first.
const POSITIONAL = /(\btest\(\s*")([^"]*)("\s*,\s*")([^"]*)(")/
const KEYWORD: Record<Field, RegExp> = {
  name: /(\bname\s*=\s*")([^"]*)(")/,
  version: /(\bversion\s*=\s*")([^"]*)(")/,
}

// The text with a field of the manifest set. A test that names its fields
// by keyword reads as a package does.
export function setManifestField(text: string, field: Field, value: string): string {
  if (POSITIONAL.test(text))
    return text.replace(
      POSITIONAL,
      (_all, open: string, name: string, between: string, version: string, close: string) =>
        `${open}${field === 'name' ? value : name}${between}${field === 'version' ? value : version}${close}`
    )
  if (!KEYWORD[field].test(text)) throw new Error(`the manifest has no ${field}`)
  return text.replace(
    KEYWORD[field],
    (_all, open: string, _old: string, close: string) => `${open}${value}${close}`
  )
}
