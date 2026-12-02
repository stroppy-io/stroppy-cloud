// Package blobs is the content-addressed store of package files: a blob
// is its sha256, stored once whatever versions share it. The store is an
// S3 bucket (S3-compatible: path-style for MinIO on the local stand).
package blobs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
)

// Errors of the store.
var (
	// ErrNotFound is a blob the store does not have.
	ErrNotFound = errors.New("blob not found")
	// ErrConfig is an incomplete `infra.packs.s3` section.
	ErrConfig = errors.New("blobs: s3 needs bucket, region and credentials: set infra.packs.s3")
	// ErrHash is a value that is not a lowercase hex sha256.
	ErrHash = errors.New("blobs: not a sha256")
)

// shaLen is the length of a hex sha256.
const shaLen = 64

// Store keeps blobs by sha256.
type Store interface {
	// Put writes a blob (idempotent: the same hash is the same bytes).
	Put(ctx context.Context, sha256 string, content []byte) error
	// Open reads a blob.
	Open(ctx context.Context, sha256 string) ([]byte, error)
}

// Config is the S3 settings (the `infra.packs.s3` section).
type Config struct {
	// Endpoint is the S3-compatible endpoint; empty = AWS.
	Endpoint string `json:"endpoint,omitempty"`
	// Region of the bucket.
	Region string `json:"region" schemapb:"default=us-east-1"`
	// Bucket holds the blobs.
	Bucket string `json:"bucket" schemapb:"default=stroppy-packs"`
	// Prefix is the key prefix inside the bucket.
	Prefix string `json:"prefix,omitempty"`
	// PathStyle addresses the bucket in the path (MinIO, on-premise).
	PathStyle bool `json:"path_style" schemapb:"default=true"`
	// AccessKey and SecretKey authenticate; they come from the environment
	// and are never committed.
	AccessKey string `json:"access_key" schemapb:"default=;secret=true"`
	SecretKey string `json:"secret_key" schemapb:"default=;secret=true"`
}

// S3 is a Store over an S3 bucket: <prefix>/<aa>/<sha256>.
type S3 struct {
	client *s3.Client
	bucket string
	prefix string
}

// NewS3 builds the store; the bucket and the credentials are required.
func NewS3(cfg Config) (*S3, error) {
	if cfg.Bucket == "" || cfg.AccessKey == "" || cfg.SecretKey == "" || cfg.Region == "" {
		return nil, ErrConfig
	}

	client := s3.New(s3.Options{
		Region:       cfg.Region,
		Credentials:  credentials.NewStaticCredentialsProvider(cfg.AccessKey, cfg.SecretKey, ""),
		UsePathStyle: cfg.PathStyle,
		BaseEndpoint: aws.String(cfg.Endpoint),
	})

	return &S3{client: client, bucket: cfg.Bucket, prefix: cfg.Prefix}, nil
}

// EnsureBucket creates the bucket when it does not exist yet (the local
// stand's S3 starts empty; a managed bucket already there is left alone).
func (store *S3) EnsureBucket(ctx context.Context) error {
	_, err := store.client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(store.bucket)})

	var missing *s3types.NotFound
	switch {
	case err == nil:
		return nil
	case !errors.As(err, &missing):
		return fmt.Errorf("blobs: bucket %s: %w", store.bucket, err)
	}

	_, err = store.client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(store.bucket)})
	if err != nil {
		return fmt.Errorf("blobs: create bucket %s: %w", store.bucket, err)
	}

	return nil
}

// Key is a blob's object key: <prefix>/<aa>/<sha256>.
func Key(prefix, sha string) (string, error) {
	if !validSHA(sha) {
		return "", fmt.Errorf("%w: %q", ErrHash, sha)
	}

	return fmt.Sprintf("%s%s/%s", prefix, sha[:2], sha), nil
}

// validSHA is a lowercase hex sha256.
func validSHA(sha string) bool {
	if len(sha) != shaLen {
		return false
	}

	for _, char := range sha {
		if (char < '0' || char > '9') && (char < 'a' || char > 'f') {
			return false
		}
	}

	return true
}

// Put writes the blob (idempotent: the same hash is the same bytes).
func (store *S3) Put(ctx context.Context, sha string, content []byte) error {
	key, err := Key(store.prefix, sha)
	if err != nil {
		return err
	}

	_, err = store.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(store.bucket), Key: aws.String(key),
		Body: bytes.NewReader(content), ContentLength: aws.Int64(int64(len(content))),
	})
	if err != nil {
		return fmt.Errorf("blobs: put: %w", err)
	}

	return nil
}

// Open reads the blob; a missing object is ErrNotFound.
func (store *S3) Open(ctx context.Context, sha string) ([]byte, error) {
	key, err := Key(store.prefix, sha)
	if err != nil {
		return nil, err
	}

	out, err := store.client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(store.bucket), Key: aws.String(key)})

	var missing *s3types.NoSuchKey
	switch {
	case errors.As(err, &missing):
		return nil, ErrNotFound
	case err != nil:
		return nil, fmt.Errorf("blobs: open: %w", err)
	}

	defer out.Body.Close()

	content, err := io.ReadAll(out.Body)
	if err != nil {
		return nil, fmt.Errorf("blobs: open: %w", err)
	}

	return content, nil
}
