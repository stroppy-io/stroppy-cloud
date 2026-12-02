package wstoken

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"
)

func offer(token string) *http.Request {
	r := &http.Request{Header: http.Header{}}
	r.Header.Set("Sec-WebSocket-Protocol", stringsJoin(Offer(token)))
	return r
}

func stringsJoin(parts []string) string {
	out := ""
	for i, part := range parts {
		if i > 0 {
			out += ", "
		}
		out += part
	}
	return out
}

func TestOfferAndRead(t *testing.T) {
	t.Parallel()

	for _, token := range []string{"stc_abc.def", "a b+c/=", "привет"} {
		got, ok := FromRequest(offer(token))
		require.True(t, ok)
		require.Equal(t, token, got)
	}
}

func TestAuthorizationFirst(t *testing.T) {
	t.Parallel()

	r := offer("from-protocol")
	r.Header.Set("Authorization", "Bearer from-header")

	got, ok := FromRequest(r)
	require.True(t, ok)
	require.Equal(t, "from-header", got)
}

func TestRefusals(t *testing.T) {
	t.Parallel()

	cases := map[string]*http.Request{
		"no token":             {Header: http.Header{}},
		"query token only":     {Header: http.Header{}, URL: urlWithQuery("token=stc_x")},
		"other protocols":      header("json, graphql-ws"),
		"bearer without value": header("stroppy.v1, bearer."),
		"bearer not base64url": header("stroppy.v1, bearer.%%%"),
	}

	for name, r := range cases {
		r := r
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, ok := FromRequest(r)
			require.False(t, ok)
		})
	}
}

func TestEchoNeverCarriesTheToken(t *testing.T) {
	t.Parallel()

	opts := AcceptOptions(nil)
	require.Equal(t, []string{Protocol}, opts.Subprotocols)
	require.Len(t, Offer("stc_secret"), 2)
	require.NotContains(t, Offer("stc_secret")[1], "stc_secret")
}

func header(protocols string) *http.Request {
	r := &http.Request{Header: http.Header{}}
	r.Header.Set("Sec-WebSocket-Protocol", protocols)
	return r
}

func urlWithQuery(query string) *url.URL {
	return &url.URL{RawQuery: query}
}
