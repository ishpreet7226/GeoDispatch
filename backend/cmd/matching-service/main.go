package main

import (
	"context"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	matching "github.com/yourorg/geodispatch/internal/matching-service"
	"github.com/yourorg/geodispatch/pkg/config"
	"github.com/yourorg/geodispatch/pkg/events"
	"github.com/yourorg/geodispatch/pkg/health"
	kafkautil "github.com/yourorg/geodispatch/pkg/kafka"
	"github.com/yourorg/geodispatch/pkg/logger"
	"github.com/yourorg/geodispatch/pkg/metrics"
	"github.com/yourorg/geodispatch/pkg/redisclient"
)

const (
	serviceName = "matching-service"
	defaultPort = "8083"
)

func main() {
	cfg := config.Load(serviceName, defaultPort)
	log := logger.New(cfg.ServiceName, cfg.LogLevel)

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

	tripServiceURL := config.GetEnv("TRIP_SERVICE_URL", "http://localhost:8085")
	tripClient := matching.NewHTTPTripClient(tripServiceURL, 5*time.Second)

	matchCfg := matching.DefaultConfig()
	matchCfg.InitialRadiusKM = config.GetEnvFloat("MATCH_INITIAL_RADIUS_KM", matchCfg.InitialRadiusKM)
	matchCfg.RadiusMultiplier = config.GetEnvFloat("MATCH_RADIUS_MULTIPLIER", matchCfg.RadiusMultiplier)
	matchCfg.MaxRetries = config.GetEnvInt("MATCH_MAX_RETRIES", matchCfg.MaxRetries)
	matchCfg.RetryDelay = time.Duration(config.GetEnvInt("MATCH_RETRY_DELAY_MS", int(matchCfg.RetryDelay.Milliseconds()))) * time.Millisecond
	matchCfg.CandidateCount = config.GetEnvInt("MATCH_CANDIDATE_COUNT", matchCfg.CandidateCount)
	matchCfg.LockTTL = time.Duration(config.GetEnvInt("MATCH_LOCK_TTL_SECONDS", int(matchCfg.LockTTL.Seconds()))) * time.Second

	brokers := strings.Split(config.GetEnv("KAFKA_BROKERS", "localhost:9092"), ",")
	producer := kafkautil.NewMultiProducer(brokers, events.TopicDriverReserved, events.TopicRideUnmatched)
	defer func() {
		if err := producer.Close(); err != nil {
			log.Error("failed to close kafka producer", "error", err)
		}
	}()

	geoRepo := matching.NewRedisGeoLockRepository(redisClient)
	service := matching.NewService(geoRepo, tripClient, matchCfg, matching.NewMetrics(), log).WithEvents(producer)
	handler := matching.NewHandler(service)

	checker := health.NewChecker()
	checker.AddCheck("redis", func(ctx context.Context) error {
		return redisClient.Ping(ctx).Err()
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
