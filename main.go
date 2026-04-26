package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/gurjarchetan/mongodb-exporter/exporter"
)

// Build-time variables set by ldflags.
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

func main() {
	var (
		mongoURI          = flag.String("mongodb.uri", envOr("MONGODB_URI", "mongodb://localhost:27017"), "MongoDB connection URI (username/password embedded or via env MONGODB_URI)")
		listenAddress     = flag.String("web.listen-address", ":9216", "Address to expose metrics on")
		metricsPath       = flag.String("web.telemetry-path", "/metrics", "Path under which to expose metrics")
		scrapeTimeout     = flag.Duration("scrape.timeout", 10*time.Second, "Timeout for a single MongoDB scrape")
		enableCurrentOp   = flag.Bool("collector.currentop", false, "Enable currentOp collector (may be expensive)")
		enableProfile     = flag.Bool("collector.profile", false, "Enable system.profile slow-query collector")
		enableDBStats     = flag.Bool("collector.dbstats", true, "Enable per-database stats collector")
		enableCollStats   = flag.Bool("collector.collstats", false, "Enable per-collection stats collector (high cardinality – use with care)")
		enableReplication = flag.Bool("collector.replication", true, "Enable replication / oplog metrics collector")
		tlsEnabled        = flag.Bool("mongodb.tls", false, "Connect to MongoDB with TLS")
		tlsCAFile         = flag.String("mongodb.tls-ca", "", "Path to CA certificate file for TLS")
		logLevel          = flag.String("log.level", "info", "Log verbosity: debug | info | warn | error")
		showVersion       = flag.Bool("version", false, "Print version and exit")
	)
	flag.Parse()

	if *showVersion {
		fmt.Printf("mongodb_exporter version=%s commit=%s date=%s\n", version, commit, date)
		os.Exit(0)
	}

	// ── Structured logging ────────────────────────────────────────────────────
	var lvl slog.Level
	if err := lvl.UnmarshalText([]byte(*logLevel)); err != nil {
		lvl = slog.LevelInfo
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: lvl}))
	slog.SetDefault(logger)

	slog.Info("starting mongodb_exporter",
		"version", version, "commit", commit, "date", date,
		"listen", *listenAddress, "timeout", scrapeTimeout.String(),
	)

	// ── Build and connect exporter ────────────────────────────────────────────
	cfg := &exporter.Config{
		MongoURI:          *mongoURI,
		ScrapeTimeout:     *scrapeTimeout,
		EnableCurrentOp:   *enableCurrentOp,
		EnableProfile:     *enableProfile,
		EnableDBStats:     *enableDBStats,
		EnableCollStats:   *enableCollStats,
		EnableReplication: *enableReplication,
		TLSEnabled:        *tlsEnabled,
		TLSCAFile:         *tlsCAFile,
	}

	exp, err := exporter.New(cfg)
	if err != nil {
		slog.Error("failed to create exporter", "error", err)
		os.Exit(1)
	}
	defer exp.Close()

	// ── Prometheus registry ───────────────────────────────────────────────────
	reg := prometheus.NewRegistry()
	reg.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		exp,
	)

	// ── HTTP handlers ─────────────────────────────────────────────────────────
	mux := http.NewServeMux()

	// Landing page
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, `<!DOCTYPE html>
<html><head><title>MongoDB Exporter</title></head>
<body>
<h1>MongoDB Exporter</h1>
<p>Version: <code>%s</code> (commit: <code>%s</code>)</p>
<ul>
  <li><a href="%s">Metrics</a></li>
  <li><a href="/health">Health</a></li>
</ul>
</body></html>`, version, commit, *metricsPath)
	})

	// Prometheus scrape endpoint
	mux.Handle(*metricsPath, promhttp.HandlerFor(reg, promhttp.HandlerOpts{
		ErrorHandling: promhttp.ContinueOnError,
		Registry:      reg,
	}))

	// Health check – returns 200 only when MongoDB is reachable
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		w.Header().Set("Content-Type", "application/json")
		if exp.IsHealthy(ctx) {
			w.WriteHeader(http.StatusOK)
			fmt.Fprint(w, `{"status":"ok"}`)
		} else {
			w.WriteHeader(http.StatusServiceUnavailable)
			fmt.Fprint(w, `{"status":"unhealthy"}`)
		}
	})

	srv := &http.Server{
		Addr:         *listenAddress,
		Handler:      mux,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	// ── Graceful shutdown ─────────────────────────────────────────────────────
	done := make(chan struct{})
	go func() {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
		<-sigCh
		slog.Info("shutting down")
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(ctx); err != nil {
			slog.Error("server shutdown error", "error", err)
		}
		close(done)
	}()

	slog.Info("HTTP server started", "address", *listenAddress, "path", *metricsPath)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		slog.Error("HTTP server error", "error", err)
		os.Exit(1)
	}
	<-done
}

// envOr returns the value of the named environment variable, or dflt when unset.
func envOr(key, dflt string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return dflt
}
