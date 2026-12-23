package activities

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/graphene-ci/pipeline/pkg/workerapi"

	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/cloud"
)

const (
	NameStageManagedYDB  = "stroppy.ydb.auth.stage"
	NameRemoveManagedYDB = "stroppy.ydb.auth.remove"
	managedYDBDir        = "managed-ydb-auth"
	managedYDBConfigName = "config.json"
)

// ManagedYDBAuthRequest carries names only. The profile key and the resulting
// IAM token never enter the workflow's arguments or results.
type ManagedYDBAuthRequest struct {
	Job      string `json:"job"`
	Endpoint string `json:"endpoint"`
	Secret   string `json:"secret"`
	// Collector is where stroppy sends its metrics, a URL; empty: nowhere.
	Collector string `json:"collector,omitempty"`
}

func StageManagedYDB(ctx context.Context, req ManagedYDBAuthRequest) (string, error) {
	if _, err := managedYDBConfigPath(req.Job); err != nil {
		return "", err
	}

	endpoint, err := url.Parse(req.Endpoint)
	if err != nil || endpoint.Scheme != "grpcs" || endpoint.Host == "" || endpoint.User != nil || req.Secret == "" {
		return "", fmt.Errorf("managed YDB endpoint or credentials reference: %w", os.ErrInvalid)
	}

	issued, err := resolveManagedYDBToken(ctx, req.Secret)
	if err != nil {
		return "", err
	}

	return writeManagedYDBConfig(ctx, req, issued.Token)
}

func resolveManagedYDBToken(ctx context.Context, secret string) (cloud.IAMCredential, error) {
	credentials, err := workerapi.GetSecret(ctx, secret)
	if err != nil {
		return cloud.IAMCredential{}, fmt.Errorf("resolve managed YDB profile credential: %w", err)
	}

	issued, err := (cloud.Yandex{}).IAMTokenWithExpiration(ctx, credentials)
	if err != nil {
		return cloud.IAMCredential{}, fmt.Errorf("issue managed YDB IAM token: %w", err)
	}

	return issued, nil
}

func managedYDBConfigPath(job string) (string, error) {
	if job == "" || job != filepath.Base(job) || !workspaceChild(job) {
		return "", fmt.Errorf("managed YDB job name: %w", os.ErrInvalid)
	}

	return filepath.Join(job, managedYDBConfigName), nil
}

func writeManagedYDBConfig(ctx context.Context, req ManagedYDBAuthRequest, token string) (string, error) {
	name, err := managedYDBConfigPath(req.Job)
	if err != nil {
		return "", err
	}

	config := map[string]any{"version": "1", "drivers": map[string]map[string]string{
		"default": {"driverType": "ydb", "url": req.Endpoint, "authToken": token},
	}}
	if req.Collector != "" {
		config["global"] = map[string]any{"exporter": map[string]any{"name": "otlp", "otlpExport": map[string]any{
			"otlpHttpEndpoint": strings.TrimPrefix(req.Collector, "http://"), "otlpEndpointInsecure": true,
		}}}
	}

	data, err := json.Marshal(config)
	if err != nil {
		return "", fmt.Errorf("encode managed YDB config: %w", err)
	}

	written, err := WriteFiles(ctx, WriteFilesRequest{Dir: managedYDBDir, Files: []WorkspaceFile{
		{Path: name, Content: string(data), Mode: "0600"},
	}})
	if err != nil {
		return "", err
	}

	return written.Paths[0], nil
}

func RemoveManagedYDBConfig(_ context.Context, job string) (bool, error) {
	name, err := managedYDBConfigPath(job)
	if err != nil {
		return false, err
	}

	dir, err := workspaceDir(managedYDBDir)
	if err != nil {
		return false, err
	}

	root, err := os.OpenRoot(dir)
	if errors.Is(err, os.ErrNotExist) {
		return true, nil
	}

	if err != nil {
		return false, fmt.Errorf("open managed YDB config directory: %w", err)
	}

	defer root.Close()

	if err := root.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, fmt.Errorf("remove managed YDB config: %w", err)
	}

	return true, nil
}
