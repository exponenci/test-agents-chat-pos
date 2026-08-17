package policy

import "testing"

func TestEngine_DenyOverridesAllow(t *testing.T) {
	engine := New(
		Rule{ID: "allow", ActorPattern: "*", CapabilityPattern: "broker.*", ActionPattern: "*", Effect: Allow, MaxRiskLevel: 4},
		Rule{ID: "deny", ActorPattern: "intern", CapabilityPattern: "broker.order.place", ActionPattern: "*", Effect: Deny, MaxRiskLevel: 4},
	)
	decision := engine.Evaluate(Facts{ActorID: "intern", Capability: "broker.order.place", Action: "trade", RiskLevel: 4})
	if decision.Effect != Deny {
		t.Fatalf("got %v, want deny", decision.Effect)
	}
}

func TestEngine_FailsClosed(t *testing.T) {
	if decision := New().Evaluate(Facts{}); decision.Effect != Deny {
		t.Fatalf("got %v, want deny", decision.Effect)
	}
}
