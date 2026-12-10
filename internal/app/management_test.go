package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"smart-balcony-farming/internal/contracts"
)

type managementRepositoryStub struct {
	devices        []contracts.ManagedDevice
	device         contracts.ManagedDevice
	reconciliation contracts.Reconciliation
	listLimit      int
}

func (r *managementRepositoryStub) ListManagedDevices(_ context.Context, limit int) ([]contracts.ManagedDevice, error) {
	r.listLimit = limit
	return r.devices, nil
}

func (r *managementRepositoryStub) ManagedDevice(context.Context, string) (contracts.ManagedDevice, error) {
	return r.device, nil
}

func (*managementRepositoryStub) LatestObservationHistory(context.Context, string) ([]contracts.ObservationHistoryItem, error) {
	return nil, nil
}

func (*managementRepositoryStub) ObservationHistory(context.Context, string, int) ([]contracts.ObservationHistoryItem, error) {
	return nil, nil
}

func (*managementRepositoryStub) EventHistory(context.Context, string, int) ([]contracts.EventHistoryItem, error) {
	return nil, nil
}

func (*managementRepositoryStub) DesiredStateHistory(context.Context, string, int) ([]contracts.DesiredStateHistoryItem, error) {
	return nil, nil
}

func (r *managementRepositoryStub) Reconciliation(context.Context, string) (contracts.Reconciliation, error) {
	return r.reconciliation, nil
}

func TestManagedDeviceFreshnessUsesLastIngestionWithoutClaimingConnectivity(t *testing.T) {
	now := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	freshAt := now.Add(-time.Minute)
	staleAt := now.Add(-20 * time.Minute)
	repository := &managementRepositoryStub{devices: []contracts.ManagedDevice{
		{Device: contracts.Device{ID: "fresh"}, LastSeenAt: &freshAt},
		{Device: contracts.Device{ID: "stale"}, LastSeenAt: &staleAt},
		{Device: contracts.Device{ID: "unknown"}},
	}}
	service := NewManagementService(repository)
	service.now = func() time.Time { return now }

	devices, err := service.ListDevices(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if repository.listLimit != defaultManagementLimit {
		t.Fatalf("default query limit = %d, want %d", repository.listLimit, defaultManagementLimit)
	}
	want := []string{"recent_activity", "stale_data", "no_data"}
	for i := range want {
		if devices[i].FreshnessAssessment != want[i] {
			t.Errorf("device %q assessment = %q, want %q", devices[i].ID, devices[i].FreshnessAssessment, want[i])
		}
	}
	if devices[2].SecondsSinceLastSeen != nil {
		t.Fatal("device without reports received a synthetic age")
	}
}

func TestManagementRejectsOutOfRangeLimits(t *testing.T) {
	service := NewManagementService(&managementRepositoryStub{})
	for _, limit := range []int{-1, maxManagementLimit + 1} {
		if _, err := service.ListDevices(context.Background(), limit); !errors.Is(err, ErrInvalidQueryLimit) {
			t.Fatalf("limit %d error = %v, want ErrInvalidQueryLimit", limit, err)
		}
	}
}

func TestReconciliationClassifiesDesiredAndReportedState(t *testing.T) {
	desired := contracts.DesiredState{
		Revision: 3, PolicyVersion: 4, ConfigurationVersion: 5,
		Policy: contracts.Policy{Version: "1.2.0"},
	}
	matching := contracts.ReportedState{
		DesiredRevision: 3, PolicyVersion: 4, ConfigurationVersion: 5,
		ActivePolicyVersion: "1.2.0", ActiveConfiguration: "5", Status: "running",
	}
	for _, test := range []struct {
		name       string
		snapshot   contracts.Reconciliation
		wantStatus string
	}{
		{name: "not configured", snapshot: contracts.Reconciliation{}, wantStatus: "not_configured"},
		{name: "awaiting first report", snapshot: contracts.Reconciliation{Desired: &desired}, wantStatus: "awaiting_report"},
		{name: "behind desired revision", snapshot: contracts.Reconciliation{
			Desired: &desired, Reported: &contracts.ReportedState{DesiredRevision: 2},
		}, wantStatus: "awaiting_report"},
		{name: "reported mismatch", snapshot: contracts.Reconciliation{
			Desired: &desired, Reported: &contracts.ReportedState{DesiredRevision: 3},
		}, wantStatus: "reported_mismatch"},
		{name: "reconciled", snapshot: contracts.Reconciliation{
			Desired: &desired, Reported: &matching,
		}, wantStatus: "reconciled"},
	} {
		t.Run(test.name, func(t *testing.T) {
			service := NewManagementService(&managementRepositoryStub{reconciliation: test.snapshot})
			result, err := service.Reconciliation(context.Background(), "device")
			if err != nil {
				t.Fatal(err)
			}
			if result.Status != test.wantStatus {
				t.Fatalf("status = %q, want %q", result.Status, test.wantStatus)
			}
		})
	}
}
