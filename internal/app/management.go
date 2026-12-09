package app

import (
	"context"
	"fmt"
	"time"

	"smart-balcony-farming/internal/contracts"
)

const (
	defaultManagementLimit = 50
	maxManagementLimit     = 200
	recentActivityWindow   = 15 * time.Minute
)

type ManagementRepository interface {
	ListManagedDevices(context.Context, int) ([]contracts.ManagedDevice, error)
	ManagedDevice(context.Context, string) (contracts.ManagedDevice, error)
	LatestObservationHistory(context.Context, string) ([]contracts.ObservationHistoryItem, error)
	ObservationHistory(context.Context, string, int) ([]contracts.ObservationHistoryItem, error)
	EventHistory(context.Context, string, int) ([]contracts.EventHistoryItem, error)
	DesiredStateHistory(context.Context, string, int) ([]contracts.DesiredStateHistoryItem, error)
	Reconciliation(context.Context, string) (contracts.Reconciliation, error)
}

type ManagementService struct {
	repository ManagementRepository
	now        func() time.Time
}

func NewManagementService(repository ManagementRepository) *ManagementService {
	return &ManagementService{repository: repository, now: time.Now}
}

func (s *ManagementService) ListDevices(ctx context.Context, limit int) ([]contracts.ManagedDevice, error) {
	limit, err := normalizeManagementLimit(limit)
	if err != nil {
		return nil, err
	}
	devices, err := s.repository.ListManagedDevices(ctx, limit)
	if err != nil {
		return nil, fmt.Errorf("list managed devices: %w", err)
	}
	for i := range devices {
		s.assessFreshness(&devices[i])
	}
	return devices, nil
}

func (s *ManagementService) Device(ctx context.Context, id string) (contracts.ManagedDevice, error) {
	device, err := s.repository.ManagedDevice(ctx, id)
	if err != nil {
		return contracts.ManagedDevice{}, fmt.Errorf("get managed device: %w", err)
	}
	s.assessFreshness(&device)
	return device, nil
}

func (s *ManagementService) LatestObservations(ctx context.Context, id string) ([]contracts.ObservationHistoryItem, error) {
	items, err := s.repository.LatestObservationHistory(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get latest managed observations: %w", err)
	}
	return items, nil
}

func (s *ManagementService) ObservationHistory(ctx context.Context, id string, limit int) ([]contracts.ObservationHistoryItem, error) {
	limit, err := normalizeManagementLimit(limit)
	if err != nil {
		return nil, err
	}
	items, err := s.repository.ObservationHistory(ctx, id, limit)
	if err != nil {
		return nil, fmt.Errorf("get managed observation history: %w", err)
	}
	return items, nil
}

func (s *ManagementService) EventHistory(ctx context.Context, id string, limit int) ([]contracts.EventHistoryItem, error) {
	limit, err := normalizeManagementLimit(limit)
	if err != nil {
		return nil, err
	}
	items, err := s.repository.EventHistory(ctx, id, limit)
	if err != nil {
		return nil, fmt.Errorf("get managed event history: %w", err)
	}
	return items, nil
}

func (s *ManagementService) DesiredStateHistory(ctx context.Context, id string, limit int) ([]contracts.DesiredStateHistoryItem, error) {
	limit, err := normalizeManagementLimit(limit)
	if err != nil {
		return nil, err
	}
	items, err := s.repository.DesiredStateHistory(ctx, id, limit)
	if err != nil {
		return nil, fmt.Errorf("get desired state history: %w", err)
	}
	return items, nil
}

func (s *ManagementService) Reconciliation(ctx context.Context, id string) (contracts.Reconciliation, error) {
	status, err := s.repository.Reconciliation(ctx, id)
	if err != nil {
		return contracts.Reconciliation{}, fmt.Errorf("get device reconciliation: %w", err)
	}
	switch {
	case status.Desired == nil:
		status.Status = "not_configured"
	case status.Reported == nil:
		status.Status = "awaiting_report"
	case status.Reported.DesiredRevision < status.Desired.Revision:
		status.Status = "awaiting_report"
	case status.Reported.DesiredRevision != status.Desired.Revision ||
		status.Reported.PolicyVersion != status.Desired.PolicyVersion ||
		status.Reported.ConfigurationVersion != status.Desired.ConfigurationVersion ||
		status.Reported.ActivePolicyVersion != status.Desired.Policy.Version ||
		status.Reported.ActiveConfiguration != fmt.Sprint(status.Desired.ConfigurationVersion) ||
		status.Reported.Status != "running":
		status.Status = "reported_mismatch"
	default:
		status.Status = "reconciled"
	}
	return status, nil
}

func (s *ManagementService) assessFreshness(device *contracts.ManagedDevice) {
	if device.LastSeenAt == nil {
		device.FreshnessAssessment = "no_data"
		device.SecondsSinceLastSeen = nil
		return
	}
	age := s.now().Sub(*device.LastSeenAt)
	if age < 0 {
		age = 0
	}
	seconds := int64(age / time.Second)
	device.SecondsSinceLastSeen = &seconds
	if age <= recentActivityWindow {
		device.FreshnessAssessment = "recent_activity"
		return
	}
	device.FreshnessAssessment = "stale_data"
}

func normalizeManagementLimit(limit int) (int, error) {
	if limit == 0 {
		return defaultManagementLimit, nil
	}
	if limit < 1 || limit > maxManagementLimit {
		return 0, ErrInvalidQueryLimit
	}
	return limit, nil
}
