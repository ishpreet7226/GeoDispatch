package main

import (
	"context"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	pricing "github.com/yourorg/geodispatch/internal/pricing-service"
	"github.com/yourorg/geodispatch/pkg/config"
	"github.com/yourorg/geodispatch/pkg/health"
	"github.com/yourorg/geodispatch/pkg/kafka"
	"github.com/yourorg/geodispatch/pkg/logger"
	"github.com/yourorg/geodispatch/pkg/metrics"
	"github.com/yourorg/geodispatch/pkg/postgres"
	"github.com/yourorg/geodispatch/pkg/redisclient"
)

const (
	serviceName = "pricing-service"
	defaultPort = "8084"
)

func main() {
	cfg := config.Load(serviceName, defaultPort)
	log := logger.New(cfg.ServiceName, cfg.LogLevel)

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	// ── Redis ────────────────────────────────────────────────────────────────
	redisAddr := config.GetEnv("REDIS_ADDR", "localhost:6379")
	rdb, err := redisclient.NewClient(ctx, redisclient.Config{Addr: redisAddr})
	if err != nil {
		log.Error("connect redis", "error", err)
		os.Exit(1)
	}
	defer func() { _ = rdb.Close() }()
	redisRepo := pricing.NewRedisRepository(rdb)

	// ── PostgreSQL (optional — history writes are non-fatal) ─────────────────
	var pgRepo *pricing.PGRepository
	postgresURL := config.GetEnv("POSTGRES_URL", "")
	if postgresURL != "" {
		pool, err := postgres.NewPool(ctx, postgres.Config{URL: postgresURL})
		if err != nil {
			log.Warn("connect postgres failed — pricing_history writes disabled", "error", err)
		} else {
			defer pool.Close()
			pgRepo = pricing.NewPGRepository(pool)
		}
	}

	// ── Kafka ────────────────────────────────────────────────────────────────
	brokersRaw := config.GetEnv("KAFKA_BROKERS", "localhost:9092")
	brokers := strings.Split(brokersRaw, ",")

	// Producer for pricing.updated
	producer := kafka.NewProducer(kafka.ProducerConfig{
		Brokers: brokers,
		Topic:   "pricing.updated",
	})
	defer func() { _ = producer.Close() }()

	// ── Prometheus metrics ───────────────────────────────────────────────────
	m := pricing.NewMetrics()

	// ── Service ──────────────────────────────────────────────────────────────
	svc := pricing.NewService(redisRepo, pgRepo, producer, m, log)

	// ── Kafka consumers ──────────────────────────────────────────────────────
	rideConsumer := kafka.NewConsumer(kafka.ConsumerConfig{
		Brokers: brokers,
		Topic:   "ride.requested",
		GroupID: "pricing-service-cg",
	})
	defer func() { _ = rideConsumer.Close() }()

	driverConsumer := kafka.NewConsumer(kafka.ConsumerConfig{
		Brokers: brokers,
		Topic:   "driver.location_updated",
		GroupID: "pricing-service-cg",
	})
	defer func() { _ = driverConsumer.Close() }()

	go func() {
		if err := rideConsumer.Run(ctx, svc.ConsumeEnvelope); err != nil {
			log.Error("ride consumer error", "error", err)
		}
	}()
	go func() {
		if err := driverConsumer.Run(ctx, svc.ConsumeEnvelope); err != nil {
			log.Error("driver consumer error", "error", err)
		}
	}()

	// ── Background surge update cycle ────────────────────────────────────────
	go svc.RunUpdateCycle(ctx)

	// ── Health checks ────────────────────────────────────────────────────────
	checker := health.NewChecker()
	checker.AddCheck("redis", func(ctx context.Context) error {
		return rdb.Ping(ctx).Err()
	})

	// ── HTTP server ──────────────────────────────────────────────────────────
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", checker.LivenessHandler())
	mux.HandleFunc("/readyz", checker.ReadinessHandler())
	mux.Handle("/metrics", metrics.Handler())

	h := pricing.NewHandler(svc, m)
	h.Register(mux)

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		log.Info("starting pricing-service", "port", cfg.Port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Error("server error", "error", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	log.Info("shutting down pricing-service")
	shutCtx, shutCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutCancel()
	if err := srv.Shutdown(shutCtx); err != nil {
		log.Error("graceful shutdown failed", "error", err)
	}
}
