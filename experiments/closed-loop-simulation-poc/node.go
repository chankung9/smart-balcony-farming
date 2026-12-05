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
	RuleID string `json:"rule_id"`
	Reason string `json:"reason"`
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
	for _, command := range commands {
		if err := n.safety.Validate(observation, command, now, interval); err != nil {
			result.SafetyRejections = append(result.SafetyRejections, SafetyRejection{RuleID: command.RuleID, Reason: err.Error()})
			continue
		}
		execution := n.pump.Execute(step, command)
		result.Executions = append(result.Executions, execution)
		n.safety.RecordDelivery(now, execution.ActualDurationSecond, execution.DeliveredWaterL)
	}
	return result
}
