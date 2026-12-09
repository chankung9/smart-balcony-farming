package virtualnode

import (
	"fmt"
	"math"
	"time"

	waterbalance "container-water-balance-poc/model"
	"smart-balcony-farming/internal/contracts"
)

type Provider interface {
	Observe(float64, time.Time, int) (contracts.Observation, error)
}

type GoObservationProvider struct {
	ProviderID string
	SiteID     string
	Support    string
}

func (p GoObservationProvider) Observe(value float64, at time.Time, stepMinutes int) (contracts.Observation, error) {
	observation := contracts.Observation{
		Metric: "soil_water_content", Unit: "m3/m3",
		Timestamp:  at.UTC().Format(time.RFC3339Nano),
		ProviderID: p.ProviderID, SourceType: "simulation",
		QualityStatus:      "valid",
		SpatialContext:     map[string]any{"site_id": p.SiteID, "support": p.Support},
		TemporalResolution: resolution(stepMinutes),
	}
	if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || value > 1 {
		observation.QualityStatus = "invalid"
	} else {
		observation.Value = &value
	}
	if _, err := observation.Validate(); err != nil {
		return contracts.Observation{}, err
	}
	return observation, nil
}

type command struct {
	RuleID         string
	Actuator       string
	DurationSecond int
}

func evaluate(policy contracts.Policy, observation contracts.Observation) []command {
	if observation.QualityStatus != "valid" || observation.Value == nil {
		return nil
	}
	commands := make([]command, 0)
	for _, rule := range policy.Rules {
		if observation.Metric != rule.Condition.Metric ||
			!compare(*observation.Value, rule.Condition.Operator, policy.Parameters[rule.Condition.Parameter]) {
			continue
		}
		for _, action := range rule.Actions {
			commands = append(commands, command{
				RuleID: rule.ID, Actuator: action.Actuator,
				DurationSecond: int(policy.Parameters[action.DurationParameter]),
			})
		}
	}
	return commands
}

func compare(value float64, operator string, threshold float64) bool {
	switch operator {
	case "<":
		return value < threshold
	case "<=":
		return value <= threshold
	case "==":
		return value == threshold
	case "!=":
		return value != threshold
	case ">=":
		return value >= threshold
	case ">":
		return value > threshold
	default:
		return false
	}
}

type safetyGuard struct {
	lastPumpEnd    time.Duration
	hasPumpEnd     bool
	deliveredByDay map[int64]float64
}

func newSafetyGuard() *safetyGuard {
	return &safetyGuard{deliveredByDay: make(map[int64]float64)}
}

func (g *safetyGuard) check(config contracts.NodeConfiguration, observation contracts.Observation, action command, start, interval time.Duration) error {
	if _, err := observation.Validate(); err != nil {
		return fmt.Errorf("required observation is invalid: %w", err)
	}
	if observation.Metric != "soil_water_content" || observation.QualityStatus != "valid" ||
		observation.Value == nil || action.Actuator != "water_pump" {
		return fmt.Errorf("required valid soil-moisture observation and supported actuator are required")
	}
	if action.DurationSecond <= 0 || action.DurationSecond > config.Safety.MaxPumpDurationSeconds ||
		time.Duration(action.DurationSecond)*time.Second > interval {
		return fmt.Errorf("requested actuator duration exceeds local safety limits")
	}
	cooldown := time.Duration(config.Safety.MinimumCooldownMinutes) * time.Minute
	if g.hasPumpEnd && start-g.lastPumpEnd < cooldown {
		return fmt.Errorf("minimum pump cooldown has not elapsed")
	}
	projected := float64(action.DurationSecond) / 60 * config.FlowRateLPerMinute
	day := int64(start / (24 * time.Hour))
	if g.deliveredByDay[day]+projected > config.Safety.MaxDailyDeliveredL {
		return fmt.Errorf("maximum daily delivered water would be exceeded")
	}
	return nil
}

func (g *safetyGuard) record(config contracts.NodeConfiguration, start time.Duration, seconds int, delivered float64) {
	if seconds <= 0 || delivered <= 0 {
		return
	}
	end := start + time.Duration(seconds)*time.Second
	for cursor := start; cursor < end; {
		day := int64(cursor / (24 * time.Hour))
		nextDay := time.Duration(day+1) * 24 * time.Hour
		segmentEnd := end
		if nextDay < segmentEnd {
			segmentEnd = nextDay
		}
		portion := delivered * float64(segmentEnd-cursor) / float64(end-start)
		g.deliveredByDay[day] += portion
		cursor = segmentEnd
	}
	g.lastPumpEnd = end
	g.hasPumpEnd = true
}

func resolution(minutes int) string {
	if minutes%60 == 0 {
		return fmt.Sprintf("PT%dH", minutes/60)
	}
	return fmt.Sprintf("PT%dM", minutes)
}

func waterModel(configuration contracts.NodeConfiguration) waterbalance.Config {
	return waterbalance.Config{
		VolumeL: configuration.Model.VolumeL, AreaM2: configuration.Model.AreaM2,
		CapacityVWC: configuration.Model.CapacityVWC, SaturationVWC: configuration.Model.SaturationVWC,
		InitialVWC: configuration.Model.InitialVWC,
	}
}
