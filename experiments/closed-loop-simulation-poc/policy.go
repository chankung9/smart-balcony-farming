package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"strings"
)

type Policy struct {
	PolicyID   string             `json:"policy_id"`
	Version    string             `json:"version"`
	Parameters map[string]float64 `json:"parameters"`
	Rules      []PolicyRule       `json:"rules"`
}

type PolicyRule struct {
	ID        string          `json:"id"`
	Condition PolicyCondition `json:"condition"`
	Actions   []PolicyAction  `json:"actions"`
}

type PolicyCondition struct {
	Metric    string `json:"metric"`
	Operator  string `json:"operator"`
	Parameter string `json:"parameter"`
}

type PolicyAction struct {
	Actuator          string `json:"actuator"`
	DurationParameter string `json:"duration_parameter"`
}

type Decision struct {
	RuleID  string `json:"rule_id"`
	Outcome string `json:"outcome"`
	Reason  string `json:"reason,omitempty"`
}

type Command struct {
	RuleID         string `json:"rule_id"`
	Actuator       string `json:"actuator"`
	DurationSecond int    `json:"requested_duration_seconds"`
}

type PolicyEngine struct {
	active *Policy
}

func NewPolicyEngine(policyData []byte) (*PolicyEngine, error) {
	engine := &PolicyEngine{}
	if err := engine.Activate(policyData); err != nil {
		return nil, err
	}
	return engine, nil
}

func (e *PolicyEngine) Activate(policyData []byte) error {
	policy, err := decodePolicy(policyData)
	if err != nil {
		return err
	}
	e.active = &policy
	return nil
}

func (e *PolicyEngine) ActiveVersion() string {
	if e == nil || e.active == nil {
		return ""
	}
	return e.active.Version
}

func (e *PolicyEngine) Evaluate(observation Observation) ([]Decision, []Command) {
	if e == nil || e.active == nil {
		return nil, nil
	}
	decisions := make([]Decision, 0, len(e.active.Rules))
	commands := make([]Command, 0)
	for _, rule := range e.active.Rules {
		if observation.Metric != rule.Condition.Metric || observation.QualityStatus == "unsupported" {
			decisions = append(decisions, Decision{
				RuleID: rule.ID, Outcome: "rejected", Reason: "required metric is unsupported",
			})
			continue
		}
		if observation.QualityStatus != "valid" || observation.Value == nil {
			outcome := "skipped"
			reason := "required observation is " + observation.QualityStatus
			if observation.QualityStatus == "valid" {
				reason = "required observation has no value"
			}
			decisions = append(decisions, Decision{RuleID: rule.ID, Outcome: outcome, Reason: reason})
			continue
		}
		threshold := e.active.Parameters[rule.Condition.Parameter]
		if !compare(*observation.Value, rule.Condition.Operator, threshold) {
			decisions = append(decisions, Decision{RuleID: rule.ID, Outcome: "not_triggered"})
			continue
		}
		decisions = append(decisions, Decision{RuleID: rule.ID, Outcome: "triggered"})
		for _, action := range rule.Actions {
			seconds := int(e.active.Parameters[action.DurationParameter])
			commands = append(commands, Command{
				RuleID: rule.ID, Actuator: action.Actuator, DurationSecond: seconds,
			})
		}
	}
	return decisions, commands
}

func decodePolicy(data []byte) (Policy, error) {
	policy := Policy{}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&policy); err != nil {
		return policy, fmt.Errorf("decode policy: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return policy, fmt.Errorf("policy must contain one JSON document")
	}
	if err := policy.Validate(); err != nil {
		return policy, err
	}
	return policy, nil
}

func (p Policy) Validate() error {
	if strings.TrimSpace(p.PolicyID) == "" || strings.TrimSpace(p.Version) == "" {
		return fmt.Errorf("policy_id and version are required")
	}
	if len(p.Parameters) == 0 || len(p.Rules) == 0 {
		return fmt.Errorf("policy requires parameters and rules")
	}
	for name, value := range p.Parameters {
		if strings.TrimSpace(name) == "" || math.IsNaN(value) || math.IsInf(value, 0) {
			return fmt.Errorf("policy parameter names and values must be valid and finite")
		}
	}
	ruleIDs := map[string]bool{}
	for _, rule := range p.Rules {
		if strings.TrimSpace(rule.ID) == "" || ruleIDs[rule.ID] {
			return fmt.Errorf("policy rule IDs must be nonempty and unique")
		}
		ruleIDs[rule.ID] = true
		condition := rule.Condition
		if condition.Metric != "soil_water_content" {
			return fmt.Errorf("unsupported policy metric %q", condition.Metric)
		}
		switch condition.Operator {
		case "<", "<=", "==", "!=", ">=", ">":
		default:
			return fmt.Errorf("unsupported comparison operator %q", condition.Operator)
		}
		threshold, ok := p.Parameters[condition.Parameter]
		if !ok || threshold < 0 || threshold > 1 {
			return fmt.Errorf("condition parameter %q must be in [0,1]", condition.Parameter)
		}
		if len(rule.Actions) == 0 {
			return fmt.Errorf("rule %q must contain ordered actions", rule.ID)
		}
		for _, action := range rule.Actions {
			if action.Actuator != "water_pump" {
				return fmt.Errorf("unsupported actuator %q", action.Actuator)
			}
			duration, ok := p.Parameters[action.DurationParameter]
			if !ok || duration <= 0 || duration > 86400 || math.Trunc(duration) != duration {
				return fmt.Errorf("action duration parameter %q must be a positive whole number of seconds no greater than one day", action.DurationParameter)
			}
		}
	}
	return nil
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
