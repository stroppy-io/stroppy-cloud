// The Cookie Store API (every current browser; Firefox since 140). The DOM lib
// of this TypeScript does not declare it yet; this is the part the console uses.
interface CookieStoreSetOptions {
  name: string
  value: string
  path?: string
  domain?: string
  expires?: number
  sameSite?: 'strict' | 'lax' | 'none'
}

interface CookieStore {
  set(options: CookieStoreSetOptions): Promise<void>
}

interface Window {
  readonly cookieStore?: CookieStore
}
