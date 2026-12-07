// initials are a name's avatar: the first letters of its words. A package
// is named by words (postgres-tpcc, s3-compat); one word gives two letters
// (std → ST), so that no two names of a list share an avatar by accident.

const SEPARATORS = /[-_.\s]+/

export function initialsOf(name: string): string {
  const words = name.split(SEPARATORS).filter((word) => word.length > 0)
  if (words.length === 0) return ''
  if (words.length === 1) return words[0].slice(0, 2).toUpperCase()
  return (words[0][0] + words[1][0]).toUpperCase()
}
