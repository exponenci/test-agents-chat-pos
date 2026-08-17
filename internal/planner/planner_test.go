package planner

import (
	"testing"
	"time"
)

func TestPlanner_TeamRequestDelegatesAndSynthesizes(t *testing.T) {
	plan := Planner{DefaultActor: "generalist", AvailableActors: []string{"generalist", "finance-advisor", "developer"}}.CreatePlan("Give me different opinions from the team")
	if len(plan.Steps) != 3 {
		t.Fatalf("steps=%d, want two opinions and synthesis", len(plan.Steps))
	}
	if plan.Steps[0].ActorID != "finance-advisor" || plan.Steps[1].ActorID != "developer" || plan.Steps[2].ActorID != "generalist" {
		t.Fatalf("actors=%q,%q,%q", plan.Steps[0].ActorID, plan.Steps[1].ActorID, plan.Steps[2].ActorID)
	}
	if len(plan.Steps[2].DependencyIDs) != 2 {
		t.Fatalf("synthesis dependencies=%v", plan.Steps[2].DependencyIDs)
	}
}

func TestPlanner_DoctorBookingRequiresProviderAndCalendar(t *testing.T) {
	plan := Planner{DefaultActor: "generalist", Timezone: "Europe/Moscow", Now: func() time.Time { return time.Date(2026, 8, 17, 9, 0, 0, 0, time.UTC) }}.CreatePlan("Запиши меня к врачу")
	if len(plan.Steps) != 3 {
		t.Fatalf("steps=%d", len(plan.Steps))
	}
	if plan.Steps[0].RequiredCapability != "browser.research" || plan.Steps[1].RequiredCapability != "booking.create" || plan.Steps[2].RequiredCapability != "calendar.event.create" {
		t.Fatalf("plan=%+v", plan.Steps)
	}
	if plan.Steps[1].RiskLevel != 3 || !plan.Steps[1].Pivot {
		t.Fatalf("booking=%+v", plan.Steps[1])
	}
}

func TestPlanner_TradingUsesSandboxApprovalBoundary(t *testing.T) {
	plan := Planner{DefaultActor: "finance-advisor"}.CreatePlan("Следи за котировками акций и торгуй")
	if len(plan.Steps) != 3 || plan.Steps[2].RequiredCapability != "broker.order.place" || plan.Steps[2].RiskLevel != 4 {
		t.Fatalf("plan=%+v", plan.Steps)
	}
}

func TestPlanner_RoutineLogSchedulesMoscowEveningReconciliation(t *testing.T) {
	plan := Planner{DefaultActor: "routine-coach", Timezone: "Europe/Moscow", Now: func() time.Time { return time.Date(2026, 8, 17, 9, 0, 0, 0, time.UTC) }}.CreatePlan("лекарства выпил, позавтракал, зарядку не сделал")
	if len(plan.Steps) != 2 || plan.Steps[1].RequiredCapability != "schedule.create_once" || len(plan.Steps[1].DependencyIDs) != 1 {
		t.Fatalf("plan=%+v", plan.Steps)
	}
}
