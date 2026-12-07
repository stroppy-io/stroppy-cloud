package activities

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/crypto/ssh"
)

const (
	NameWorkspaceSSHIdentity = "stroppy.files.ssh-identity"
	sshIdentityDir           = "ssh-identities"
	sshIdentityFile          = "id_ed25519"
	privateKeyMode           = 0o600
	privateDirMode           = 0o700
)

// SSHIdentity contains only the paths and public material needed by the
// workflow. The private key never leaves the agent workspace.
type SSHIdentity struct {
	PrivatePath string
	PublicKey   string
}

// WorkspaceSSHIdentity stages one random identity per run workspace and
// name, so a retry returns the same public identity without moving the key.
func WorkspaceSSHIdentity(_ context.Context, name string) (SSHIdentity, error) {
	if !filepath.IsLocal(name) || name != filepath.Base(name) || name == "." {
		return SSHIdentity{}, fmt.Errorf("identity name: %w", os.ErrInvalid)
	}

	dir, err := workspaceDir(sshIdentityDir)
	if err != nil {
		return SSHIdentity{}, err
	}

	root, err := os.OpenRoot(filepath.Dir(dir))
	if err != nil {
		return SSHIdentity{}, fmt.Errorf("open identity workspace: %w", err)
	}
	defer root.Close()

	leaf := filepath.Join(sshIdentityDir, name)
	if err := root.MkdirAll(leaf, privateDirMode); err != nil {
		return SSHIdentity{}, fmt.Errorf("create identity directory: %w", err)
	}

	keyPath := filepath.Join(leaf, sshIdentityFile)

	info, err := root.Lstat(keyPath)
	if errors.Is(err, os.ErrNotExist) {
		if err := createIdentity(root, leaf, keyPath); err != nil {
			return SSHIdentity{}, err
		}

		info, err = root.Lstat(keyPath)
	}

	if err != nil {
		return SSHIdentity{}, fmt.Errorf("stat identity: %w", err)
	}

	if !info.Mode().IsRegular() || info.Mode().Perm() != privateKeyMode {
		return SSHIdentity{}, fmt.Errorf("identity is not a private regular file: %w", os.ErrInvalid)
	}

	key, err := root.ReadFile(keyPath)
	if err != nil {
		return SSHIdentity{}, fmt.Errorf("read staged identity: %w", err)
	}

	signer, err := ssh.ParsePrivateKey(key)
	if err != nil {
		return SSHIdentity{}, fmt.Errorf("parse staged identity: %w", err)
	}

	return SSHIdentity{
		PrivatePath: filepath.Join(dir, name, sshIdentityFile),
		PublicKey:   string(ssh.MarshalAuthorizedKey(signer.PublicKey())),
	}, nil
}

func createIdentity(root *os.Root, leaf, keyPath string) (resultErr error) {
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return fmt.Errorf("generate identity: %w", err)
	}

	block, err := ssh.MarshalPrivateKey(key, "stroppy")
	if err != nil {
		return fmt.Errorf("encode identity: %w", err)
	}

	pending := filepath.Join(leaf, rand.Text())
	if err := root.WriteFile(pending, pem.EncodeToMemory(block), privateKeyMode); err != nil {
		return fmt.Errorf("stage identity: %w", err)
	}
	defer func() {
		if err := root.Remove(pending); err != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("remove staged identity: %w", err))
		}
	}()

	if err := root.Link(pending, keyPath); err != nil && !errors.Is(err, os.ErrExist) {
		return fmt.Errorf("install identity: %w", err)
	}

	return nil
}
