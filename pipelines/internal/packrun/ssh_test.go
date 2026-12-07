package packrun

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAuthorizeIdentityUsesOnlyPeerAddress(t *testing.T) {
	t.Parallel()
	peer, err := authorizedIdentity("192.0.2.3", "ssh-ed25519 fixture\n", false)
	require.NoError(t, err)
	require.Equal(t, "from=\"192.0.2.3\" ssh-ed25519 fixture\n", peer)
	self, err := authorizedIdentity("192.0.2.3", "ssh-ed25519 fixture\n", true)
	require.NoError(t, err)
	require.Equal(t, "from=\"192.0.2.3,127.0.0.1,::1\" ssh-ed25519 fixture\n", self)
	_, err = authorizedIdentity("not-an-address", "ssh-ed25519 fixture\n", false)
	require.Error(t, err)
}
