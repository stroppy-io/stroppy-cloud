// The pack editor's text helpers: the WebSocket subprotocol the token
// travels in, and the version arithmetic of a save.
//
// The token never travels in the URL (proxy and access logs, browser
// history): a browser offers it as a subprotocol, the server verifies it
// before the upgrade and echoes only its own protocol name
// (internal/transport/wstoken).

import { LspRefused } from './connection'

// STUB_REQUEST asks the language server for a core module's stub
// (pipelines/pack/lsp StubRequest).
export const STUB_REQUEST = 'stroppy/stub'

// PROTO is the door's subprotocol: the one name the server echoes back.
export const PROTO = 'stroppy.v1'

// base64Url is base64 without padding, URL-safe: a subprotocol entry.
export function base64Url(text: string): string {
  const bytes = new TextEncoder().encode(text)
  let binary = ''
  for (let i = 0; i < bytes.length; i += 0x8000) {
    binary += String.fromCharCode(...bytes.subarray(i, i + 0x8000))
  }
  return btoa(binary).replaceAll('+', '-').replaceAll('/', '_').replace(/=+$/, '')
}

// offerProtocols is what a browser passes to WebSocket for the doors.
export function offerProtocols(token: string): string[] {
  return [PROTO, `bearer.${base64Url(token)}`]
}

// nextRC is the version after `latest` on the rc line: the next rc of the
// same X.Y.Z when latest is an rc, the first rc of latest otherwise.
export function nextRC(latest: string): string {
  const m = /^(\d+\.\d+\.\d+)-rc\.(\d+)$/.exec(latest)
  return m?.[1] && m[2] ? `${m[1]}-rc.${Number(m[2]) + 1}` : `${latest}-rc.1`
}

// bumpManifest rewrites the version field of pack(...) in pack.star.
export function bumpManifest(packStar: string, version: string): string {
  const m = /\bversion\s*=\s*"([^"]*)"/.exec(packStar)
  if (!m) throw new Error('pack.star has no version field')
  return `${packStar.slice(0, m.index)}version = "${version}"${packStar.slice(m.index + m[0].length)}`
}

const OPEN_TIMEOUT_MS = 15_000

// doorSocket opens the door and resolves on the upgrade's answer: the
// browser sends nothing before the socket is open (a send on a connecting
// socket throws), and a refusal (401, 403, 404) is the error event.
export function doorSocket(
  url: string,
  token: string,
  timeoutMs = OPEN_TIMEOUT_MS
): Promise<WebSocket> {
  return new Promise((resolve, reject) => {
    const socket = new WebSocket(url, offerProtocols(token))
    const timer = setTimeout(() => {
      socket.close()
      reject(new Error(`the language server did not answer within ${timeoutMs} ms`))
    }, timeoutMs)
    socket.addEventListener('open', () => {
      clearTimeout(timer)
      resolve(socket)
    })
    socket.addEventListener('error', () => {
      clearTimeout(timer)
      reject(new LspRefused())
    })
    socket.addEventListener('close', (event) => {
      clearTimeout(timer)
      reject(new LspRefused(event.code))
    })
  })
}
