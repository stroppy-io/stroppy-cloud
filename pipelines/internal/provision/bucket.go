package provision

import (
	xpv1 "github.com/crossplane/crossplane-runtime/v2/apis/common/v1"
	k8slib "github.com/graphene-ci/library/k8s"
	"github.com/graphene-ci/pipeline/pkg/pipeline"
	storage "github.com/yandex-cloud/crossplane-provider-yc/apis/cluster/storage/v1alpha1"

	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/topo"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// Buckets are the typed resource of a stand (@provider/yandex): declared
// under the run's security group, created in the run's folder, forced
// away at teardown (a bucket with objects would otherwise outlive the run).

// BucketSpec is a bucket a stand declares.
type BucketSpec struct {
	Key string
	// Name is the bucket's name in the cloud; empty derives one from the
	// run (bucket names are global in the cloud).
	Name string
}

// bucketKeyMax is how much of a resource key fits a bucket's name: names
// are capped at 63 characters in the cloud, the prefix takes its share.
const bucketKeyMax = 20

// Bucket names one bucket of the run: the run's prefix with the key.
func (n Names) Bucket(key string) string {
	return n.prefix + "-b-" + topo.Slug(key, bucketKeyMax)
}

// yandexBucketReady is a bucket the cloud made: Ready with a domain name.
func yandexBucketReady(live *storage.Bucket) bool {
	return xpReady(live.Status.GetCondition(xpv1.TypeReady)) &&
		live.Status.AtProvider.BucketDomainName != nil && *live.Status.AtProvider.BucketDomainName != ""
}

// DeclareBucket declares a bucket under parent; ready once the cloud made it.
func (y Yandex) DeclareBucket(
	ctx pipeline.Context, k8s *k8slib.Client, run *spec.Run, profile spec.YandexProfile, providerConfig string,
	bucket BucketSpec, parent pipeline.Handle,
) pipeline.Resource[*storage.Bucket] {
	name := bucket.Name
	if name == "" {
		name = NewNames(run.Tenant, run.RunID).Bucket(bucket.Key)
	}

	return k8slib.Resource(ctx, k8s, name, &storage.Bucket{Spec: storage.BucketSpec{
		ResourceSpec: providerRef(providerConfig),
		ForProvider: storage.BucketParameters{
			FolderID:     ptr(profile.FolderID),
			Bucket:       ptr(name),
			ForceDestroy: ptr(true),
			Tags:         labels(*run, map[string]string{"stroppy-resource": bucket.Key}),
		},
	}}, k8slib.WithReady(yandexBucketReady), failedOn[storage.Bucket](),
		k8slib.WithResourceOption[storage.Bucket](pipeline.Parent(parent)))
}

// BucketName is the bucket's observed name, empty until the cloud made it.
func BucketName(live *storage.Bucket) string {
	if live == nil || live.Status.AtProvider.Bucket == nil {
		return ""
	}

	return *live.Status.AtProvider.Bucket
}

// BucketEndpoint is where the bucket answers: its observed domain name,
// empty until the cloud made it.
func BucketEndpoint(live *storage.Bucket) string {
	if live == nil || live.Status.AtProvider.BucketDomainName == nil {
		return ""
	}

	return *live.Status.AtProvider.BucketDomainName
}
