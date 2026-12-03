// The registry's files on the wire are sha256 + base64 bytes; the editor
// works on text. These are the conversions, pure and testable in node.
import type { PublishFile } from '@api/queries/packs'

const TEXT_EXTENSIONS = [
  '.star',
  '.json',
  '.md',
  '.txt',
  '.sql',
  '.yaml',
  '.yml',
  '.py',
  '.sh',
  '.toml',
  '.csv',
  '.html',
  '.css',
  '.js',
  '.ts',
]

export interface DecodedFiles {
  // Text files by path, decoded; the originals are kept for publishing.
  texts: Record<string, string>
  // Files the editor cannot show as text.
  binaries: Record<string, PublishFile>
}

export function isTextFile(path: string): boolean {
  const dot = path.lastIndexOf('.')
  if (dot < 0) return true
  return TEXT_EXTENSIONS.includes(path.slice(dot).toLowerCase())
}

export function decodeFiles(files: Record<string, PublishFile>): DecodedFiles {
  const texts: Record<string, string> = {}
  const binaries: Record<string, PublishFile> = {}
  for (const [path, file] of Object.entries(files)) {
    if (isTextFile(path)) texts[path] = decodeBase64(file.content)
    else binaries[path] = file
  }
  return { texts, binaries }
}

export function decodeBytes(b64: string): Uint8Array {
  return Uint8Array.from(atob(b64), (c) => c.charCodeAt(0))
}

// decodeFileBytes is every file of a version as its bytes, by path: what
// the editor's file system serves.
export function decodeFileBytes(files: Record<string, PublishFile>): Record<string, Uint8Array> {
  const out: Record<string, Uint8Array> = {}
  for (const [path, file] of Object.entries(files)) out[path] = decodeBytes(file.content)
  return out
}

export function decodeBase64(b64: string): string {
  const bytes = Uint8Array.from(atob(b64), (c) => c.charCodeAt(0))
  return new TextDecoder().decode(bytes)
}

export function encodeBase64(text: string): string {
  const bytes = new TextEncoder().encode(text)
  let binary = ''
  for (let i = 0; i < bytes.length; i += 0x8000) {
    binary += String.fromCharCode(...bytes.subarray(i, i + 0x8000))
  }
  return btoa(binary)
}

export async function sha256Hex(text: string): Promise<string> {
  const digest = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(text))
  return [...new Uint8Array(digest)].map((b) => b.toString(16).padStart(2, '0')).join('')
}

// publishFiles is the publish body's file map: edited text files re-encoded
// and re-hashed, everything else as it came from the registry.
export async function publishFiles(
  originals: Record<string, PublishFile>,
  texts: Record<string, string>
): Promise<Record<string, PublishFile>> {
  const out: Record<string, PublishFile> = { ...originals }
  for (const [path, text] of Object.entries(texts)) {
    out[path] = { sha256: await sha256Hex(text), content: encodeBase64(text) }
  }
  return out
}

// dependencyOf reads a document path under /packs/: the dependency's
// owner, name, version and file, or null for the package's own files.
export function dependencyOf(
  path: string,
  root: string
): { owner: string; name: string; version: string; file: string } | null {
  if (path.startsWith(`${root}/`)) return null
  const m = /^\/packs\/([^/]+)\/([^/@]+)@v\d+\/([^/]+)\/(.+)$/.exec(path)
  if (!m) return null
  if (!m[1] || !m[2] || !m[3] || !m[4]) return null
  return { owner: m[1], name: m[2], version: m[3], file: m[4] }
}
