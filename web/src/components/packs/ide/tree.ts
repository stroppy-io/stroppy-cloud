// The project tree's model: the package's paths as folders and files,
// folders first, each level by name, as IntelliJ's Project view sorts them.

export interface FileNode {
  kind: 'file'
  name: string
  path: string
}

export interface FolderNode {
  kind: 'folder'
  name: string
  path: string
  children: TreeNode[]
}

export type TreeNode = FileNode | FolderNode

// buildTree is the nested tree of relative paths ("locales/en.json").
export function buildTree(paths: readonly string[]): TreeNode[] {
  const root: FolderNode = { kind: 'folder', name: '', path: '', children: [] }
  for (const path of paths) {
    const parts = path.split('/').filter((part) => part !== '')
    let folder = root
    parts.forEach((name, index) => {
      const at = parts.slice(0, index + 1).join('/')
      if (index === parts.length - 1) {
        folder.children.push({ kind: 'file', name, path: at })
        return
      }
      let next = folder.children.find(
        (child): child is FolderNode => child.kind === 'folder' && child.name === name
      )
      if (!next) {
        next = { kind: 'folder', name, path: at, children: [] }
        folder.children.push(next)
      }
      folder = next
    })
  }
  sortTree(root)
  return root.children
}

function sortTree(folder: FolderNode): void {
  folder.children.sort((a, b) =>
    a.kind === b.kind ? a.name.localeCompare(b.name) : a.kind === 'folder' ? -1 : 1
  )
  for (const child of folder.children) if (child.kind === 'folder') sortTree(child)
}

// parentOf is the folder a path sits in, "" for the package root.
export function parentOf(path: string): string {
  const slash = path.lastIndexOf('/')
  return slash < 0 ? '' : path.slice(0, slash)
}

// baseName is the last segment of a path.
export function baseName(path: string): string {
  return path.slice(path.lastIndexOf('/') + 1)
}

const SEGMENT = /^[A-Za-z0-9._-]+$/

export type PathProblem = 'empty' | 'invalid' | 'exists'

// checkNewPath tells why a typed path cannot be a new file or a rename
// target: the registry takes plain segments only (no "..", no spaces).
export function checkNewPath(path: string, existing: readonly string[]): PathProblem | null {
  const trimmed = path.trim()
  if (trimmed === '') return 'empty'
  const parts = trimmed.split('/')
  if (parts.some((part) => !SEGMENT.test(part) || part === '.' || part === '..')) return 'invalid'
  if (existing.some((other) => other === trimmed || other.startsWith(`${trimmed}/`)))
    return 'exists'
  return null
}
