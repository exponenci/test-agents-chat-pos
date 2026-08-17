package outbox

import (
	"context"
	"time"

	"github.com/sigaziev/agents-chat-pos/internal/eventstore"
	"github.com/sigaziev/agents-chat-pos/internal/platform"
)

type Publisher struct {
	Store     *eventstore.Store
	Transport platform.Publisher
	BatchSize int
}

func (p Publisher) Run(ctx context.Context, interval time.Duration) error {
	if interval <= 0 {
		interval = 100 * time.Millisecond
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			p.Flush()
		}
	}
}
func (p Publisher) Flush() {
	limit := p.BatchSize
	if limit <= 0 {
		limit = 100
	}
	for _, message := range p.Store.ClaimOutbox(limit) {
		if err := p.Transport.Publish(message.Subject, message.Payload); err != nil {
			p.Store.MarkPublishFailed(message.ID, err.Error())
			continue
		}
		p.Store.MarkPublished(message.ID)
	}
}
