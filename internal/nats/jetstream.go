package nats

import (
	"context"
	"errors"
	"time"

	natsgo "github.com/nats-io/nats.go"
)

type JetStream struct {
	connection *natsgo.Conn
	js         natsgo.JetStreamContext
}

func Open(url string) (*JetStream, error) {
	if url == "" {
		return nil, errors.New("POS_NATS_URL is required")
	}
	connection, err := natsgo.Connect(url, natsgo.Name("pos-runtime"), natsgo.MaxReconnects(-1), natsgo.ReconnectWait(time.Second))
	if err != nil {
		return nil, err
	}
	js, err := connection.JetStream(natsgo.PublishAsyncMaxPending(256))
	if err != nil {
		connection.Close()
		return nil, err
	}
	return &JetStream{connection: connection, js: js}, nil
}
func (j *JetStream) Close()        { _ = j.connection.Drain(); j.connection.Close() }
func (j *JetStream) Healthy() bool { return j.connection.IsConnected() }
func (j *JetStream) EnsureStreams() error {
	streams := []*natsgo.StreamConfig{
		{Name: "POS_EVENTS", Subjects: []string{"pos.event.>"}, Storage: natsgo.FileStorage, Retention: natsgo.LimitsPolicy, Replicas: 1},
		{Name: "POS_JOBS", Subjects: []string{"pos.job.>"}, Storage: natsgo.FileStorage, Retention: natsgo.WorkQueuePolicy, Replicas: 1},
		{Name: "POS_DLQ", Subjects: []string{"pos.dlq.>"}, Storage: natsgo.FileStorage, Retention: natsgo.LimitsPolicy, Replicas: 1},
	}
	for _, config := range streams {
		if _, err := j.js.StreamInfo(config.Name); err == nil {
			continue
		}
		if _, err := j.js.AddStream(config); err != nil {
			return err
		}
	}
	return nil
}
func (j *JetStream) Publish(subject string, payload []byte) error {
	_, err := j.js.Publish(subject, payload)
	return err
}

type Handler func(context.Context, string, []byte) error
type ConsumerConfig struct {
	Stream, Subject, Durable string
	Batch                    int
	AckWait                  time.Duration
	MaxDeliver               int
}

func (j *JetStream) Consume(ctx context.Context, config ConsumerConfig, handler Handler) error {
	if config.Stream == "" || config.Subject == "" || config.Durable == "" {
		return errors.New("stream, subject and durable are required")
	}
	if config.Batch <= 0 {
		config.Batch = 16
	}
	if config.AckWait <= 0 {
		config.AckWait = 30 * time.Second
	}
	if config.MaxDeliver <= 0 {
		config.MaxDeliver = 10
	}
	subscription, err := j.js.PullSubscribe(config.Subject, config.Durable, natsgo.BindStream(config.Stream), natsgo.AckExplicit(), natsgo.AckWait(config.AckWait), natsgo.MaxDeliver(config.MaxDeliver))
	if err != nil {
		return err
	}
	defer subscription.Unsubscribe()
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		messages, err := subscription.Fetch(config.Batch, natsgo.MaxWait(time.Second))
		if errors.Is(err, natsgo.ErrTimeout) {
			continue
		}
		if err != nil {
			return err
		}
		for _, message := range messages {
			if err := handler(ctx, message.Subject, message.Data); err != nil {
				_ = message.NakWithDelay(time.Second)
				continue
			}
			if err := message.AckSync(); err != nil {
				return err
			}
		}
	}
}

type ConsumerMetrics struct{ NumPending, NumAckPending, NumRedelivered uint64 }

func (j *JetStream) Metrics(stream, consumer string) (ConsumerMetrics, error) {
	info, err := j.js.ConsumerInfo(stream, consumer)
	if err != nil {
		return ConsumerMetrics{}, err
	}
	return ConsumerMetrics{NumPending: info.NumPending, NumAckPending: uint64(info.NumAckPending), NumRedelivered: uint64(info.NumRedelivered)}, nil
}
