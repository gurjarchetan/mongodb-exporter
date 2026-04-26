package collector

import (
	"context"
	"log/slog"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
)

// ─────────────────────────────────────────────────────────────────────────────
// BSON types for db.stats()
// ─────────────────────────────────────────────────────────────────────────────

type dbStats struct {
	DB          string  `bson:"db"`
	Collections int64   `bson:"collections"`
	Objects     int64   `bson:"objects"`
	AvgObjSize  float64 `bson:"avgObjSize"`
	DataSize    float64 `bson:"dataSize"`
	StorageSize float64 `bson:"storageSize"`
	Indexes     int64   `bson:"indexes"`
	IndexSize   float64 `bson:"indexSize"`
	TotalSize   float64 `bson:"totalSize"`
}

// ─────────────────────────────────────────────────────────────────────────────
// DBStatsCollector
// ─────────────────────────────────────────────────────────────────────────────

// DBStatsCollector emits per-database storage statistics.
// Label cardinality: one time series per database, which is typically low.
type DBStatsCollector struct {
	client  *mongo.Client
	timeout time.Duration

	descCollections *prometheus.Desc
	descObjects     *prometheus.Desc
	descAvgObjSize  *prometheus.Desc
	descDataSize    *prometheus.Desc
	descStorageSize *prometheus.Desc
	descIndexes     *prometheus.Desc
	descIndexSize   *prometheus.Desc
	descTotalSize   *prometheus.Desc
}

// NewDBStatsCollector creates a new DBStatsCollector.
func NewDBStatsCollector(client *mongo.Client, timeout time.Duration) *DBStatsCollector {
	const ns = "mongodb"
	lbs := []string{"database"}
	return &DBStatsCollector{
		client:  client,
		timeout: timeout,

		descCollections: prometheus.NewDesc(ns+"_db_collections_total",
			"Number of collections in the database.", lbs, nil),
		descObjects: prometheus.NewDesc(ns+"_db_objects_total",
			"Number of objects (documents) in the database.", lbs, nil),
		descAvgObjSize: prometheus.NewDesc(ns+"_db_avg_obj_size_bytes",
			"Average document size in bytes.", lbs, nil),
		descDataSize: prometheus.NewDesc(ns+"_db_data_size_bytes",
			"Total uncompressed document data size in bytes.", lbs, nil),
		descStorageSize: prometheus.NewDesc(ns+"_db_storage_size_bytes",
			"Total allocated storage size in bytes (includes free blocks).", lbs, nil),
		descIndexes: prometheus.NewDesc(ns+"_db_indexes_total",
			"Total number of indexes.", lbs, nil),
		descIndexSize: prometheus.NewDesc(ns+"_db_index_size_bytes",
			"Total index size in bytes.", lbs, nil),
		descTotalSize: prometheus.NewDesc(ns+"_db_total_size_bytes",
			"Total database disk usage (data + indexes) in bytes.", lbs, nil),
	}
}

func (c *DBStatsCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- c.descCollections
	ch <- c.descObjects
	ch <- c.descAvgObjSize
	ch <- c.descDataSize
	ch <- c.descStorageSize
	ch <- c.descIndexes
	ch <- c.descIndexSize
	ch <- c.descTotalSize
}

func (c *DBStatsCollector) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), c.timeout)
	defer cancel()

	names, err := c.client.ListDatabaseNames(ctx, bson.D{})
	if err != nil {
		slog.Error("listDatabases failed", "error", err)
		return
	}

	for _, name := range names {
		// Skip internal databases that don't need monitoring.
		if name == "local" {
			continue
		}

		var stats dbStats
		err := c.client.Database(name).
			RunCommand(ctx, bson.D{{Key: "dbStats", Value: 1}, {Key: "scale", Value: 1}}).
			Decode(&stats)
		if err != nil {
			slog.Warn("dbStats failed", "database", name, "error", err)
			continue
		}

		db := stats.DB
		if db == "" {
			db = name
		}

		g := func(d *prometheus.Desc, v float64) {
			ch <- prometheus.MustNewConstMetric(d, prometheus.GaugeValue, v, db)
		}

		g(c.descCollections, float64(stats.Collections))
		g(c.descObjects, float64(stats.Objects))
		g(c.descAvgObjSize, stats.AvgObjSize)
		g(c.descDataSize, stats.DataSize)
		g(c.descStorageSize, stats.StorageSize)
		g(c.descIndexes, float64(stats.Indexes))
		g(c.descIndexSize, stats.IndexSize)
		g(c.descTotalSize, stats.TotalSize)
	}
}
