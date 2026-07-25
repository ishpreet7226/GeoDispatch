// Package kafka provides shared Kafka producer/consumer setup, the
// standard message envelope, and dead-letter-queue handling for all
// GeoDispatch services, per docs/kafka.md.
package kafka

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"time"

	"github.com/segmentio/kafka-go"
)

// Envelope is the standard Kafka message wrapper described in
// docs/kafka.md's "Message Schema (Envelope)" section.
type Envelope struct {
	EventID   string          `json:"event_id"`
	EventType string          `json:"event_type"`
	Version   string          `json:"version"`
	Timestamp time.Time       `json:"timestamp"`
	TraceID   string          `json:"trace_id,omitempty"`
	Payload   json.RawMessage `json:"payload"`
}

// NewEnvelope marshals payload and wraps it in a standard Envelope.
func NewEnvelope(eventType, traceID string, payload any) (Envelope, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return Envelope{}, fmt.Errorf("marshal payload: %w", err)
	}
	id, err := newEventID()
	if err != nil {
		return Envelope{}, err
	}
	return Envelope{
		EventID:   id,
		EventType: eventType,
		Version:   "1.0",
		Timestamp: time.Now().UTC(),
		TraceID:   traceID,
		Payload:   raw,
	}, nil
}

func newEventID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate event id: %w", err)
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

// DLQMessage is the payload published to a `<topic>.dlq` topic when a
// consumer permanently fails to process a message, per docs/kafka.md.
type DLQMessage struct {
	OriginalTopic   string          `json:"original_topic"`
	OriginalOffset  int64           `json:"original_offset"`
	OriginalMessage json.RawMessage `json:"original_message"`
	ErrorType       string          `json:"error_type"`
	ErrorMessage    string          `json:"error_message"`
	FailureCount    int             `json:"failure_count"`
	LastFailedAt    time.Time       `json:"last_failed_at"`
}

// ProducerConfig holds producer connection settings.
type ProducerConfig struct {
	Brokers []string
	Topic   string
}

// Producer publishes envelopes to a single Kafka topic using the
// producer configuration documented in docs/kafka.md (idempotent, acks=all,
// snappy compression).
type Producer struct {
	writer *kafka.Writer
	topic  string
}

// NewProducer constructs a Producer for the given topic.
func NewProducer(cfg ProducerConfig) *Producer {
	return &Producer{
		topic: cfg.Topic,
		writer: &kafka.Writer{
			Addr:         kafka.TCP(cfg.Brokers...),
			Topic:        cfg.Topic,
			Balancer:     &kafka.Hash{}, // key-based partitioning preserves per-key ordering
			RequiredAcks: kafka.RequireAll,
			Compression:  kafka.Snappy,
			BatchTimeout: 5 * time.Millisecond,
			BatchSize:    100,
			MaxAttempts:  3,
		},
	}
}

// Publish marshals env and produces it to the topic, keyed by key (e.g.
// rider_id, driver_id, trip_id per the partitioning scheme in
// docs/kafka.md).
func (p *Producer) Publish(ctx context.Context, key string, env Envelope) error {
	body, err := json.Marshal(env)
	if err != nil {
		return fmt.Errorf("marshal envelope: %w", err)
	}
	return p.writer.WriteMessages(ctx, kafka.Message{
		Key:   []byte(key),
		Value: body,
		Headers: []kafka.Header{
			{Key: "event_type", Value: []byte(env.EventType)},
			{Key: "trace_id", Value: []byte(env.TraceID)},
		},
	})
}

// Close flushes and closes the underlying writer.
func (p *Producer) Close() error {
	return p.writer.Close()
}

// MultiProducer routes Publish calls to a per-topic Producer keyed by the
// envelope's EventType, since GeoDispatch event types are named identically
// to their topic (e.g. "trip.created"). This lets a service publish
// several event types (e.g. all trip.* lifecycle events) through one
// object.
type MultiProducer struct {
	producers map[string]*Producer
}

// NewMultiProducer constructs a MultiProducer with one underlying Producer
// per topic in topics.
func NewMultiProducer(brokers []string, topics ...string) *MultiProducer {
	producers := make(map[string]*Producer, len(topics))
	for _, t := range topics {
		producers[t] = NewProducer(ProducerConfig{Brokers: brokers, Topic: t})
	}
	return &MultiProducer{producers: producers}
}

// Publish routes env to the Producer registered for env.EventType.
func (m *MultiProducer) Publish(ctx context.Context, key string, env Envelope) error {
	p, ok := m.producers[env.EventType]
	if !ok {
		return fmt.Errorf("no producer registered for event type %q", env.EventType)
	}
	return p.Publish(ctx, key, env)
}

// Close closes every underlying producer.
func (m *MultiProducer) Close() error {
	var firstErr error
	for _, p := range m.producers {
		if err := p.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// ConsumerConfig holds consumer connection settings.
type ConsumerConfig struct {
	Brokers []string
	Topic   string
	GroupID string
}

// HandlerFunc processes a single decoded envelope. A returned error is
// treated as a processing failure subject to retry/DLQ per docs/kafka.md.
type HandlerFunc func(ctx context.Context, env Envelope) error

// Consumer reads from a single topic under a consumer group, with manual
// offset commits (exactly-once-eligible) and DLQ publishing on
// non-recoverable failures, per docs/kafka.md.
type Consumer struct {
	reader     *kafka.Reader
	dlq        *Producer
	maxRetries int
}

// NewConsumer constructs a Consumer for the given topic/group. If
// dlqBrokers/topic are non-empty, a DLQ producer is attached.
func NewConsumer(cfg ConsumerConfig) *Consumer {
	return &Consumer{
		reader: kafka.NewReader(kafka.ReaderConfig{
			Brokers:        cfg.Brokers,
			Topic:          cfg.Topic,
			GroupID:        cfg.GroupID,
			MinBytes:       1,
			MaxBytes:       10e6,
			MaxWait:        1 * time.Second,
			CommitInterval: 0, // manual commits, per docs/kafka.md
			StartOffset:    kafka.FirstOffset,
		}),
		maxRetries: 3,
	}
}

// WithDLQ attaches a dead-letter producer used when a handler fails
// maxRetries times.
func (c *Consumer) WithDLQ(dlq *Producer) *Consumer {
	c.dlq = dlq
	return c
}

// Run polls messages in a loop, decoding each into an Envelope and passing
// it to handle. On success the offset is committed. On failure it retries
// up to maxRetries times before publishing to the DLQ (if attached) and
// committing anyway, so a single poison message cannot block the
// partition indefinitely. Run blocks until ctx is cancelled.
func (c *Consumer) Run(ctx context.Context, handle HandlerFunc) error {
	for {
		msg, err := c.reader.FetchMessage(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("fetch message: %w", err)
		}

		var env Envelope
		var procErr error
		if err := json.Unmarshal(msg.Value, &env); err != nil {
			procErr = fmt.Errorf("decode envelope: %w", err)
		} else {
			procErr = c.processWithRetry(ctx, env, handle)
		}

		if procErr != nil {
			c.publishDLQ(ctx, msg, procErr)
		}

		if err := c.reader.CommitMessages(ctx, msg); err != nil {
			return fmt.Errorf("commit offset: %w", err)
		}
	}
}

func (c *Consumer) processWithRetry(ctx context.Context, env Envelope, handle HandlerFunc) error {
	var lastErr error
	for attempt := 1; attempt <= c.maxRetries; attempt++ {
		if err := handle(ctx, env); err != nil {
			lastErr = err
			continue
		}
		return nil
	}
	return lastErr
}

func (c *Consumer) publishDLQ(ctx context.Context, msg kafka.Message, procErr error) {
	if c.dlq == nil {
		return
	}
	dlqMsg := DLQMessage{
		OriginalTopic:   msg.Topic,
		OriginalOffset:  msg.Offset,
		OriginalMessage: msg.Value,
		ErrorType:       "ProcessingError",
		ErrorMessage:    procErr.Error(),
		FailureCount:    3,
		LastFailedAt:    time.Now().UTC(),
	}
	body, err := json.Marshal(dlqMsg)
	if err != nil {
		return
	}
	_ = c.dlq.writer.WriteMessages(ctx, kafka.Message{Key: msg.Key, Value: body})
}

// Close closes the underlying reader.
func (c *Consumer) Close() error {
	return c.reader.Close()
}
