package main

import (
	"fmt"
	"time"
)

type SafetyConfig struct {
	MaxPumpDurationSeconds int     `json:"max_pump_duration_seconds"`
	MaxDailyDeliveredL     float64 `json:"max_daily_delivered_l"`
	MinimumCooldownMinutes int     `json:"minimum_cooldown_minutes"`
}

const maxSafeCooldownMinutes = int64((1<<63 - 1) / int64(time.Minute))

type SafetyGuard struct {
	config              SafetyConfig
	flowRateLMin        float64
	dailyDeliveredByDay map[int64]float64
	lastPumpEnd         time.Duration
	hasPumpEnd          bool
}

func NewSafetyGuard(config SafetyConfig, flowRateLMin float64) (*SafetyGuard, error) {
	if config.MaxPumpDurationSeconds <= 0 || !finiteValue(config.MaxDailyDeliveredL) ||
		config.MaxDailyDeliveredL <= 0 || config.MinimumCooldownMinutes < 0 ||
		int64(config.MinimumCooldownMinutes) > maxSafeCooldownMinutes ||
		!finiteValue(flowRateLMin) || flowRateLMin <= 0 {
		return nil, fmt.Errorf("invalid safety or pump configuration")
	}
	return &SafetyGuard{
		config: config, flowRateLMin: flowRateLMin, dailyDeliveredByDay: map[int64]float64{},
	}, nil
}

func (g *SafetyGuard) Validate(observation Observation, command Command, logicalStart, remainingInterval time.Duration) error {
	if g == nil {
		return fmt.Errorf("safety guard is required")
	}
	if err := observation.Validate(); err != nil {
		return fmt.Errorf("required observation is invalid: %w", err)
	}
	if observation.Metric != "soil_water_content" || observation.Unit != "m3/m3" {
		return fmt.Errorf("required observation must be soil_water_content in m3/m3")
	}
	if observation.QualityStatus != "valid" || observation.Value == nil {
		return fmt.Errorf("required observation quality is %s", observation.QualityStatus)
	}
	if command.Actuator != "water_pump" {
		return fmt.Errorf("unsupported actuator %q", command.Actuator)
	}
	if command.DurationSecond <= 0 || command.DurationSecond > g.config.MaxPumpDurationSeconds {
		return fmt.Errorf("pump duration exceeds the configured maximum")
	}
	if logicalStart < 0 || remainingInterval <= 0 || command.DurationSecond > int(remainingInterval/time.Second) {
		return fmt.Errorf("action duration exceeds the simulation interval")
	}
	if g.hasPumpEnd && logicalStart-g.lastPumpEnd < time.Duration(g.config.MinimumCooldownMinutes)*time.Minute {
		return fmt.Errorf("minimum pump cooldown has not elapsed")
	}
	duration := time.Duration(command.DurationSecond) * time.Second
	if err := g.checkDailyLimit(logicalStart, duration); err != nil {
		return err
	}
	return nil
}

func (g *SafetyGuard) checkDailyLimit(logicalStart, duration time.Duration) error {
	end := logicalStart + duration
	for cursor := logicalStart; cursor < end; {
		day := int64(cursor / (24 * time.Hour))
		nextDay := time.Duration(day+1) * 24 * time.Hour
		segmentEnd := end
		if nextDay < segmentEnd {
			segmentEnd = nextDay
		}
		segmentDuration := segmentEnd - cursor
		projected := float64(segmentDuration) / float64(time.Minute) * g.flowRateLMin
		if !finiteValue(projected) ||
			g.dailyDeliveredByDay[day]+projected > g.config.MaxDailyDeliveredL {
			return fmt.Errorf("maximum daily delivered water would be exceeded")
		}
		cursor = segmentEnd
	}
	return nil
}

func (g *SafetyGuard) RecordDelivery(logicalStart time.Duration, actualDurationSeconds int, deliveredL float64) {
	if actualDurationSeconds <= 0 || deliveredL <= 0 {
		return
	}
	duration := time.Duration(actualDurationSeconds) * time.Second
	end := logicalStart + duration
	remainingWater := deliveredL
	for cursor := logicalStart; cursor < end; {
		day := int64(cursor / (24 * time.Hour))
		nextDay := time.Duration(day+1) * 24 * time.Hour
		segmentEnd := end
		if nextDay < segmentEnd {
			segmentEnd = nextDay
		}
		segmentDuration := segmentEnd - cursor
		water := remainingWater
		if segmentEnd != end {
			water = deliveredL * float64(segmentDuration) / float64(duration)
			remainingWater -= water
		}
		g.dailyDeliveredByDay[day] += water
		cursor = segmentEnd
	}
	if deliveredL > 0 {
		g.lastPumpEnd = end
		g.hasPumpEnd = true
	}
}
