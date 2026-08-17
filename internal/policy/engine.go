package policy

import (
	"path"
	"sort"
)

type Effect uint8

const (
	Allow Effect = iota + 1
	Deny
	RequireApproval
)

type Rule struct {
	ID                string
	ActorPattern      string
	CapabilityPattern string
	ActionPattern     string
	Effect            Effect
	MaxRiskLevel      uint8
}

type Facts struct {
	ActorID    string
	Capability string
	Action     string
	RiskLevel  uint8
}

type Decision struct {
	Effect        Effect
	MatchedRuleID string
}

type Engine struct{ rules []Rule }

func New(rules ...Rule) *Engine {
	copyRules := append([]Rule(nil), rules...)
	sort.Slice(copyRules, func(i, j int) bool { return copyRules[i].ID < copyRules[j].ID })
	return &Engine{rules: copyRules}
}

func matches(pattern, value string) bool {
	if pattern == "" || pattern == "*" {
		return true
	}
	ok, err := path.Match(pattern, value)
	return err == nil && ok
}

// Evaluate is deterministic. Deny wins globally, approval wins over allow,
// and absence of an allow is fail-closed.
func (e *Engine) Evaluate(f Facts) Decision {
	decision := Decision{Effect: Deny}
	for _, rule := range e.rules {
		if !matches(rule.ActorPattern, f.ActorID) || !matches(rule.CapabilityPattern, f.Capability) ||
			!matches(rule.ActionPattern, f.Action) || f.RiskLevel > rule.MaxRiskLevel {
			continue
		}
		if rule.Effect == Deny {
			return Decision{Effect: Deny, MatchedRuleID: rule.ID}
		}
		if rule.Effect == RequireApproval {
			decision = Decision{Effect: RequireApproval, MatchedRuleID: rule.ID}
			continue
		}
		if decision.Effect == Deny {
			decision = Decision{Effect: Allow, MatchedRuleID: rule.ID}
		}
	}
	return decision
}
