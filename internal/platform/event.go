package platform

import "time"

type Event struct {
	ID               string            `json:"id"`
	WorkspaceID      string            `json:"workspace_id"`
	AggregateType    string            `json:"aggregate_type"`
	AggregateID      string            `json:"aggregate_id"`
	AggregateVersion uint64            `json:"aggregate_version"`
	Type             string            `json:"type"`
	SchemaVersion    uint32            `json:"schema_version"`
	OccurredAt       time.Time         `json:"occurred_at"`
	RecordedAt       time.Time         `json:"recorded_at"`
	ProducedByType   string            `json:"produced_by_type"`
	ProducedByID     string            `json:"produced_by_id"`
	CorrelationID    string            `json:"correlation_id,omitempty"`
	CausationID      string            `json:"causation_id,omitempty"`
	IdempotencyKey   string            `json:"idempotency_key,omitempty"`
	Payload          []byte            `json:"payload"`
	Attributes       map[string]string `json:"attributes,omitempty"`
}

type OutboxMessage struct {
	ID          string    `json:"id"`
	EventID     string    `json:"event_id"`
	Subject     string    `json:"subject"`
	Payload     []byte    `json:"payload"`
	CreatedAt   time.Time `json:"created_at"`
	PublishedAt time.Time `json:"published_at,omitempty"`
	Attempts    uint32    `json:"attempts"`
	LastError   string    `json:"last_error,omitempty"`
}

type Publisher interface {
	Publish(subject string, payload []byte) error
}
