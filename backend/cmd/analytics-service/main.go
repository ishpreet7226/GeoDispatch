package main

import (
	"context"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	analytics "github.com/yourorg/geodispatch/internal/analytics-service"
	"github.com/yourorg/geodispatch/pkg/config"
	"github.com/yourorg/geodispatch/pkg/events"
	"github.com/yourorg/geodispatch/pkg/health"
	kafkautil "github.com/yourorg/geodispatch/pkg/kafka"
	"github.com/yourorg/geodispatch/pkg/logger"
	"github.com/yourorg/geodispatch/pkg/metrics"
	"github.com/yourorg/geodispatch/pkg/postgres"
)

const (
	serviceName   = "analytics-service"
	defaultPort   = "8087"
	consumerGroup = "analytics-service-cg"
)

func main() {
	cfg := config.Load(serviceName, defaultPort)
	log := logger.New(cfg.ServiceName, cfg.LogLevel)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	pool, err := postgres.NewPool(ctx, postgres.Config{
		URL:     config.GetEnv("POSTGRES_URL", "postgres://geodispatch:geodispatch@localhost:5432/geodispatch?sslmode=disable"),
		MinConn: int32(config.GetEnvInt("PG_POOL_MIN", 2)),
		MaxConn: int32(config.GetEnvInt("PG_POOL_MAX", 10)),
	})
	cancel()
	if err != nil {
		log.Error("failed to connect to postgres", "error", err)
		os.Exit(1)
	}
	defer pool.Close()

	brokers := strings.Split(config.GetEnv("KAFKA_BROKERS", "localhost:9092"), ",")

	repo := analytics.NewPostgresRepository(pool)
	service := analytics.NewService(repo, analytics.NewMetrics())
	handler := analytics.NewHandler(service)

	runCtx, runCancel := context.WithCancel(context.Background())
	defer runCancel()

	consumers := make([]*kafkautil.Consumer, 0, len(events.AllTopics))
	var wg sync.WaitGroup
	for _, topic := range events.AllTopics {
		consumer := kafkautil.NewConsumer(kafkautil.ConsumerConfig{
			Brokers: brokers,
			Topic:   topic,
			GroupID: consumerGroup,
		})
		consumers = append(consumers, consumer)

		wg.Add(1)
		go func(topic string, consumer *kafkautil.Consumer) {
			defer wg.Done()
			if err := consumer.Run(runCtx, service.HandleEnvelope); err != nil {
				log.Error("consumer stopped with error", "topic", topic, "error", err)
			}
		}(topic, consumer)
	}

	checker := health.NewChecker()
	checker.AddCheck("postgres", func(ctx context.Context) error {
		return pool.Ping(ctx)
	})

	mux := http.NewServeMux()
	handler.Register(mux)
	mux.HandleFunc("/healthz", checker.LivenessHandler())
	mux.HandleFunc("/readyz", checker.ReadinessHandler())
	mux.Handle("/metrics", metrics.Handler())

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		log.Info("starting server", "port", cfg.Port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Error("server error", "error", err)
			os.Exit(1)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	log.Info("shutting down")
	runCancel()
	for _, c := range consumers {
		_ = c.Close()
	}
	wg.Wait()

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Error("graceful shutdown failed", "error", err)
	}
}
