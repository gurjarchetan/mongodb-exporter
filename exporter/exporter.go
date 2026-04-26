// Package exporter wires all collectors together behind a single
// prometheus.Collector interface and owns the MongoDB client lifecycle.
package exporter

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	"go.mongodb.org/mongo-driver/mongo/readpref"

	"github.com/gurjarchetan/mongodb-exporter/collector"
)

// Config holds all runtime configuration for the exporter.
type Config struct {
	MongoURI          string
	ScrapeTimeout     time.Duration
	EnableCurrentOp   bool
	EnableProfile     bool
	EnableDBStats     bool
	EnableCollStats   bool
	EnableReplication bool
	TLSEnabled        bool
	TLSCAFile         string
}

// Exporter implements prometheus.Collector and coordinates scraping.
type Exporter struct {
	cfg            *Config
	client         *mongo.Client
	collectors     []prometheus.Collector
	descUp         *prometheus.Desc
	descScrapeTime *prometheus.Desc
}

// New creates and connects an Exporter. Call Close() when done.
func New(cfg *Config) (*Exporter, error) {
	clientOpts := options.Client().ApplyURI(cfg.MongoURI)
	clientOpts.SetAppName("mongodb_exporter")
	clientOpts.SetMaxPoolSize(5)
	clientOpts.SetMinPoolSize(1)
	clientOpts.SetConnectTimeout(10 * time.Second)
	clientOpts.SetServerSelectionTimeout(cfg.ScrapeTimeout)
	clientOpts.SetSocketTimeout(cfg.ScrapeTimeout)
	clientOpts.SetHeartbeatInterval(15 * time.Second)
	clientOpts.SetReadPreference(readpref.PrimaryPreferred())

	if cfg.TLSEnabled {
		tlsCfg, err := buildTLSConfig(cfg.TLSCAFile)
		if err != nil {
			return nil, fmt.Errorf("build TLS config: %w", err)
		}
		clientOpts.SetTLSConfig(tlsCfg)
	}

	client, err := mongo.Connect(context.Background(), clientOpts)
	if err != nil {
		return nil, fmt.Errorf("connect to MongoDB: %w", err)
	}

	exp := &Exporter{
		cfg:    cfg,
		client: client,
		descUp: prometheus.NewDesc(
			"mongodb_up",
			"1 if the exporter can reach MongoDB, 0 otherwise.",
			nil, nil,
		),
		descScrapeTime: prometheus.NewDesc(
			"mongodb_scrape_duration_seconds",
			"Total duration of a single MongoDB scrape in seconds.",
			nil, nil,
		),
	}

	// ── Register collectors ──────────────────────────────────────────────────
	adminDB := client.Database("admin")

	exp.collectors = append(exp.collectors,
		collector.NewServerStatusCollector(adminDB, cfg.ScrapeTimeout),
	)

	if cfg.EnableDBStats {
		exp.collectors = append(exp.collectors,
			collector.NewDBStatsCollector(client, cfg.ScrapeTimeout),
		)
	}
	if cfg.EnableReplication {
		exp.collectors = append(exp.collectors,
			collector.NewReplicationCollector(client, adminDB, cfg.ScrapeTimeout),
		)
	}
	if cfg.EnableCurrentOp {
		exp.collectors = append(exp.collectors,
			collector.NewCurrentOpCollector(adminDB, cfg.ScrapeTimeout),
		)
	}
	if cfg.EnableProfile {
		exp.collectors = append(exp.collectors,
			collector.NewProfileCollector(client, cfg.ScrapeTimeout),
		)
	}
	if cfg.EnableCollStats {
		exp.collectors = append(exp.collectors,
			collector.NewCollStatsCollector(client, cfg.ScrapeTimeout),
		)
	}

	return exp, nil
}

// Describe implements prometheus.Collector.
func (e *Exporter) Describe(ch chan<- *prometheus.Desc) {
	ch <- e.descUp
	ch <- e.descScrapeTime
	for _, c := range e.collectors {
		c.Describe(ch)
	}
}

// Collect implements prometheus.Collector. It is called on every scrape.
// It must never panic.
func (e *Exporter) Collect(ch chan<- prometheus.Metric) {
	start := time.Now()

	ctx, cancel := context.WithTimeout(context.Background(), e.cfg.ScrapeTimeout)
	defer cancel()

	if err := e.client.Ping(ctx, readpref.PrimaryPreferred()); err != nil {
		slog.Warn("MongoDB ping failed", "error", err)
		ch <- prometheus.MustNewConstMetric(e.descUp, prometheus.GaugeValue, 0)
		ch <- prometheus.MustNewConstMetric(e.descScrapeTime, prometheus.GaugeValue, time.Since(start).Seconds())
		return
	}

	ch <- prometheus.MustNewConstMetric(e.descUp, prometheus.GaugeValue, 1)

	for _, c := range e.collectors {
		// Recover from any panics inside individual collectors so the whole
		// scrape does not abort.
		func() {
			defer func() {
				if r := recover(); r != nil {
					slog.Error("collector panic recovered", "panic", r)
				}
			}()
			c.Collect(ch)
		}()
	}

	ch <- prometheus.MustNewConstMetric(e.descScrapeTime, prometheus.GaugeValue, time.Since(start).Seconds())
}

// IsHealthy returns true when MongoDB can be reached.
func (e *Exporter) IsHealthy(ctx context.Context) bool {
	return e.client.Ping(ctx, readpref.PrimaryPreferred()) == nil
}

// Close disconnects the MongoDB client.
func (e *Exporter) Close() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := e.client.Disconnect(ctx); err != nil {
		slog.Error("disconnect error", "error", err)
	}
}

// buildTLSConfig constructs a tls.Config, optionally loading a custom CA.
func buildTLSConfig(caFile string) (*tls.Config, error) {
	tlsCfg := &tls.Config{
		MinVersion: tls.VersionTLS12, //nolint:gosec // TLS 1.2 is the floor for MongoDB
	}
	if caFile == "" {
		return tlsCfg, nil
	}
	caPEM, err := os.ReadFile(caFile) //#nosec G304 -- user-supplied CA path
	if err != nil {
		return nil, fmt.Errorf("read CA file %q: %w", caFile, err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		return nil, fmt.Errorf("no valid certificates in %q", caFile)
	}
	tlsCfg.RootCAs = pool
	return tlsCfg, nil
}
