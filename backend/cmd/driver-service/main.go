package main

import (
	"context"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	driver "github.com/yourorg/geodispatch/internal/driver-service"
	"github.com/yourorg/geodispatch/pkg/auth"
	"github.com/yourorg/geodispatch/pkg/config"
	"github.com/yourorg/geodispatch/pkg/events"
	"github.com/yourorg/geodispatch/pkg/health"
	kafkautil "github.com/yourorg/geodispatch/pkg/kafka"
	"github.com/yourorg/geodispatch/pkg/logger"
	"github.com/yourorg/geodispatch/pkg/metrics"
	"github.com/yourorg/geodispatch/pkg/postgres"
	"github.com/yourorg/geodispatch/pkg/redisclient"
)

const (
	serviceName = "driver-service"
	defaultPort = "8081"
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

	redisCtx, redisCancel := context.WithTimeout(context.Background(), 10*time.Second)
	redisClient, err := redisclient.NewClient(redisCtx, redisclient.Config{
		Addr: config.GetEnv("REDIS_ADDR", "localhost:6379"),
	})
	redisCancel()
	if err != nil {
		log.Error("failed to connect to redis", "error", err)
		os.Exit(1)
	}
	defer func() { _ = redisClient.Close() }()

	tokenManager := auth.NewManager(
		config.GetEnv("JWT_SECRET", "change-me-in-production"),
		time.Duration(config.GetEnvInt("JWT_EXPIRY_HOURS", 24))*time.Hour,
	)

	brokers := strings.Split(config.GetEnv("KAFKA_BROKERS", "localhost:9092"), ",")
	producer := kafkautil.NewMultiProducer(brokers, events.TopicDriverLocationUpdate, events.TopicDriverStatusChanged)
	defer func() {
		if err := producer.Close(); err != nil {
			log.Error("failed to close kafka producer", "error", err)
		}
	}()

	repo := driver.NewPostgresRepository(pool)
	geoRepo := driver.NewRedisGeoRepository(redisClient)
	geoRepo.ReservationActive = func(ctx context.Context, requestID string) (bool, error) {
		var active bool
		err := pool.QueryRow(ctx, `SELECT EXISTS (
			SELECT 1 FROM ride_requests WHERE id=$1 AND
			  (status='matched' OR (status='pending' AND (expires_at IS NULL OR expires_at>NOW()))))`, requestID).Scan(&active)
		return active, err
	}
	service := driver.NewService(repo, tokenManager).WithGeo(geoRepo).WithEvents(producer, log)
	handler := driver.NewHandler(service)
	hub := driver.NewHub(driver.NewWSMetrics())
	wsHandler := driver.NewWSHandler(service, hub, log)

	checker := health.NewChecker()
	checker.AddCheck("postgres", func(ctx context.Context) error {
		return pool.Ping(ctx)
	})
	checker.AddCheck("redis", func(ctx context.Context) error {
		return redisClient.Ping(ctx).Err()
	})

	mux := http.NewServeMux()
	handler.Register(mux)
	wsHandler.Register(mux)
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
