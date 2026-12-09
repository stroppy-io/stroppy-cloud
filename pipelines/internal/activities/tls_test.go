package activities

import (
	"crypto/x509"
	"encoding/pem"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/graphene-ci/pipeline/pkg/machine"
	"github.com/stretchr/testify/require"
)

// A group's authority signs a node certificate for its addresses and a
// client certificate for a user; both verify against the authority, the
// private keys stay 0600 in the workspace, and retries return the same
// authority and key.
func TestTLSGroup(t *testing.T) {
	workspace := t.TempDir()
	t.Setenv(machine.EnvWorkspace, workspace)

	ca, err := TLSEnsureAuthority(t.Context(), "crdb")
	require.NoError(t, err)
	again, err := TLSEnsureAuthority(t.Context(), "crdb")
	require.NoError(t, err)
	require.Equal(t, ca, again)

	key, err := TLSEnsureKey(t.Context(), TLSKeyRequest{Group: "crdb", Name: "node"})
	require.NoError(t, err)
	require.Equal(t, filepath.Join(workspace, "tls", "crdb", "node.key"), key.PrivatePath)
	info, err := os.Stat(key.PrivatePath)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	retried, err := TLSEnsureKey(t.Context(), TLSKeyRequest{Group: "crdb", Name: "node"})
	require.NoError(t, err)
	require.Equal(t, key, retried)

	pool := x509.NewCertPool()
	require.True(t, pool.AppendCertsFromPEM([]byte(ca.CertPEM)))

	node, err := TLSSign(t.Context(), TLSSignRequest{
		Group: "crdb", PublicKeyPEM: key.PublicKeyPEM, CommonName: "node",
		IPs: []string{"10.0.0.5", "127.0.0.1"}, DNS: []string{"localhost"},
	})
	require.NoError(t, err)
	cert := parsed(t, node.CertPEM)
	_, err = cert.Verify(x509.VerifyOptions{Roots: pool, DNSName: "10.0.0.5", KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}})
	require.NoError(t, err)
	require.True(t, cert.IPAddresses[0].Equal(net.ParseIP("10.0.0.5")))
	require.Contains(t, cert.ExtKeyUsage, x509.ExtKeyUsageClientAuth, "a node also dials its peers")

	clientKey, err := TLSEnsureKey(t.Context(), TLSKeyRequest{Group: "crdb", Name: "client.root"})
	require.NoError(t, err)
	client, err := TLSSign(t.Context(), TLSSignRequest{Group: "crdb", PublicKeyPEM: clientKey.PublicKeyPEM, CommonName: "root", Client: true})
	require.NoError(t, err)
	clientCert := parsed(t, client.CertPEM)
	require.Equal(t, "root", clientCert.Subject.CommonName)
	require.Equal(t, []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}, clientCert.ExtKeyUsage)
	_, err = clientCert.Verify(x509.VerifyOptions{Roots: pool, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}})
	require.NoError(t, err)
}

func TestTLSRefusals(t *testing.T) {
	t.Setenv(machine.EnvWorkspace, t.TempDir())

	for _, group := range []string{"", ".", "../x", "a/b"} {
		_, err := TLSEnsureAuthority(t.Context(), group)
		require.Error(t, err, group)
	}

	_, err := TLSEnsureKey(t.Context(), TLSKeyRequest{Group: "g", Name: "../k"})
	require.Error(t, err)

	_, err = TLSSign(t.Context(), TLSSignRequest{Group: "none", PublicKeyPEM: "x", CommonName: "n"})
	require.Error(t, err, "no authority in the group")

	_, err = TLSEnsureAuthority(t.Context(), "g")
	require.NoError(t, err)
	key, err := TLSEnsureKey(t.Context(), TLSKeyRequest{Group: "g", Name: "n"})
	require.NoError(t, err)
	_, err = TLSSign(t.Context(), TLSSignRequest{Group: "g", PublicKeyPEM: key.PublicKeyPEM, CommonName: "n", IPs: []string{"not-an-ip"}})
	require.ErrorIs(t, err, errTLSMaterial)
	_, err = TLSSign(t.Context(), TLSSignRequest{Group: "g", PublicKeyPEM: key.PublicKeyPEM})
	require.ErrorIs(t, err, errTLSMaterial, "a certificate names its subject")
}

func parsed(t *testing.T, raw string) *x509.Certificate {
	t.Helper()

	block, _ := pem.Decode([]byte(raw))
	require.NotNil(t, block)
	cert, err := x509.ParseCertificate(block.Bytes)
	require.NoError(t, err)

	return cert
}
