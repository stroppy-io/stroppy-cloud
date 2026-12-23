import { AppLink } from '@app/AppLink'
import { parseTestAddress } from '@helpers/test-address'

// The address of a pinned test, leading to the page of that release.
export function TestLink({ slug, test }: { slug: string; test: string }) {
  const at = parseTestAddress(test)
  if (!at) return test
  return (
    <AppLink
      to="/t/$slug/tests/$owner/$name"
      params={{ slug, owner: at.owner, name: at.name }}
      search={{ version: at.line }}
    >
      {test}
    </AppLink>
  )
}
