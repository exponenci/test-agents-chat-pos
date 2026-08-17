// Package integrations contains provider-neutral, token-free reference
// implementations of external capability contracts. They let the complete
// runtime be exercised before OAuth/API credentials are supplied.
package integrations

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

type CalendarEvent struct{ ID, Title, Start, End, Timezone string }
type Draft struct{ ID, To, Subject, Body string }
type Order struct {
	ID, Instrument, Direction string
	Quantity                  int
	Price                     float64
	Status                    string
}

type Mock struct {
	mu     sync.RWMutex
	events map[string]CalendarEvent
	drafts map[string]Draft
	orders map[string]Order
	byKey  map[string]string
}

func NewMock() *Mock {
	return &Mock{events: map[string]CalendarEvent{}, drafts: map[string]Draft{}, orders: map[string]Order{}, byKey: map[string]string{}}
}

func (m *Mock) ListEvents() []CalendarEvent {
	m.mu.RLock()
	defer m.mu.RUnlock()
	result := make([]CalendarEvent, 0, len(m.events))
	for _, event := range m.events {
		result = append(result, event)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Start < result[j].Start })
	return result
}

func (m *Mock) CreateEvent(title, start, end, timezone, key string) (CalendarEvent, bool, error) {
	if title == "" || start == "" || end == "" || key == "" {
		return CalendarEvent{}, false, errors.New("title, start, end and idempotency key are required")
	}
	if _, err := time.Parse(time.RFC3339, start); err != nil {
		return CalendarEvent{}, false, fmt.Errorf("start: %w", err)
	}
	if _, err := time.Parse(time.RFC3339, end); err != nil {
		return CalendarEvent{}, false, fmt.Errorf("end: %w", err)
	}
	if timezone == "" {
		timezone = "Europe/Moscow"
	}
	if _, err := time.LoadLocation(timezone); err != nil {
		return CalendarEvent{}, false, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if id := m.byKey["calendar:"+key]; id != "" {
		return m.events[id], true, nil
	}
	id := fmt.Sprintf("event-%d", len(m.events)+1)
	event := CalendarEvent{ID: id, Title: title, Start: start, End: end, Timezone: timezone}
	m.events[id] = event
	m.byKey["calendar:"+key] = id
	return event, false, nil
}

func (m *Mock) SearchMail(query string) []map[string]string {
	sample := []map[string]string{{"id": "mail-1", "from": "clinic@example.test", "subject": "Appointment options", "snippet": "Tuesday 10:00 or Thursday 16:00"}, {"id": "mail-2", "from": "team@example.test", "subject": "Project milestone", "snippet": "The review is scheduled for Friday"}}
	if strings.TrimSpace(query) == "" {
		return sample
	}
	query = strings.ToLower(query)
	var result []map[string]string
	for _, message := range sample {
		if strings.Contains(strings.ToLower(message["subject"]+" "+message["snippet"]), query) {
			result = append(result, message)
		}
	}
	return result
}

func (m *Mock) CreateDraft(to, subject, body, key string) (Draft, bool, error) {
	if to == "" || subject == "" || body == "" || key == "" {
		return Draft{}, false, errors.New("to, subject, body and idempotency key are required")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if id := m.byKey["draft:"+key]; id != "" {
		return m.drafts[id], true, nil
	}
	id := fmt.Sprintf("draft-%d", len(m.drafts)+1)
	draft := Draft{ID: id, To: to, Subject: subject, Body: body}
	m.drafts[id] = draft
	m.byKey["draft:"+key] = id
	return draft, false, nil
}

func (m *Mock) Research(query string) []map[string]any {
	return []map[string]any{{"title": "Mock result A: " + query, "url": "https://example.test/a", "price_rub": 1290}, {"title": "Mock result B: " + query, "url": "https://example.test/b", "price_rub": 1590}}
}

func (m *Mock) Quotes(instruments []string) map[string]float64 {
	known := map[string]float64{"SBER": 312.45, "YDEX": 4210.0, "T": 3280.5, "IMOEX": 3225.1}
	result := map[string]float64{}
	for _, instrument := range instruments {
		symbol := strings.ToUpper(strings.TrimSpace(instrument))
		if price, ok := known[symbol]; ok {
			result[symbol] = price
		}
	}
	return result
}

func (m *Mock) PlaceSandboxOrder(instrument, direction string, quantity int, price float64, key string) (Order, bool, error) {
	if instrument == "" || (direction != "buy" && direction != "sell") || quantity <= 0 || price <= 0 || key == "" {
		return Order{}, false, errors.New("valid instrument, direction, quantity, price and idempotency key are required")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if id := m.byKey["order:"+key]; id != "" {
		return m.orders[id], true, nil
	}
	id := fmt.Sprintf("sandbox-order-%d", len(m.orders)+1)
	order := Order{ID: id, Instrument: strings.ToUpper(instrument), Direction: direction, Quantity: quantity, Price: price, Status: "filled-sandbox"}
	m.orders[id] = order
	m.byKey["order:"+key] = id
	return order, false, nil
}
