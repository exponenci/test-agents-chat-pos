package planner

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/sigaziev/agents-chat-pos/internal/id"
	"github.com/sigaziev/agents-chat-pos/internal/workflow"
)

// Planner is deliberately replaceable. Rules provide a deterministic local
// baseline until the user configures an LLM-backed planner.
type Planner struct {
	DefaultActor    string
	AvailableActors []string
	Timezone        string
	Now             func() time.Time
}

func (p Planner) CreatePlan(goal string) workflow.Plan {
	actor := p.DefaultActor
	if actor == "" {
		actor = "generalist"
	}
	lower := strings.ToLower(goal)
	if isJournal(lower) {
		stepID := id.New()
		input, _ := json.Marshal(map[string]any{"text": goal})
		return workflow.Plan{Version: 1, Steps: []workflow.PlannedStep{{ID: stepID, Name: "write_journal_entry", Type: "journal.entry.write", ActorID: actor, RequiredCapability: "journal.entry.write", Input: input, RiskLevel: 1}}}
	}
	if isTask(lower) {
		stepID := id.New()
		input, _ := json.Marshal(map[string]any{"text": goal})
		return workflow.Plan{Version: 1, Steps: []workflow.PlannedStep{{ID: stepID, Name: "create_task", Type: "task.create", ActorID: actor, RequiredCapability: "task.create", Input: input, RiskLevel: 1}}}
	}
	if strings.Contains(lower, "вечерняя сверка рутины") {
		stepID := id.New()
		return workflow.Plan{Version: 1, Steps: []workflow.PlannedStep{{ID: stepID, Name: "reconcile_routine", Type: "routine.reconcile", ActorID: actor, RequiredCapability: "routine.reconcile", RiskLevel: 1}}}
	}
	if isRoutineLog(lower) {
		logStep, followUp := id.New(), id.New()
		logInput, _ := json.Marshal(map[string]any{"text": goal})
		followUpInput, _ := json.Marshal(map[string]any{"goal": "Вечерняя сверка рутины", "actor_id": actor, "first_at": p.eveningAt().Format(time.RFC3339), "timezone": p.timezone()})
		return workflow.Plan{Version: 1, Steps: []workflow.PlannedStep{
			{ID: logStep, Name: "record_routine_log", Type: "routine.log", ActorID: actor, RequiredCapability: "routine.log", Input: logInput, RiskLevel: 1},
			{ID: followUp, Name: "schedule_evening_reconciliation", Type: "schedule.create_once", DependencyIDs: []string{logStep}, ActorID: actor, RequiredCapability: "schedule.create_once", Input: followUpInput, RiskLevel: 2},
		}}
	}
	if isDoctorBooking(lower) {
		return p.doctorPlan(goal, actor)
	}
	if strings.Contains(lower, "календар") || strings.Contains(lower, "calendar") || strings.Contains(lower, "расписан") {
		stepID := id.New()
		input, _ := json.Marshal(map[string]any{"query": goal})
		return workflow.Plan{Version: 1, Steps: []workflow.PlannedStep{{ID: stepID, Name: "list_calendar", Type: "calendar.events.list", ActorID: actor, RequiredCapability: "calendar.events.list", Input: input, RiskLevel: 0}}}
	}
	if strings.Contains(lower, "почт") || strings.Contains(lower, "email") || strings.Contains(lower, "gmail") || strings.Contains(lower, "письм") {
		stepID := id.New()
		input, _ := json.Marshal(map[string]any{"query": goal})
		return workflow.Plan{Version: 1, Steps: []workflow.PlannedStep{{ID: stepID, Name: "search_mail", Type: "gmail.search", ActorID: actor, RequiredCapability: "gmail.search", Input: input, RiskLevel: 0}}}
	}
	if isShopping(lower) {
		return p.shoppingPlan(goal, actor)
	}
	if isTrading(lower) {
		return p.tradingPlan(goal, actor)
	}
	if (strings.Contains(lower, "кажд") || strings.Contains(lower, "every ") || strings.Contains(lower, "daily")) && (strings.Contains(lower, "утр") || strings.Contains(lower, "morning")) {
		stepID := id.New()
		input, _ := json.Marshal(map[string]any{"goal": goal, "actor_id": actor, "interval": "24h", "timezone": p.timezone()})
		return workflow.Plan{Version: 1, Steps: []workflow.PlannedStep{{ID: stepID, Name: "schedule_recurring_run", Type: "schedule.create", ActorID: actor, RequiredCapability: "schedule.create", Input: input, RiskLevel: 2}}}
	}
	if actor == "generalist" && requestsTeam(lower) {
		if plan := p.teamPlan(goal); len(plan.Steps) > 0 {
			return plan
		}
	}
	if strings.Contains(lower, "утрен") || strings.Contains(lower, "morning routine") {
		load, checklist, deliver := id.New(), id.New(), id.New()
		return workflow.Plan{Version: 1, Steps: []workflow.PlannedStep{
			{ID: load, Name: "load_today_context", Type: "context.load", ActorID: actor, RequiredCapability: "workspace.context.read", RiskLevel: 0},
			{ID: checklist, Name: "generate_checklist", Type: "routine.checklist.generate", DependencyIDs: []string{load}, ActorID: actor, RequiredCapability: "routine.checklist.generate", RiskLevel: 1},
			{ID: deliver, Name: "deliver_checklist", Type: "message.send", DependencyIDs: []string{checklist}, ActorID: actor, RequiredCapability: "message.send", RiskLevel: 2},
		}}
	}
	if strings.Contains(lower, "рын") || strings.Contains(lower, "market") || strings.Contains(lower, "mvp") {
		research, requirements, architecture, backend, test, deploy := id.New(), id.New(), id.New(), id.New(), id.New(), id.New()
		return workflow.Plan{Version: 1, Steps: []workflow.PlannedStep{
			{ID: research, Name: "market_research", Type: "research", ActorID: actor, RequiredCapability: "research.search", RiskLevel: 0},
			{ID: requirements, Name: "requirements", Type: "document.requirements", DependencyIDs: []string{research}, ActorID: actor, RequiredCapability: "document.write", RiskLevel: 1},
			{ID: architecture, Name: "architecture", Type: "document.architecture", DependencyIDs: []string{requirements}, ActorID: actor, RequiredCapability: "document.write", RiskLevel: 1},
			{ID: backend, Name: "implementation", Type: "code.implement", DependencyIDs: []string{architecture}, ActorID: actor, RequiredCapability: "code.write", RiskLevel: 2, Timeout: 30 * time.Minute},
			{ID: test, Name: "test", Type: "code.test", DependencyIDs: []string{backend}, ActorID: actor, RequiredCapability: "code.test", RiskLevel: 2},
			{ID: deploy, Name: "deploy", Type: "production.deploy", DependencyIDs: []string{test}, ActorID: actor, RequiredCapability: "production.deploy", RiskLevel: 4, Pivot: true},
		}}
	}
	stepID := id.New()
	input, _ := json.Marshal(map[string]string{"goal": goal})
	return workflow.Plan{Version: 1, Steps: []workflow.PlannedStep{{
		ID: stepID, Name: "fulfill_goal", Type: "goal.fulfill", ActorID: actor,
		RequiredCapability: "assistant.respond", Input: input, RiskLevel: 1,
	}}}
}

func isJournal(goal string) bool {
	return strings.Contains(goal, "дневник") || strings.Contains(goal, "запиши мои мысли") || strings.Contains(goal, "journal")
}
func isTask(goal string) bool {
	return strings.Contains(goal, "создай задачу") || strings.Contains(goal, "добавь задачу") || strings.Contains(goal, "todo")
}
func isRoutineLog(goal string) bool {
	return strings.Contains(goal, "выпил") || strings.Contains(goal, "позавтрак") || strings.Contains(goal, "зарядк") || strings.Contains(goal, "routine log")
}
func isDoctorBooking(goal string) bool {
	return strings.Contains(goal, "врач") || strings.Contains(goal, "doctor") || strings.Contains(goal, "clinic")
}
func isShopping(goal string) bool {
	return strings.Contains(goal, "закаж") || strings.Contains(goal, "продукт") || strings.Contains(goal, "подар") || strings.Contains(goal, "корзин") || strings.Contains(goal, "shopping")
}
func isTrading(goal string) bool {
	return strings.Contains(goal, "акци") || strings.Contains(goal, "котиров") || strings.Contains(goal, "broker") || strings.Contains(goal, "trade") || strings.Contains(goal, "тинькофф") || strings.Contains(goal, "tbank")
}

func (p Planner) doctorPlan(goal, actor string) workflow.Plan {
	research, book, calendar := id.New(), id.New(), id.New()
	researchInput, _ := json.Marshal(map[string]any{"query": goal})
	bookInput, _ := json.Marshal(map[string]any{"request": goal, "option": "mock-clinic-option-1"})
	start, end := p.defaultAppointment()
	calendarInput, _ := json.Marshal(map[string]any{"title": "Приём врача", "start": start.Format(time.RFC3339), "end": end.Format(time.RFC3339), "timezone": p.timezone()})
	return workflow.Plan{Version: 1, Steps: []workflow.PlannedStep{
		{ID: research, Name: "research_clinics", Type: "browser.research", ActorID: actor, RequiredCapability: "browser.research", Input: researchInput, RiskLevel: 0},
		{ID: book, Name: "book_appointment", Type: "booking.create", DependencyIDs: []string{research}, ActorID: actor, RequiredCapability: "booking.create", Input: bookInput, RiskLevel: 3, Pivot: true},
		{ID: calendar, Name: "add_appointment_to_calendar", Type: "calendar.event.create", DependencyIDs: []string{book}, ActorID: actor, RequiredCapability: "calendar.event.create", Input: calendarInput, RiskLevel: 2},
	}}
}

func (p Planner) shoppingPlan(goal, actor string) workflow.Plan {
	research, cart := id.New(), id.New()
	input, _ := json.Marshal(map[string]any{"query": goal, "quantity": 1})
	return workflow.Plan{Version: 1, Steps: []workflow.PlannedStep{
		{ID: research, Name: "research_products", Type: "browser.research", ActorID: actor, RequiredCapability: "browser.research", Input: input, RiskLevel: 0},
		{ID: cart, Name: "build_cart", Type: "shopping.cart.build", DependencyIDs: []string{research}, ActorID: actor, RequiredCapability: "shopping.cart.build", Input: input, RiskLevel: 2},
	}}
}

func (p Planner) tradingPlan(goal, actor string) workflow.Plan {
	quotes, portfolio := id.New(), id.New()
	input, _ := json.Marshal(map[string]any{"instruments": []string{"SBER", "YDEX", "T"}})
	plan := workflow.Plan{Version: 1, Steps: []workflow.PlannedStep{
		{ID: quotes, Name: "read_quotes", Type: "market.quotes.read", ActorID: actor, RequiredCapability: "market.quotes.read", Input: input, RiskLevel: 0},
		{ID: portfolio, Name: "read_sandbox_portfolio", Type: "broker.portfolio.read", ActorID: actor, RequiredCapability: "broker.portfolio.read", RiskLevel: 0},
	}}
	lower := strings.ToLower(goal)
	if strings.Contains(lower, "куп") || strings.Contains(lower, "прод") || strings.Contains(lower, "trade") || strings.Contains(lower, "торг") {
		order := id.New()
		orderInput, _ := json.Marshal(map[string]any{"instrument": "SBER", "direction": "buy", "quantity": 1, "price": 312.45, "sandbox": true, "user_goal": goal})
		plan.Steps = append(plan.Steps, workflow.PlannedStep{ID: order, Name: "place_sandbox_order", Type: "broker.order.place", DependencyIDs: []string{quotes, portfolio}, ActorID: actor, RequiredCapability: "broker.order.place", Input: orderInput, RiskLevel: 4, Pivot: true})
	}
	return plan
}

func (p Planner) timezone() string {
	if p.Timezone != "" {
		return p.Timezone
	}
	return "Europe/Moscow"
}
func (p Planner) defaultAppointment() (time.Time, time.Time) {
	now := time.Now
	if p.Now != nil {
		now = p.Now
	}
	location, err := time.LoadLocation(p.timezone())
	if err != nil {
		location = time.FixedZone("UTC+3", 3*60*60)
	}
	local := now().In(location).AddDate(0, 0, 1)
	start := time.Date(local.Year(), local.Month(), local.Day(), 10, 0, 0, 0, location)
	return start, start.Add(time.Hour)
}

func (p Planner) eveningAt() time.Time {
	now := time.Now
	if p.Now != nil {
		now = p.Now
	}
	location, err := time.LoadLocation(p.timezone())
	if err != nil {
		location = time.FixedZone("UTC+3", 3*60*60)
	}
	local := now().In(location)
	evening := time.Date(local.Year(), local.Month(), local.Day(), 20, 0, 0, 0, location)
	if !evening.After(local) {
		evening = evening.AddDate(0, 0, 1)
	}
	return evening
}

func requestsTeam(goal string) bool {
	for _, marker := range []string{"opinions", "opinion", "team", "different views", "мнен", "команд", "разные точки зрения", "поспор"} {
		if strings.Contains(goal, marker) {
			return true
		}
	}
	return false
}

func (p Planner) teamPlan(goal string) workflow.Plan {
	available := make(map[string]bool, len(p.AvailableActors))
	for _, actorID := range p.AvailableActors {
		available[actorID] = true
	}
	var specialists []string
	for _, actorID := range []string{"finance-advisor", "routine-coach", "therapist", "developer"} {
		if available[actorID] {
			specialists = append(specialists, actorID)
		}
	}
	if len(specialists) == 0 {
		return workflow.Plan{}
	}
	plan := workflow.Plan{Version: 1}
	var dependencies []string
	for _, specialist := range specialists {
		stepID := id.New()
		input, _ := json.Marshal(map[string]string{"objective": goal, "task": "Provide an independent specialist opinion", "actor_id": specialist})
		plan.Steps = append(plan.Steps, workflow.PlannedStep{ID: stepID, Name: "opinion_" + specialist, Type: "delegate.opinion", ActorID: specialist, RequiredCapability: "assistant.respond", Input: input, RiskLevel: 1})
		dependencies = append(dependencies, stepID)
	}
	synthesisID := id.New()
	input, _ := json.Marshal(map[string]string{"objective": goal, "task": "Synthesize specialist opinions, preserve disagreements, and recommend next actions"})
	plan.Steps = append(plan.Steps, workflow.PlannedStep{ID: synthesisID, Name: "synthesize_opinions", Type: "delegate.synthesize", DependencyIDs: dependencies, ActorID: "generalist", RequiredCapability: "assistant.respond", Input: input, RiskLevel: 1})
	return plan
}
