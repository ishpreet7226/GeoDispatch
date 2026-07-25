//go:build integration

package integration

import (
	"context"
	"io"
	"log/slog"
	"os"
	"strings"

	"github.com/yourorg/geodispatch/pkg/kafka"
)

func noopLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func testBrokers() []string {
	brokers := os.Getenv("KAFKA_TEST_BROKERS")
	if brokers == "" {
		brokers = "localhost:29092"
	}
	return strings.Split(brokers, ",")
}

func testPostgresURL() string {
	if url := os.Getenv("POSTGRES_TEST_URL"); url != "" {
		return url
	}
	return "postgres://geodispatch:geodispatch@localhost:5432/geodispatch?sslmode=disable"
}

// startConsumer runs a Consumer for topic/group in the background and
// returns a channel that closes once Run has returned (i.e. after ctx is
// cancelled and the consumer has been closed by the caller).
func startConsumer(t testingT, ctx context.Context, topic, groupID string, handle kafka.HandlerFunc) <-chan struct{} {
	t.Helper()
	consumer := kafka.NewConsumer(kafka.ConsumerConfig{
		Brokers: testBrokers(),
		Topic:   topic,
		GroupID: groupID,
	})
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := consumer.Run(ctx, handle); err != nil {
			t.Logf("consumer for topic %s stopped with error: %v", topic, err)
		}
	}()
	go func() {
		<-ctx.Done()
		_ = consumer.Close()
	}()
	return done
}

// testingT is the subset of *testing.T used by startConsumer, so it can be
// called from any test file without an import cycle on *testing.T itself.
type testingT interface {
	Helper()
	Logf(format string, args ...any)
}
