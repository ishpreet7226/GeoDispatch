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

	notification "github.com/yourorg/geodispatch/internal/notification-service"
	"github.com/yourorg/geodispatch/pkg/auth"
	"github.com/yourorg/geodispatch/pkg/config"
	"github.com/yourorg/geodispatch/pkg/events"
	"github.com/yourorg/geodispatch/pkg/health"
	kafkautil "github.com/yourorg/geodispatch/pkg/kafka"
	"github.com/yourorg/geodispatch/pkg/logger"
	"github.com/yourorg/geodispatch/pkg/metrics"
	"github.com/yourorg/geodispatch/pkg/redisclient"
)

const (
	serviceName   = "notification-service"
	defaultPort   = "8086"
	consumerGroup = "notification-service-cg"
)

// consumedTopics are the topics the Notification Service subscribes to,
// per docs/kafka.md's Consumer Groups table.
var consumedTopics = []string{
	events.TopicTripCreated,
	events.TopicTripAccepted,
	events.TopicTripStarted,
	events.TopicTripCompleted,
	events.TopicTripCancelled,
	events.TopicRideUnmatched,
	events.TopicDriverReserved,
}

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

	tokenManager := auth.NewManager(
		config.GetEnv("JWT_SECRET", "change-me-in-production"),
		time.Duration(config.GetEnvInt("JWT_EXPIRY_HOURS", 24))*time.Hour,
	)

	wsMetrics := notification.NewWSMetrics()
	hub := notification.NewHub(redisClient, wsMetrics, log)
	wsHandler := notification.NewWSHandler(hub, tokenManager, log)
	service := notification.NewService(hub, wsMetrics)

	brokers := strings.Split(config.GetEnv("KAFKA_BROKERS", "localhost:9092"), ",")

	runCtx, runCancel := context.WithCancel(context.Background())
	defer runCancel()

	consumers := make([]*kafkautil.Consumer, 0, len(consumedTopics))
	var wg sync.WaitGroup
	for _, topic := range consumedTopics {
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
	checker.AddCheck("redis", func(ctx context.Context) error {
		return redisClient.Ping(ctx).Err()
	})

	mux := http.NewServeMux()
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
