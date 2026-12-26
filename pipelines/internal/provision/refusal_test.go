package provision

import (
	"errors"
	"fmt"
	"testing"

	xpv1 "github.com/crossplane/crossplane-runtime/v2/apis/common/v1"
	corev1 "k8s.io/api/core/v1"
)

func TestCloudRefusalOnlyForGood(t *testing.T) {
	synced := func(status corev1.ConditionStatus, reason xpv1.ConditionReason, msg string) xpv1.Condition {
		return xpv1.Condition{Type: xpv1.TypeSynced, Status: status, Reason: reason, Message: msg}
	}
	for _, tc := range []struct {
		name string
		c    xpv1.Condition
		fail bool
	}{
		{"yandex quota", synced(corev1.ConditionFalse, xpv1.ReasonReconcileError, "create failed: rpc error: code = ResourceExhausted desc = Quota limit compute.ssdDisks.size exceeded"), true},
		{"yandex rights", synced(corev1.ConditionFalse, xpv1.ReasonReconcileError, "rpc error: code = PermissionDenied desc = Permission denied"), true},
		{"aws vcpu limit", synced(corev1.ConditionFalse, xpv1.ReasonReconcileError, "api error VcpuLimitExceeded: You have requested more vCPU capacity"), true},
		{"aws capacity recovers", synced(corev1.ConditionFalse, xpv1.ReasonReconcileError, "api error InsufficientInstanceCapacity"), false},
		{"transient", synced(corev1.ConditionFalse, xpv1.ReasonReconcileError, "connection reset by peer"), false},
		// The API's request rate, not a resource quota: the controller retries it.
		{"yandex request rate", synced(corev1.ConditionFalse, xpv1.ReasonReconcileError, "create failed: apply failed: Error while waiting operation to create instance: operation (id=fv41q0ho4ppq3e58dctu) poll fail: rpc error: code = ResourceExhausted desc = Request quota exceeded: "), false},
		// So many operations at once: the ones that run end within a minute or two.
		{"yandex operations at once", synced(corev1.ConditionFalse, xpv1.ReasonReconcileError, "create failed: apply failed: Error while requesting API to create instance: rpc error: code = ResourceExhausted desc = The limit on maximum number of active operations has exceeded.: "), false},
		{"aws request rate", synced(corev1.ConditionFalse, xpv1.ReasonReconcileError, "api error RequestLimitExceeded: Request limit exceeded."), false},
		{"aws throttling", synced(corev1.ConditionFalse, xpv1.ReasonReconcileError, "api error Throttling: Rate exceeded"), false},
		// A quota on how often something is created is a quota: its room comes back in hours, not between two retries.
		{"yandex creation rate quota", synced(corev1.ConditionFalse, xpv1.ReasonReconcileError, "create failed: apply failed: Error while requesting API to create instance: rpc error: code = ResourceExhausted desc = Quota vpc.externalAddressesCreation.rate exceeded: "), true},
		{"synced", synced(corev1.ConditionTrue, xpv1.ReasonReconcileSuccess, ""), false},
	} {
		if got := cloudRefusal(tc.c) != nil; got != tc.fail {
			t.Errorf("%s: refusal %v, want %v", tc.name, got, tc.fail)
		}
	}
}

func TestQuotaRefused(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		err     error
		quota   string
		refused bool
	}{
		{
			name: "yandex addresses", refused: true, quota: "vpc.externalAddresses.count",
			err: errors.New("k8s.compute.yandex-cloud.jet.crossplane.io.v1alpha1.Instance/stroppy-stroppy-io-6330738e-db-1: " +
				"failed: create failed: apply failed: Error while waiting operation to create instance: operation (id=fv4t) failed: " +
				"rpc error: code = ResourceExhausted desc = RESOURCE_EXHAUSTED: Quota limit vpc.externalAddresses.count exceeded: ; " +
				"last observed: Ready=False (Creating); Synced=False (ReconcileError: create failed: apply failed)"),
		},
		{
			name: "yandex disks through the machine's words", refused: true, quota: "compute.ssdDisks.size",
			err: fmt.Errorf("db-1: vm: %w", errors.New("Disk/x: failed: create failed: rpc error: code = ResourceExhausted desc = Quota limit compute.ssdDisks.size exceeded")),
		},
		{
			name: "aws vcpu", refused: true, quota: "VcpuLimitExceeded",
			err: errors.New("Instance/x: failed: api error VcpuLimitExceeded: You have requested more vCPU capacity than is available"),
		},
		{
			name: "a quota the cloud does not name", refused: true,
			err: errors.New("Disk/x: failed: rpc error: code = ResourceExhausted desc = quota exceeded"),
		},
		{
			name: "yandex creation rate", refused: true, quota: "vpc.externalAddressesCreation.rate",
			err: errors.New("Instance/x: did not become ready within 20m0s; last observed: Synced=False (ReconcileError: create failed: " +
				"apply failed: rpc error: code = ResourceExhausted desc = Quota vpc.externalAddressesCreation.rate exceeded: )"),
		},
		{
			name: "yandex rights", refused: false,
			err: errors.New("Instance/x: failed: rpc error: code = PermissionDenied desc = Permission denied"),
		},
		{
			name: "yandex request rate", refused: false,
			err: errors.New("Instance/x: failed: rpc error: code = ResourceExhausted desc = Request quota exceeded"),
		},
		{
			name: "yandex operations at once", refused: false,
			err: errors.New("Instance/x: failed: rpc error: code = ResourceExhausted desc = The limit on maximum number of active operations has exceeded."),
		},
		{
			name: "aws capacity", refused: false,
			err: errors.New("Instance/x: failed: api error InsufficientInstanceCapacity"),
		},
		{
			name: "another failure", refused: false,
			err: errors.New("agent lost"),
		},
		{
			name: "no error", refused: false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			quota, refused := QuotaRefused(tc.err)
			if refused != tc.refused || quota != tc.quota {
				t.Errorf("QuotaRefused = (%q, %v), want (%q, %v)", quota, refused, tc.quota, tc.refused)
			}
		})
	}
}
