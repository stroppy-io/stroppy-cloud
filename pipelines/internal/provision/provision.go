// Package provision turns the machine part of a RunSpec into cloud
// resources through Crossplane — one Provider per cloud, all producing the
// same Infra: a root handle (the thing ToStand moves: the run's security
// group on Yandex, where the network belongs to the provider profile; the
// run VPC on AWS), one crossplane VM per machine, and the agent record each
// VM carries.
//
// Every resource is a k8slib.Resource: an entity in the run's ownership
// tree with apply + converge, drift heal and delete. Cross-resource wiring
// uses the provider's native *Ref fields, so no cloud id ever travels
// through workflow history. Readiness is the crossplane Ready condition,
// tightened per kind where the condition alone lies (an Instance is ready
// when it RUNS).
package provision

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	xpv1 "github.com/crossplane/crossplane-runtime/v2/apis/common/v1"
	corev1 "k8s.io/api/core/v1"

	k8slib "github.com/graphene-ci/library/k8s"
	"github.com/graphene-ci/pipeline/pkg/pipeline"

	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/topo"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// MachineInfo is what a converged VM reports back.
type MachineInfo struct {
	// ID is the provider's own id of the instance.
	ID string
	// PrivateIP is the address inside the run network.
	PrivateIP string
	// PublicIP is the NAT/public address, when allowed.
	PublicIP string
}

// Machine is one provisioned VM with its agent.
type Machine struct {
	Spec  spec.Machine
	Agent pipeline.AgentHandle
	// VM is the crossplane instance handle (a tree node under the network).
	VM pipeline.Handle
	// wait blocks until the instance runs and reads its observed addresses.
	wait func(ctx pipeline.Context) (MachineInfo, error)
}

// Ready blocks until the VM runs and returns its addresses; a failure fails
// the run (the SDK convention).
func (m *Machine) Ready(ctx pipeline.Context) MachineInfo {
	info, err := m.TryReady(ctx)
	if err != nil {
		panic(fmt.Errorf("machine %s: %w", m.Spec.Name, err))
	}
	return info
}

// TryReady is Ready with the error in hand.
func (m *Machine) TryReady(ctx pipeline.Context) (MachineInfo, error) {
	if m.wait == nil {
		return MachineInfo{}, nil
	}
	return m.wait(ctx)
}

// readyFn waits for one declared resource; nil error once it is ready.
type readyFn func(pipeline.Context) error

// tryReady is a declared resource handle.
type tryReady[T any] interface {
	TryReady(ctx pipeline.Context) (T, error)
}

// readyOf adapts a resource handle's TryReady to a readyFn.
func readyOf[T any](h tryReady[T]) readyFn {
	return func(ctx pipeline.Context) error { _, err := h.TryReady(ctx); return err }
}

// upstream waits for the network a machine hangs on, in order. A network,
// group or subnet the cloud refused fails the machine at once with that
// refusal; otherwise the VM would wait out its own timeout on an empty
// reference and report that instead of the cause.
func upstream(ctx pipeline.Context, deps ...readyFn) error {
	for _, ready := range deps {
		if err := ready(ctx); err != nil {
			return err
		}
	}
	return nil
}

// Infra is the provisioned network and its machines.
type Infra struct {
	managedEndpoint func(pipeline.Context) (string, error)
	// Root is the resource ToStand moves; everything the run created is its
	// descendant (Yandex: the security group, the profile network is not
	// the run's; AWS: the VPC).
	Root pipeline.Handle
	// Machines by spec name, in spec order (Order).
	Machines map[string]*Machine
	Order    []string
}

// ManagedEndpoint waits for the run-owned managed database, if any.
func (i Infra) ManagedEndpoint(ctx pipeline.Context) (string, error) {
	if i.managedEndpoint == nil {
		return "", nil
	}
	return i.managedEndpoint(ctx)
}

// Machine returns the machine by name.
func (i Infra) Machine(name string) (*Machine, bool) {
	m, ok := i.Machines[name]
	return m, ok
}

// ByRole lists machines of one role in spec order.
func (i Infra) ByRole(role string) []*Machine {
	var out []*Machine
	for _, name := range i.Order {
		if m := i.Machines[name]; m.Spec.Role == role {
			out = append(out, m)
		}
	}
	return out
}

// Provider provisions the machines of a run in one cloud.
type Provider interface {
	Kind() spec.ProviderKind
	// Scheme teaches a k8s client the provider's CRD types.
	Scheme() k8slib.ClientOption
	// Provision declares the run network and every machine. agents are the
	// pre-declared agent records (one per machine name) whose CloudInit
	// goes into the VM user-data; shared is what the provider-config check
	// observed of the profile's own objects. Nothing blocks here:
	// declarations return handles; Infra machines wait through Ready.
	Provision(ctx pipeline.Context, k8s *k8slib.Client, run spec.Run, agents map[string]pipeline.AgentHandle, shared Shared) (Infra, error)
	// Record declares one object of every kind the provider uses, so the
	// recording pass registers their entity workflows even when the
	// zero-value spec has no machines.
	Record(ctx pipeline.Context, k8s *k8slib.Client)
}

// Shared is the provider profile's own network objects a run joins, as the
// provider-config check observed them.
type Shared struct {
	// RouteTableID is the profile network's route out for machines without
	// a public address (Yandex), empty when it has none.
	RouteTableID string
}

// Registry maps kinds to providers.
type Registry map[spec.ProviderKind]Provider

// Default is every provider the pipeline ships.
func Default() Registry {
	return Registry{
		spec.ProviderYandex: Yandex{},
		spec.ProviderAWS:    AWS{},
	}
}

// For picks the provider of a run.
func (r Registry) For(kind spec.ProviderKind) (Provider, error) {
	p, ok := r[kind]
	if !ok {
		return nil, fmt.Errorf("provision: unsupported provider %q", kind)
	}
	return p, nil
}

// Names derives the resource names of one run: unique across runs of a
// namespace (entity ids) and across the cluster (cluster-scoped managed
// resources), readable in the cloud console.
type Names struct {
	prefix string
}

// NewNames builds the naming scheme of a run.
func NewNames(tenant, runID string) Names {
	return Names{prefix: spec.CloudNamePrefix(tenant, runID)}
}

// Prefix is the common prefix.
func (n Names) Prefix() string { return n.prefix }

// Network names the run network (aws; a Yandex run joins the profile's).
func (n Names) Network() string { return n.prefix + "-net" }

// Subnet names the run subnet.
func (n Names) Subnet() string { return n.prefix + "-subnet" }

// SecurityGroup names the run security group.
func (n Names) SecurityGroup() string { return n.prefix + "-sg" }

// Gateway names the internet gateway (aws) or the run's own NAT gateway
// (yandex, on a profile network without a route out).
func (n Names) Gateway() string { return n.prefix + "-igw" }

// RouteTable names the run's route table.
func (n Names) RouteTable() string { return n.prefix + "-rt" }

// Machine names one VM.
func (n Names) Machine(machine string) string { return n.prefix + "-" + topo.Slug(machine, 24) }

// Disk names one secondary disk of a machine.
func (n Names) Disk(machine, disk string) string {
	return n.Machine(machine) + "-" + topo.Slug(disk, 12)
}

// Rule names one security-group rule (aws).
func (n Names) Rule(kind string, i int) string { return fmt.Sprintf("%s-%s-%d", n.prefix, kind, i) }

// xpReady is the readiness of a crossplane managed resource: its Ready
// condition is True. For a beat after apply an MR carries no conditions at
// all; the library default (no conditions → ready) would latch such a
// record ready before the cloud object exists, so every resource carries
// this override.
func xpReady(c xpv1.Condition) bool { return c.Status == corev1.ConditionTrue }

// failedOn ends a resource's declaration at once when the cloud refuses it
// for good (cloudRefusal): a quota, a permission or a wrong request does not
// change while the run waits out the convergence timeout.
func failedOn[T any, PT interface {
	*T
	GetCondition(xpv1.ConditionType) xpv1.Condition
}]() k8slib.Option[T] {
	return k8slib.WithFailed(func(live *T) error { return refusedForGood(PT(live)) })
}

// refusedForGood is the cloud's lasting refusal of an object, nil otherwise.
func refusedForGood(live interface {
	GetCondition(condition xpv1.ConditionType) xpv1.Condition
},
) error {
	if err := cloudRefusal(live.GetCondition(xpv1.TypeSynced)); err != nil {
		return err
	}

	return cloudRefusal(live.GetCondition(lastAsyncOperation))
}

// lastAsyncOperation is the condition in which a provider that creates in the
// background puts the cloud's answer.
const lastAsyncOperation xpv1.ConditionType = "LastAsyncOperation"

// Refusals by what the cloud says. Permanent: an exhausted quota, missing
// rights or a request that is wrong in itself, which do not change while the
// run waits. Throttled: the API's
// request rate (Yandex Cloud answers it with ResourceExhausted "Request quota
// exceeded", AWS with RequestLimitExceeded or Throttling) and Yandex Cloud's
// limit on operations under way at once; the controller retries the call on
// its own, so it is not a refusal. Capacity shortages
// (InsufficientInstanceCapacity) match neither and do recover.
const (
	permanentRefusal = quotaRefusal + `|` + rightsRefusal + `|` + wrongRequest
	throttledRequest = `Request quota exceeded|number of active operations|` +
		`RequestLimitExceeded|Throttling|[Rr]ate exceeded`
)

// permanentPattern is every refusal that does not change while a run waits.
var permanentPattern = regexp.MustCompile(permanentRefusal)

const (
	quotaRefusal  = `ResourceExhausted|Quota limit|[Qq]uota exceeded|LimitExceeded`
	rightsRefusal = `PermissionDenied|[Pp]ermission denied|UnauthorizedOperation|AccessDenied`
	wrongRequest  = `code = InvalidArgument`
)

var (
	quotaPattern  = regexp.MustCompile(quotaRefusal)
	rightsPattern = regexp.MustCompile(rightsRefusal)
	throttled     = regexp.MustCompile(throttledRequest)
	// An exhausted quota is named by Yandex Cloud and is the code of the
	// error on AWS.
	yandexQuota = regexp.MustCompile(`Quota (?:limit )?([A-Za-z0-9_-]+\.[A-Za-z0-9._-]+) exceeded`)
	awsQuota    = regexp.MustCompile(`api error ([A-Za-z]+)`)
)

// passing says whether the controller's own retries get past the refusal. A
// quota Yandex Cloud names never is, even one on a rate of creation
// (vpc.externalAddressesCreation.rate): its room comes back in hours.
func passing(message string) bool {
	return throttled.MatchString(message) && !yandexQuota.MatchString(message)
}

// errCloudRefused is an object the cloud will not make however often it is asked.
var errCloudRefused = errors.New("the cloud refused")

// cloudRefusal is the controller's failure to sync or to create in the
// background when the cloud refused the object for good, nil otherwise.
func cloudRefusal(failure xpv1.Condition) error {
	if failure.Status != corev1.ConditionFalse {
		return nil
	}

	if failure.Type == xpv1.TypeSynced && failure.Reason != xpv1.ReasonReconcileError {
		return nil
	}

	if passing(failure.Message) || !permanentPattern.MatchString(failure.Message) {
		return nil
	}

	return fmt.Errorf("%w: %s", errCloudRefused, failure.Message)
}

// QuotaRefused says whether a readiness error is the cloud refusing a
// resource because a quota has no room, and names that quota when the cloud
// does. The room comes back, so such a run waits for the quota instead of
// failing; a missing right fails it as before.
func QuotaRefused(err error) (string, bool) {
	if err == nil {
		return "", false
	}

	message := err.Error()
	if passing(message) || !quotaPattern.MatchString(message) || rightsPattern.MatchString(message) {
		return "", false
	}

	for _, pattern := range []*regexp.Regexp{yandexQuota, awsQuota} {
		if named := pattern.FindStringSubmatch(message); named != nil {
			return named[1], true
		}
	}

	return "", true
}

// providerRef points a managed resource at the tenant's ProviderConfig.
func providerRef(name string) xpv1.ResourceSpec {
	return xpv1.ResourceSpec{ProviderConfigReference: &xpv1.Reference{Name: name}}
}

// ptr is the small price of foreign specs made of pointers.
func ptr[T any](v T) *T { return &v }

// strPtrs maps strings to pointer slices, the shape provider lists use.
func strPtrs(ss ...string) []*string {
	out := make([]*string, 0, len(ss))
	for _, s := range ss {
		out = append(out, ptr(s))
	}
	return out
}

// decodeSettings parses the provider settings JSON of a run into the
// provider's own struct; an empty settings blob is an error — the server
// always sends a baked value.
func decodeSettings[T any](raw json.RawMessage) (T, error) {
	var out T
	if len(raw) == 0 || strings.TrimSpace(string(raw)) == "null" {
		return out, fmt.Errorf("provision: empty provider settings")
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, fmt.Errorf("provision: settings: %w", err)
	}
	return out, nil
}

// labels are the provider labels every resource of a run carries; the
// run and tenant are always there so a console shows what a thing is.
func labels(run spec.Run, extra map[string]string) map[string]*string {
	out := map[string]*string{
		"stroppy-run":    ptr(topo.Slug(run.RunID, 63)),
		"stroppy-tenant": ptr(topo.Slug(run.Tenant, 63)),
	}
	for _, k := range topo.SortedKeys(extra) {
		out[topo.Slug(k, 63)] = ptr(extra[k])
	}
	return out
}

// intraCIDR is the AWS run VPC itself: every machine may talk to every
// other on every port (the benchmark topology decides the real flows; a
// security group per flow is a later refinement). Yandex runs open their
// allocated subnets instead (yandexIngress).
func intraCIDR(run spec.Run) string {
	if run.Network.CIDR != "" {
		return run.Network.CIDR
	}
	return "10.130.0.0/24"
}
