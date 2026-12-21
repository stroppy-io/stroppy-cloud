package cloud

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yandex-cloud/go-genproto/yandex/cloud/compute/v1"
	"github.com/yandex-cloud/go-genproto/yandex/cloud/quotamanager/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

type quotaListFunc func(*quotamanager.ListQuotaLimitsRequest) (*quotamanager.ListQuotaLimitsResponse, error)

func (f quotaListFunc) List(_ context.Context, req *quotamanager.ListQuotaLimitsRequest, _ ...grpc.CallOption) (*quotamanager.ListQuotaLimitsResponse, error) {
	return f(req)
}

func TestYandexQuotasPaginationAndScope(t *testing.T) {
	var calls []string
	client := quotaListFunc(func(req *quotamanager.ListQuotaLimitsRequest) (*quotamanager.ListQuotaLimitsResponse, error) {
		require.Equal(t, "resource-manager.cloud", req.Resource.Type)
		require.Equal(t, "cloud-id", req.Resource.Id)
		calls = append(calls, req.Service+":"+req.PageToken)
		switch req.Service + ":" + req.PageToken {
		case "compute:":
			return &quotamanager.ListQuotaLimitsResponse{NextPageToken: "page2", QuotaLimits: []*quotamanager.QuotaLimit{{QuotaId: "unrelated"}}}, nil
		case "compute:page2":
			return &quotamanager.ListQuotaLimitsResponse{QuotaLimits: []*quotamanager.QuotaLimit{{QuotaId: "compute.instanceCores.count", Limit: wrapperspb.Double(32), Usage: wrapperspb.Double(8)}}}, nil
		default:
			return &quotamanager.ListQuotaLimitsResponse{}, nil
		}
	})
	res, err := readYandexQuotas(context.Background(), client, "cloud-id")
	require.NoError(t, err)
	require.Equal(t, []string{"compute:", "compute:page2", "vpc:"}, calls)
	require.Equal(t, "cloud:cloud-id", res.Scope)
	require.Empty(t, res.UnavailableReason)
	require.Len(t, res.Quotas, 1)
	require.Equal(t, float64(32), res.Quotas[0].Limit)
	require.Equal(t, float64(8), res.Quotas[0].Used)
	require.Empty(t, res.Quotas[0].Zone, "cloud quotas must not be labeled as zone quotas")
}

func TestYandexQuotasPermissionDenied(t *testing.T) {
	for _, deniedCall := range []int{1, 2, 3} {
		t.Run(string(rune('0'+deniedCall)), func(t *testing.T) {
			calls := 0
			client := quotaListFunc(func(req *quotamanager.ListQuotaLimitsRequest) (*quotamanager.ListQuotaLimitsResponse, error) {
				calls++
				if calls == deniedCall {
					return nil, status.Error(codes.PermissionDenied, "not authorized")
				}
				page := &quotamanager.ListQuotaLimitsResponse{QuotaLimits: []*quotamanager.QuotaLimit{{QuotaId: "compute.instanceCores.count", Limit: wrapperspb.Double(32), Usage: wrapperspb.Double(8)}}}
				if req.PageToken == "" && req.Service == "compute" {
					page.NextPageToken = "page2"
				}
				return page, nil
			})
			res, err := readYandexQuotas(context.Background(), client, "cloud-id")
			require.NoError(t, err)
			require.Equal(t, deniedCall, calls)
			require.Equal(t, "permission_denied", res.UnavailableReason)
			require.Equal(t, "cloud:cloud-id", res.Scope)
			require.False(t, res.ObservedAt.IsZero())
			require.NotNil(t, res.Quotas)
			require.Empty(t, res.Quotas, "partial snapshots must be discarded")
		})
	}
}

func TestYandexQuotasOperationalErrorsRemainErrors(t *testing.T) {
	for _, code := range []codes.Code{codes.Unauthenticated, codes.Unavailable, codes.DeadlineExceeded, codes.Canceled, codes.InvalidArgument} {
		t.Run(code.String(), func(t *testing.T) {
			client := quotaListFunc(func(*quotamanager.ListQuotaLimitsRequest) (*quotamanager.ListQuotaLimitsResponse, error) {
				return nil, status.Error(code, "request failed")
			})
			res, err := readYandexQuotas(context.Background(), client, "cloud-id")
			require.Error(t, err)
			require.Equal(t, code, status.Code(err))
			require.Empty(t, res.UnavailableReason)
		})
	}
}

func TestYandexZonalQuotas(t *testing.T) {
	client := quotaListFunc(func(req *quotamanager.ListQuotaLimitsRequest) (*quotamanager.ListQuotaLimitsResponse, error) {
		if req.Service != "compute" {
			return &quotamanager.ListQuotaLimitsResponse{}, nil
		}
		return &quotamanager.ListQuotaLimitsResponse{QuotaLimits: []*quotamanager.QuotaLimit{
			{QuotaId: "compute.ssdDisks.size.ru-central1-d", Limit: wrapperspb.Double(7e12), Usage: wrapperspb.Double(5e12)},
			{QuotaId: "compute.instanceCores.count.ru-central1-d", Limit: wrapperspb.Double(170), Usage: wrapperspb.Double(44)},
			{QuotaId: "compute.instanceCores.count", Limit: wrapperspb.Double(500), Usage: wrapperspb.Double(60)},
			{QuotaId: "compute.ssdDisks.size.ru-central1-d.extra", Limit: wrapperspb.Double(1)},
			{QuotaId: "compute.instanceT4Gpus.count.ru-central1-d", Limit: wrapperspb.Double(1)},
		}}, nil
	})
	res, err := readYandexQuotas(context.Background(), client, "cloud-id")
	require.NoError(t, err)
	got := map[string]float64{}
	for _, q := range res.Quotas {
		got[q.Name+"@"+q.Zone] = q.Limit
	}
	require.Equal(t, map[string]float64{
		"compute.ssdDisks.size@ru-central1-d":       7e12,
		"compute.instanceCores.count@ru-central1-d": 170,
		"compute.instanceCores.count@":              500,
	}, got)
}

type instanceListFunc func(*compute.ListInstancesRequest) (*compute.ListInstancesResponse, error)

func (f instanceListFunc) List(_ context.Context, req *compute.ListInstancesRequest, _ ...grpc.CallOption) (*compute.ListInstancesResponse, error) {
	return f(req)
}

// The folder's machines the platform made, every page of them: the server
// tells a leaked one from a live run's by its name.
func TestYandexMachinesOfThePlatform(t *testing.T) {
	t.Parallel()

	created := time.Date(2026, 12, 17, 21, 13, 0, 0, time.UTC)
	client := instanceListFunc(func(req *compute.ListInstancesRequest) (*compute.ListInstancesResponse, error) {
		require.Equal(t, "folder-id", req.GetFolderId())
		if req.GetPageToken() == "" {
			return &compute.ListInstancesResponse{NextPageToken: "page2", Instances: []*compute.Instance{
				{Name: "stroppy-acme-7902005f-db-1", ZoneId: "ru-central1-d", CreatedAt: timestamppb.New(created)},
				{Name: "someone-elses-vm", ZoneId: "ru-central1-d"},
			}}, nil
		}

		return &compute.ListInstancesResponse{Instances: []*compute.Instance{
			{Name: "stroppy-acme-7902005f-runner-1", ZoneId: "ru-central1-a", CreatedAt: timestamppb.New(created)},
		}}, nil
	})

	machines, reason, err := readYandexMachines(context.Background(), client, "folder-id")
	require.NoError(t, err)
	require.Empty(t, reason)
	require.Equal(t, []spec.CloudMachine{
		{Name: "stroppy-acme-7902005f-db-1", Zone: "ru-central1-d", CreatedAt: created},
		{Name: "stroppy-acme-7902005f-runner-1", Zone: "ru-central1-a", CreatedAt: created},
	}, machines)
}

// A key that may not list the folder's machines says so; it is no error.
func TestYandexMachinesPermissionDenied(t *testing.T) {
	t.Parallel()

	client := instanceListFunc(func(*compute.ListInstancesRequest) (*compute.ListInstancesResponse, error) {
		return nil, status.Error(codes.PermissionDenied, "not authorized")
	})

	machines, reason, err := readYandexMachines(context.Background(), client, "folder-id")
	require.NoError(t, err)
	require.Nil(t, machines)
	require.Equal(t, "permission_denied", reason)
}
