package main

import (
	"fmt"
	"time"
)

type NodeIntervalResult struct {
	Decisions        []Decision        `json:"decisions"`
	Commands         []Command         `json:"commands"`
	Executions       []ExecutionResult `json:"executions"`
	SafetyRejections []SafetyRejection `json:"safety_rejections"`
	ActivePolicy     string            `json:"active_policy_version"`
}

type SafetyRejection struct {
	RuleID             string `json:"rule_id"`
	LogicalStartOffset string `json:"logical_start_offset"`
	ProposedLogicalEnd string `json:"proposed_logical_end_offset"`
	Reason             string `json:"reason"`
}

type AutonomousNode struct {
	policy *PolicyEngine
	safety *SafetyGuard
	pump   *VirtualWaterPump
}

func NewAutonomousNode(policy *PolicyEngine, safety *SafetyGuard, pump *VirtualWaterPump) (*AutonomousNode, error) {
	if policy == nil || safety == nil || pump == nil {
		return nil, fmt.Errorf("node requires a policy engine, safety guard, and actuator")
	}
	return &AutonomousNode{policy: policy, safety: safety, pump: pump}, nil
}

func (n *AutonomousNode) ApplyPolicyUpdate(data []byte) (bool, error) {
	err := n.policy.Activate(data)
	return err == nil, err
}

func (n *AutonomousNode) ActivePolicyVersion() string { return n.policy.ActiveVersion() }

func (n *AutonomousNode) Process(step int, now, interval time.Duration, observation Observation) NodeIntervalResult {
	result := NodeIntervalResult{ActivePolicy: n.policy.ActiveVersion()}
	var commands []Command
	result.Decisions, commands = n.policy.Evaluate(observation)
	result.Commands = commands
	elapsed := time.Duration(0)
	for _, command := range commands {
		logicalStart := now + elapsed
		proposedEnd := logicalStart + time.Duration(command.DurationSecond)*time.Second
		if err := n.safety.Validate(observation, command, logicalStart, interval-elapsed); err != nil {
			result.SafetyRejections = append(result.SafetyRejections, SafetyRejection{
				RuleID: command.RuleID, LogicalStartOffset: logicalStart.String(),
				ProposedLogicalEnd: proposedEnd.String(), Reason: err.Error(),
			})
			continue
		}
		execution := n.pump.Execute(step, logicalStart, command)
		result.Executions = append(result.Executions, execution)
		n.safety.RecordDelivery(logicalStart, execution.ActualDurationSecond, execution.DeliveredWaterL)
		elapsed += time.Duration(execution.ActualDurationSecond) * time.Second
	}
	return result
}
