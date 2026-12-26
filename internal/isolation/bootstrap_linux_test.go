//go:build linux

package isolation

import (
	"context"
	"testing"
	"time"
)

func TestProbeReportsVerifiedNamespacesOrExplicitlyUnavailable(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	report := Probe(ctx)
	if !report.Available {
		if report.Reason == "" {
			t.Fatal("unavailable namespace probe must explain why it is unavailable")
		}
		t.Logf("namespace bootstrap unavailable on this runner: %s", report.Reason)
		return
	}
	if report.UserNamespace == "" || report.MountNamespace == "" || report.PIDNamespace == "" {
		t.Fatalf("available report is missing namespace identities: %+v", report)
	}
	if report.UserNamespace == report.ParentUserNS ||
		report.MountNamespace == report.ParentMountNS ||
		report.PIDNamespace == report.ParentPIDNS {
		t.Fatalf("child did not enter distinct namespaces: %+v", report)
	}
	if !report.MountsPrivate {
		t.Fatalf("mount propagation was not made private: %+v", report)
	}
}
