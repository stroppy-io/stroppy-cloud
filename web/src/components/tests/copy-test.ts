import type { PackFiles, PublishFile } from '@api/queries/packs'
import { decodeFiles, publishFiles } from '@components/packs/fileCodec'
import { manifestFile, setManifestField } from '@components/packs/ide/manifest-file'

// The first release of a copy.
const FIRST_VERSION = '1.0.0'

// The names a test may take (the registry's rule).
export const TEST_NAME = /^[a-z0-9][a-z0-9_-]*$/

// The files of a release as the first release of another test: the manifest
// carries the new name, everything else is as it was. The files load each
// other by path, so nothing else names the test.
export async function copiedFiles(
  files: PackFiles['files'],
  name: string
): Promise<Record<string, PublishFile>> {
  const { texts } = decodeFiles(files)
  const file = manifestFile(texts)
  const manifest = file && texts[file]
  if (!file || manifest === undefined) throw new Error('the release has no manifest')
  const renamed = setManifestField(manifest, 'name', name)
  return publishFiles(files, { [file]: setManifestField(renamed, 'version', FIRST_VERSION) })
}
