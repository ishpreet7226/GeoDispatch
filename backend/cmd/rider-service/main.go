package main

import (
	"context"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	rider "github.com/yourorg/geodispatch/internal/rider-service"
	"github.com/yourorg/geodispatch/pkg/auth"
	"github.com/yourorg/geodispatch/pkg/config"
	"github.com/yourorg/geodispatch/pkg/events"
	"github.com/yourorg/geodispatch/pkg/health"
	kafkautil "github.com/yourorg/geodispatch/pkg/kafka"
	"github.com/yourorg/geodispatch/pkg/logger"
	"github.com/yourorg/geodispatch/pkg/metrics"
	"github.com/yourorg/geodispatch/pkg/postgres"
)

const (
	serviceName = "rider-service"
	defaultPort = "8082"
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

	tokenManager := auth.NewManager(
		config.GetEnv("JWT_SECRET", "change-me-in-production"),
		time.Duration(config.GetEnvInt("JWT_EXPIRY_HOURS", 24))*time.Hour,
	)

	matchingServiceURL := config.GetEnv("MATCHING_SERVICE_URL", "http://localhost:8083")
	matchingClient := rider.NewHTTPMatchingClient(matchingServiceURL, 30*time.Second)

	brokers := strings.Split(config.GetEnv("KAFKA_BROKERS", "localhost:9092"), ",")
	producer := kafkautil.NewMultiProducer(brokers, events.TopicRideRequested, events.TopicRideUnmatched)
	defer func() {
		if err := producer.Close(); err != nil {
			log.Error("failed to close kafka producer", "error", err)
		}
	}()

	repo := rider.NewPostgresRepository(pool)
	rideRepo := rider.NewPostgresRideRequestRepository(pool)
	service := rider.NewService(repo, tokenManager).WithRides(rideRepo, matchingClient).WithEvents(producer, log)
	handler := rider.NewHandler(service)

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
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Error("graceful shutdown failed", "error", err)
	}
}
