package activities

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"time"
)

// A run's TLS group: a certificate authority on one machine of the group,
// a key on every member, and certificates the authority signs for the
// members' public keys. Private keys never leave the machine that made them;
// the workflow moves only public material.
const (
	NameTLSAuthority = "stroppy.tls.authority"
	NameTLSKey       = "stroppy.tls.key"
	NameTLSSign      = "stroppy.tls.sign"

	tlsDir          = "tls"
	tlsAuthorityKey = "ca.key"
	tlsAuthorityPEM = "ca.crt"
	tlsSerialBits   = 128
	// A run's certificates outlive any run and a kept stand's working life.
	tlsValidity = 365 * 24 * time.Hour
	// Clock skew between the machines of a fresh stand.
	tlsBackdate = time.Hour
)

var errTLSMaterial = errors.New("tls material")

// TLSAuthority is the group's CA certificate.
type TLSAuthority struct {
	CertPEM string `json:"cert_pem"`
}

// TLSKeyRequest names a member's key inside its group.
type TLSKeyRequest struct {
	Group string `json:"group"`
	Name  string `json:"name"`
}

// TLSKey is where a member's private key stays and its public half.
type TLSKey struct {
	PrivatePath  string `json:"private_path"`
	PublicKeyPEM string `json:"public_key_pem"`
}

// TLSSignRequest is a certificate the group's authority issues for a
// member's public key: a node certificate (server and client use) for its
// addresses, or a client certificate for a user.
type TLSSignRequest struct {
	Group        string   `json:"group"`
	PublicKeyPEM string   `json:"public_key_pem"`
	CommonName   string   `json:"common_name"`
	IPs          []string `json:"ips"`
	DNS          []string `json:"dns"`
	Client       bool     `json:"client"`
}

// TLSCertificate is a signed certificate.
type TLSCertificate struct {
	CertPEM string `json:"cert_pem"`
}

// TLSEnsureAuthority creates the group's authority once per run workspace;
// a retry returns the same certificate.
func TLSEnsureAuthority(_ context.Context, group string) (TLSAuthority, error) {
	root, leaf, err := tlsGroupRoot(group)
	if err != nil {
		return TLSAuthority{}, err
	}
	defer root.Close()

	keyPath := filepath.Join(leaf, tlsAuthorityKey)
	if err := ensurePrivateFile(root, leaf, keyPath, newECKeyPEM); err != nil {
		return TLSAuthority{}, err
	}

	key, err := readECKey(root, keyPath)
	if err != nil {
		return TLSAuthority{}, err
	}

	certPath := filepath.Join(leaf, tlsAuthorityPEM)
	sign := func() ([]byte, error) { return selfSigned(group, key) }

	if err := ensurePrivateFile(root, leaf, certPath, sign); err != nil {
		return TLSAuthority{}, err
	}

	cert, err := root.ReadFile(certPath)
	if err != nil {
		return TLSAuthority{}, fmt.Errorf("read authority: %w", err)
	}

	return TLSAuthority{CertPEM: string(cert)}, nil
}

// TLSEnsureKey creates a member's key once per run workspace and name.
func TLSEnsureKey(_ context.Context, req TLSKeyRequest) (TLSKey, error) {
	if !safeName(req.Name) {
		return TLSKey{}, fmt.Errorf("key name: %w", os.ErrInvalid)
	}

	root, leaf, err := tlsGroupRoot(req.Group)
	if err != nil {
		return TLSKey{}, err
	}
	defer root.Close()

	keyPath := filepath.Join(leaf, req.Name+".key")
	if err := ensurePrivateFile(root, leaf, keyPath, newECKeyPEM); err != nil {
		return TLSKey{}, err
	}

	key, err := readECKey(root, keyPath)
	if err != nil {
		return TLSKey{}, err
	}

	public, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		return TLSKey{}, fmt.Errorf("encode public key: %w", err)
	}

	dir, err := workspaceDir(tlsDir)
	if err != nil {
		return TLSKey{}, err
	}

	return TLSKey{
		PrivatePath:  filepath.Join(dir, req.Group, req.Name+".key"),
		PublicKeyPEM: string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: public})),
	}, nil
}

// TLSSign issues a certificate with the group's authority on this machine.
func TLSSign(_ context.Context, req TLSSignRequest) (TLSCertificate, error) {
	root, leaf, err := tlsGroupRoot(req.Group)
	if err != nil {
		return TLSCertificate{}, err
	}
	defer root.Close()

	caKey, err := readECKey(root, filepath.Join(leaf, tlsAuthorityKey))
	if err != nil {
		return TLSCertificate{}, err
	}

	caPEM, err := root.ReadFile(filepath.Join(leaf, tlsAuthorityPEM))
	if err != nil {
		return TLSCertificate{}, fmt.Errorf("read authority: %w", err)
	}

	caCert, err := parseCertificate(caPEM)
	if err != nil {
		return TLSCertificate{}, err
	}

	public, err := parsePublicKey(req.PublicKeyPEM)
	if err != nil {
		return TLSCertificate{}, err
	}

	template, err := leafTemplate(req)
	if err != nil {
		return TLSCertificate{}, err
	}

	der, err := x509.CreateCertificate(rand.Reader, template, caCert, public, caKey)
	if err != nil {
		return TLSCertificate{}, fmt.Errorf("sign certificate: %w", err)
	}

	return TLSCertificate{CertPEM: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))}, nil
}

func leafTemplate(req TLSSignRequest) (*x509.Certificate, error) {
	if req.CommonName == "" {
		return nil, fmt.Errorf("common name: %w", errTLSMaterial)
	}

	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), tlsSerialBits))
	if err != nil {
		return nil, fmt.Errorf("serial: %w", err)
	}

	now := time.Now()
	template := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: req.CommonName, Organization: []string{"stroppy"}},
		NotBefore:    now.Add(-tlsBackdate),
		NotAfter:     now.Add(tlsValidity),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		DNSNames:     req.DNS,
	}

	if req.Client {
		template.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}
	}

	for _, address := range req.IPs {
		ip := net.ParseIP(address)
		if ip == nil {
			return nil, fmt.Errorf("address %q: %w", address, errTLSMaterial)
		}

		template.IPAddresses = append(template.IPAddresses, ip)
	}

	return template, nil
}

func selfSigned(group string, key *ecdsa.PrivateKey) ([]byte, error) {
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), tlsSerialBits))
	if err != nil {
		return nil, fmt.Errorf("serial: %w", err)
	}

	now := time.Now()
	template := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "stroppy run CA " + group, Organization: []string{"stroppy"}},
		NotBefore:             now.Add(-tlsBackdate),
		NotAfter:              now.Add(tlsValidity),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLenZero:        true,
	}

	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return nil, fmt.Errorf("self-sign authority: %w", err)
	}

	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), nil
}

func newECKeyPEM() ([]byte, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate key: %w", err)
	}

	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, fmt.Errorf("encode key: %w", err)
	}

	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), nil
}

func readECKey(root *os.Root, keyPath string) (*ecdsa.PrivateKey, error) {
	raw, err := root.ReadFile(keyPath)
	if err != nil {
		return nil, fmt.Errorf("read key: %w", err)
	}

	block, _ := pem.Decode(raw)
	if block == nil {
		return nil, fmt.Errorf("key is not PEM: %w", errTLSMaterial)
	}

	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse key: %w", err)
	}

	switch key := parsed.(type) {
	case *ecdsa.PrivateKey:
		return key, nil
	default:
		return nil, fmt.Errorf("key is not ECDSA: %w", errTLSMaterial)
	}
}

func parseCertificate(raw []byte) (*x509.Certificate, error) {
	block, _ := pem.Decode(raw)
	if block == nil {
		return nil, fmt.Errorf("certificate is not PEM: %w", errTLSMaterial)
	}

	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse certificate: %w", err)
	}

	return cert, nil
}

func parsePublicKey(raw string) (any, error) {
	block, _ := pem.Decode([]byte(raw))
	if block == nil {
		return nil, fmt.Errorf("public key is not PEM: %w", errTLSMaterial)
	}

	public, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse public key: %w", err)
	}

	return public, nil
}

func safeName(name string) bool {
	return name != "" && name != "." && filepath.IsLocal(name) && name == filepath.Base(name)
}

// tlsGroupRoot opens the run workspace's TLS directory of a group.
func tlsGroupRoot(group string) (*os.Root, string, error) {
	if !safeName(group) {
		return nil, "", fmt.Errorf("tls group: %w", os.ErrInvalid)
	}

	dir, err := workspaceDir(tlsDir)
	if err != nil {
		return nil, "", err
	}

	root, err := os.OpenRoot(filepath.Dir(dir))
	if err != nil {
		return nil, "", fmt.Errorf("open tls workspace: %w", err)
	}

	leaf := filepath.Join(tlsDir, group)
	if err := root.MkdirAll(leaf, privateDirMode); err != nil {
		root.Close()

		return nil, "", fmt.Errorf("create tls directory: %w", err)
	}

	return root, leaf, nil
}

// ensurePrivateFile installs a file once with mode 0600: concurrent retries
// race on a hard link, and the first one wins.
func ensurePrivateFile(root *os.Root, leaf, target string, create func() ([]byte, error)) (resultErr error) {
	info, err := root.Lstat(target)
	if err == nil {
		if !info.Mode().IsRegular() || info.Mode().Perm() != privateKeyMode {
			return fmt.Errorf("%s is not a private regular file: %w", filepath.Base(target), os.ErrInvalid)
		}

		return nil
	}

	if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("stat %s: %w", filepath.Base(target), err)
	}

	content, err := create()
	if err != nil {
		return err
	}

	pending := filepath.Join(leaf, rand.Text())
	if err := root.WriteFile(pending, content, privateKeyMode); err != nil {
		return fmt.Errorf("stage %s: %w", filepath.Base(target), err)
	}
	defer func() {
		if err := root.Remove(pending); err != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("remove staged file: %w", err))
		}
	}()

	if err := root.Link(pending, target); err != nil && !errors.Is(err, os.ErrExist) {
		return fmt.Errorf("install %s: %w", filepath.Base(target), err)
	}

	return nil
}
