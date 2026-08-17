package scheduler

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/sigaziev/agents-chat-pos/internal/id"
)

type Command struct {
	Type           string
	Payload        []byte
	IdempotencyKey string
}
type Schedule struct {
	ID, WorkspaceID, TriggerType, Expression, Timezone string
	Command                                            Command
	Enabled                                            bool
	NextFireAt, LastFireAt                             time.Time
	RepeatInterval                                     time.Duration
}

type ScheduledRun struct {
	ActorID      string            `json:"actor_id"`
	Goal         string            `json:"goal"`
	Conversation map[string]string `json:"conversation,omitempty"`
}
type Handler func(context.Context, Schedule) error
type Scheduler struct {
	mu        sync.Mutex
	schedules map[string]Schedule
	handler   Handler
	now       func() time.Time
}

func New(handler Handler) *Scheduler {
	return &Scheduler{schedules: make(map[string]Schedule), handler: handler, now: time.Now}
}
func (s *Scheduler) After(workspaceID string, delay time.Duration, command Command) (Schedule, error) {
	if workspaceID == "" || delay < 0 || command.Type == "" {
		return Schedule{}, errors.New("invalid schedule")
	}
	schedule := Schedule{ID: id.New(), WorkspaceID: workspaceID, TriggerType: "absolute", Expression: delay.String(), Timezone: "UTC", Command: command, Enabled: true, NextFireAt: s.now().UTC().Add(delay)}
	s.mu.Lock()
	s.schedules[schedule.ID] = schedule
	s.mu.Unlock()
	return schedule, nil
}
func (s *Scheduler) Pause(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	schedule := s.schedules[id]
	schedule.Enabled = false
	s.schedules[id] = schedule
}
func (s *Scheduler) Resume(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	schedule := s.schedules[id]
	schedule.Enabled = true
	s.schedules[id] = schedule
}
func (s *Scheduler) Run(ctx context.Context, interval time.Duration) error {
	if interval <= 0 {
		interval = time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			s.tick(ctx)
		}
	}
}
func (s *Scheduler) tick(ctx context.Context) {
	now := s.now().UTC()
	var due []Schedule
	s.mu.Lock()
	for id, schedule := range s.schedules {
		if schedule.Enabled && !schedule.NextFireAt.After(now) {
			schedule.Enabled = false
			schedule.LastFireAt = now
			s.schedules[id] = schedule
			due = append(due, schedule)
		}
	}
	s.mu.Unlock()
	for _, schedule := range due {
		if s.handler != nil {
			_ = s.handler(ctx, schedule)
		}
	}
}
