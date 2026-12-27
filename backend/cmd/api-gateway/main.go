package main

import (
	"context"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/yourorg/geodispatch/pkg/config"
	"github.com/yourorg/geodispatch/pkg/health"
	"github.com/yourorg/geodispatch/pkg/logger"
	"github.com/yourorg/geodispatch/pkg/metrics"
)

const (
	serviceName = "api-gateway"
	defaultPort = "8080"
)

func main() {
	cfg := config.Load(serviceName, defaultPort)
	log := logger.New(cfg.ServiceName, cfg.LogLevel)

	checker := health.NewChecker()

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", checker.LivenessHandler())
	mux.HandleFunc("/readyz", checker.ReadinessHandler())
	mux.Handle("/metrics", metrics.Handler())

	// Initialize Reverse Proxies
	riderURL, _ := url.Parse(config.GetEnv("RIDER_SERVICE_URL", "http://rider-service:8082"))
	driverURL, _ := url.Parse(config.GetEnv("DRIVER_SERVICE_URL", "http://driver-service:8081"))
	tripURL, _ := url.Parse(config.GetEnv("TRIP_SERVICE_URL", "http://trip-service:8085"))
	pricingURL, _ := url.Parse(config.GetEnv("PRICING_SERVICE_URL", "http://pricing-service:8084"))
	analyticsURL, _ := url.Parse(config.GetEnv("ANALYTICS_SERVICE_URL", "http://analytics-service:8087"))
	notificationURL, _ := url.Parse(config.GetEnv("NOTIFICATION_SERVICE_URL", "http://notification-service:8086"))

	mux.Handle("/riders/", httputil.NewSingleHostReverseProxy(riderURL))
	mux.Handle("/rides", httputil.NewSingleHostReverseProxy(riderURL))
	mux.Handle("/rides/", httputil.NewSingleHostReverseProxy(riderURL))

	// The location index is internal. Do not proxy precise driver coordinates.
	mux.Handle("/drivers/nearby", http.NotFoundHandler())
	mux.Handle("/drivers/", httputil.NewSingleHostReverseProxy(driverURL))
	mux.Handle("/trips/", httputil.NewSingleHostReverseProxy(tripURL))
	mux.Handle("/pricing/", httputil.NewSingleHostReverseProxy(pricingURL))
	mux.Handle("/analytics/", httputil.NewSingleHostReverseProxy(analyticsURL))
	mux.Handle("/ws/driver", httputil.NewSingleHostReverseProxy(driverURL))
	mux.Handle("/ws/rider", httputil.NewSingleHostReverseProxy(notificationURL))
	notifications := httputil.NewSingleHostReverseProxy(notificationURL)
	mux.Handle("/notifications/ws/driver", http.StripPrefix("/notifications", notifications))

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
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Error("graceful shutdown failed", "error", err)
	}
}
