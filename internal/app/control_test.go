package app

import (
	"testing"

	"smart-balcony-farming/internal/contracts"
)

func TestValidateConfigurationRejectsUnsafeBounds(t *testing.T) {
	configuration := contracts.NodeConfiguration{
		Model: contracts.WaterBalanceConfiguration{
			VolumeL: 10, AreaM2: 0.05, CapacityVWC: 0.45,
			SaturationVWC: 0.65, InitialVWC: 0.2,
		},
		StepMinutes: 15, ETMMDay: 6, FlowRateLPerMinute: 0.6,
		Safety: contracts.SafetyConfiguration{
			MaxPumpDurationSeconds: 120, MaxDailyDeliveredL: 1.2,
			MinimumCooldownMinutes: 60,
		},
		ProviderID: "virtual-node", SiteID: "balcony", SpatialSupport: "container",
	}
	if err := ValidateConfiguration(configuration); err != nil {
		t.Fatalf("valid configuration rejected: %v", err)
	}
	configuration.Safety.MaxPumpDurationSeconds = 901
	if err := ValidateConfiguration(configuration); err == nil {
		t.Fatal("configuration allowed an action longer than its control interval")
	}
}

func TestPolicyValidationRejectsUnknownActuator(t *testing.T) {
	policy := contracts.Policy{
		PolicyID: "watering", Version: "1.0.0",
		Parameters: map[string]float64{"threshold": 0.3, "duration": 30},
		Rules: []contracts.PolicyRule{{
			ID: "dry", Condition: contracts.PolicyCondition{
				Metric: "soil_water_content", Operator: "<", Parameter: "threshold",
			},
			Actions: []contracts.PolicyAction{{Actuator: "unknown", DurationParameter: "duration"}},
		}},
	}
	if err := policy.Validate(); err == nil {
		t.Fatal("policy accepted an unsupported actuator")
	}
}
