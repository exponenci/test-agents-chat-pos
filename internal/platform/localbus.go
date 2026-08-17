package platform

import "sync"

type Handler func(subject string, payload []byte) error
type LocalBus struct {
	mu       sync.RWMutex
	handlers []Handler
}

func (b *LocalBus) Subscribe(handler Handler) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.handlers = append(b.handlers, handler)
}
func (b *LocalBus) Publish(subject string, payload []byte) error {
	b.mu.RLock()
	handlers := append([]Handler(nil), b.handlers...)
	b.mu.RUnlock()
	for _, handler := range handlers {
		if err := handler(subject, append([]byte(nil), payload...)); err != nil {
			return err
		}
	}
	return nil
}
