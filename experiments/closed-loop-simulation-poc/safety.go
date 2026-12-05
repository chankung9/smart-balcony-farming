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
	config         SafetyConfig
	flowRateLMin   float64
	logicalDay     int
	dailyDelivered float64
	lastPumpEnd    time.Duration
	hasPumpEnd     bool
}

func NewSafetyGuard(config SafetyConfig, flowRateLMin float64) (*SafetyGuard, error) {
	if config.MaxPumpDurationSeconds <= 0 || !finiteValue(config.MaxDailyDeliveredL) ||
		config.MaxDailyDeliveredL <= 0 || config.MinimumCooldownMinutes < 0 ||
		int64(config.MinimumCooldownMinutes) > maxSafeCooldownMinutes ||
		!finiteValue(flowRateLMin) || flowRateLMin <= 0 {
		return nil, fmt.Errorf("invalid safety or pump configuration")
	}
	return &SafetyGuard{config: config, flowRateLMin: flowRateLMin}, nil
}

func (g *SafetyGuard) Validate(observation Observation, command Command, now, interval time.Duration) error {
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
	if interval <= 0 || command.DurationSecond > int(interval/time.Second) {
		return fmt.Errorf("action duration exceeds the simulation interval")
	}
	day := int(now / (24 * time.Hour))
	if day != g.logicalDay {
		g.logicalDay = day
		g.dailyDelivered = 0
	}
	if g.hasPumpEnd && now-g.lastPumpEnd < time.Duration(g.config.MinimumCooldownMinutes)*time.Minute {
		return fmt.Errorf("minimum pump cooldown has not elapsed")
	}
	projected := float64(command.DurationSecond) * g.flowRateLMin / 60
	if !finiteValue(projected) || g.dailyDelivered+projected > g.config.MaxDailyDeliveredL {
		return fmt.Errorf("maximum daily delivered water would be exceeded")
	}
	return nil
}

func (g *SafetyGuard) RecordDelivery(now time.Duration, actualDurationSeconds int, deliveredL float64) {
	day := int(now / (24 * time.Hour))
	if day != g.logicalDay {
		g.logicalDay = day
		g.dailyDelivered = 0
	}
	if deliveredL > 0 {
		g.dailyDelivered += deliveredL
		g.lastPumpEnd = now + time.Duration(actualDurationSeconds)*time.Second
		g.hasPumpEnd = true
	}
}
