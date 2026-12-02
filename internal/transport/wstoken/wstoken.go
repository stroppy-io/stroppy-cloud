// Package wstoken is how a bearer token reaches a WebSocket door without
// traveling in the URL: the browser offers it as a subprotocol
// (bearer.<base64url(token)>, the Kubernetes remote-console pattern), the
// server verifies it before the upgrade and echoes only its own protocol
// name. A query-string token is not accepted: URLs land in proxy and
// access logs and in browser history.
package wstoken

import (
	"encoding/base64"
	"net/http"
	"strings"

	"github.com/coder/websocket"
)

// Protocol is the door's subprotocol: the one name the server echoes.
const Protocol = "stroppy.v1"

// bearerPrefix marks the subprotocol entry that carries the token.
const bearerPrefix = "bearer."

// Offer is what a browser client passes to WebSocket: the door's protocol
// and the token as a subprotocol.
func Offer(token string) []string {
	return []string{Protocol, bearerPrefix + base64.RawURLEncoding.EncodeToString([]byte(token))}
}

// FromRequest reads the token: the Authorization header first (non-browser
// clients), then the offered subprotocols.
func FromRequest(r *http.Request) (string, bool) {
	if token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "); token != "" {
		return token, true
	}

	for _, entry := range strings.Split(r.Header.Get("Sec-WebSocket-Protocol"), ",") {
		entry = strings.TrimSpace(entry)
		if !strings.HasPrefix(entry, bearerPrefix) {
			continue
		}

		token, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(entry, bearerPrefix))
		if err != nil || len(token) == 0 {
			return "", false
		}

		return string(token), true
	}

	return "", false
}

// AcceptOptions are the upgrade's options: the origins, and the echo of the
// door's protocol alone — never the entry that carries the token.
func AcceptOptions(origins []string) *websocket.AcceptOptions {
	return &websocket.AcceptOptions{OriginPatterns: origins, Subprotocols: []string{Protocol}}
}
