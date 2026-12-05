package main

import (
	"fmt"
	"math"
	"time"
)

type ExecutionResult struct {
	RuleID                  string  `json:"rule_id"`
	Actuator                string  `json:"actuator"`
	RequestedDurationSecond int     `json:"requested_duration_seconds"`
	ActualDurationSecond    int     `json:"actual_duration_seconds"`
	DeliveredWaterL         float64 `json:"delivered_water_l"`
	LogicalStartOffset      string  `json:"logical_start_offset"`
	LogicalEndOffset        string  `json:"logical_end_offset"`
	Status                  string  `json:"status"`
	Error                   string  `json:"error,omitempty"`
}

type VirtualWaterPump struct {
	flowRateLMin    float64
	failureAfterSec map[int]int
	failureConsumed map[int]bool
}

func NewVirtualWaterPump(flowRateLMin float64, failureAfterSec map[int]int) (*VirtualWaterPump, error) {
	if !finiteValue(flowRateLMin) || flowRateLMin <= 0 {
		return nil, fmt.Errorf("pump flow rate must be finite and positive")
	}
	failures := make(map[int]int, len(failureAfterSec))
	for step, actualSeconds := range failureAfterSec {
		if step < 0 || actualSeconds < 0 {
			return nil, fmt.Errorf("actuator failure schedule must use nonnegative steps and durations")
		}
		failures[step] = actualSeconds
	}
	return &VirtualWaterPump{
		flowRateLMin: flowRateLMin, failureAfterSec: failures, failureConsumed: map[int]bool{},
	}, nil
}

func (p *VirtualWaterPump) Execute(step int, logicalStart time.Duration, command Command) ExecutionResult {
	result := ExecutionResult{
		RuleID: command.RuleID, Actuator: command.Actuator,
		RequestedDurationSecond: command.DurationSecond,
		ActualDurationSecond:    command.DurationSecond,
		LogicalStartOffset:      logicalStart.String(),
		Status:                  "completed",
	}
	if failedAt, scheduled := p.failureAfterSec[step]; scheduled && !p.failureConsumed[step] {
		p.failureConsumed[step] = true
		if failedAt < command.DurationSecond {
			result.ActualDurationSecond = failedAt
			result.Status = "failed"
			result.Error = fmt.Sprintf("injected actuator failure after %d seconds", failedAt)
		}
	}
	result.DeliveredWaterL = float64(result.ActualDurationSecond) * p.flowRateLMin / 60
	if math.IsNaN(result.DeliveredWaterL) || math.IsInf(result.DeliveredWaterL, 0) {
		result.Status = "failed"
		result.Error = "calculated delivered water is not finite"
		result.ActualDurationSecond = 0
		result.DeliveredWaterL = 0
	}
	result.LogicalEndOffset = (logicalStart + time.Duration(result.ActualDurationSecond)*time.Second).String()
	return result
}
