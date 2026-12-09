package app

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"smart-balcony-farming/internal/contracts"
)

type ControlRepository interface {
	PublishDesiredState(context.Context, string, contracts.Policy, contracts.NodeConfiguration) (contracts.DesiredState, error)
	DesiredState(context.Context, string) (contracts.DesiredState, error)
	ReportState(context.Context, string, contracts.ReportedState) (bool, error)
	LatestReportedState(context.Context, string) (contracts.ReportedState, error)
}

type ControlService struct {
	repository ControlRepository
}

func NewControlService(repository ControlRepository) *ControlService {
	return &ControlService{repository: repository}
}

func (s *ControlService) Publish(ctx context.Context, deviceID string, policy contracts.Policy, configuration contracts.NodeConfiguration) (contracts.DesiredState, error) {
	if err := policy.Validate(); err != nil {
		return contracts.DesiredState{}, fmt.Errorf("%w: %v", ErrInvalidPolicy, err)
	}
	if err := ValidateConfiguration(configuration); err != nil {
		return contracts.DesiredState{}, fmt.Errorf("%w: %v", ErrInvalidConfiguration, err)
	}
	return s.repository.PublishDesiredState(ctx, deviceID, policy, configuration)
}

func (s *ControlService) Desired(ctx context.Context, deviceID string) (contracts.DesiredState, error) {
	return s.repository.DesiredState(ctx, deviceID)
}

func (s *ControlService) Report(ctx context.Context, deviceID string, report contracts.ReportedState) (bool, error) {
	if report.DesiredRevision < 1 || report.PolicyVersion < 1 ||
		report.ConfigurationVersion < 1 || strings.TrimSpace(report.ActivePolicyVersion) == "" ||
		strings.TrimSpace(report.ActiveConfiguration) == "" || report.ReportedAt.IsZero() ||
		report.Status != "running" {
		return false, ErrInvalidReportedState
	}
	return s.repository.ReportState(ctx, deviceID, report)
}

func (s *ControlService) LatestReported(ctx context.Context, deviceID string) (contracts.ReportedState, error) {
	return s.repository.LatestReportedState(ctx, deviceID)
}

func ValidateConfiguration(c contracts.NodeConfiguration) error {
	values := []float64{
		c.Model.VolumeL, c.Model.AreaM2, c.Model.CapacityVWC, c.Model.SaturationVWC,
		c.Model.InitialVWC, c.ETMMDay, c.RainMMDay, c.FlowRateLPerMinute,
		c.Safety.MaxDailyDeliveredL,
	}
	for _, value := range values {
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return fmt.Errorf("configuration values must be finite")
		}
	}
	if c.Model.VolumeL <= 0 || c.Model.AreaM2 <= 0 || c.Model.CapacityVWC <= 0 ||
		c.Model.CapacityVWC > c.Model.SaturationVWC || c.Model.SaturationVWC > 1 ||
		c.Model.InitialVWC < 0 || c.Model.InitialVWC > c.Model.SaturationVWC {
		return fmt.Errorf("water-balance model configuration is invalid")
	}
	if c.StepMinutes < 1 || c.StepMinutes > 1440 ||
		c.ETMMDay < 0 || c.RainMMDay < 0 || c.FlowRateLPerMinute <= 0 {
		return fmt.Errorf("simulation interval or forcing is invalid")
	}
	if c.Safety.MaxPumpDurationSeconds < 1 ||
		c.Safety.MaxPumpDurationSeconds > c.StepMinutes*60 ||
		c.Safety.MaxDailyDeliveredL <= 0 || c.Safety.MinimumCooldownMinutes < 0 ||
		int64(c.Safety.MinimumCooldownMinutes) > int64((1<<63-1)/int64(time.Minute)) {
		return fmt.Errorf("safety configuration is invalid")
	}
	if strings.TrimSpace(c.ProviderID) == "" || strings.TrimSpace(c.SiteID) == "" ||
		strings.TrimSpace(c.SpatialSupport) == "" {
		return fmt.Errorf("observation provenance is required")
	}
	return nil
}
