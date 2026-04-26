package collector

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
)

// ─────────────────────────────────────────────────────────────────────────────
// BSON types for collStats
// ─────────────────────────────────────────────────────────────────────────────

type collectionStats struct {
	NS          string  `bson:"ns"`
	Count       int64   `bson:"count"`
	Size        float64 `bson:"size"`
	AvgObjSize  float64 `bson:"avgObjSize"`
	StorageSize float64 `bson:"storageSize"`
	Capped      bool    `bson:"capped"`
	Nindexes    int64   `bson:"nindexes"`
	TotalIndexSize float64 `bson:"totalIndexSize"`
}

// ─────────────────────────────────────────────────────────────────────────────
// CollStatsCollector
// ─────────────────────────────────────────────────────────────────────────────

// CollStatsCollector emits per-collection storage statistics.
//
// ⚠ Cardinality warning: one time series per (database × collection) is
// produced. Enable only on deployments where the total number of collections
// is small and stable. Use --collector.collstats flag to opt-in.
type CollStatsCollector struct {
	client  *mongo.Client
	timeout time.Duration

	descCount          *prometheus.Desc
	descSize           *prometheus.Desc
	descAvgObjSize     *prometheus.Desc
	descStorageSize    *prometheus.Desc
	descNindexes       *prometheus.Desc
	descTotalIndexSize *prometheus.Desc
}

// NewCollStatsCollector creates a new CollStatsCollector.
func NewCollStatsCollector(client *mongo.Client, timeout time.Duration) *CollStatsCollector {
	const ns = "mongodb"
	lbs := []string{"database", "collection"}
	return &CollStatsCollector{
		client:  client,
		timeout: timeout,

		descCount: prometheus.NewDesc(ns+"_collection_documents_total",
			"Number of documents in the collection.", lbs, nil),
		descSize: prometheus.NewDesc(ns+"_collection_size_bytes",
			"Uncompressed size of all documents in bytes.", lbs, nil),
		descAvgObjSize: prometheus.NewDesc(ns+"_collection_avg_obj_size_bytes",
			"Average document size in bytes.", lbs, nil),
		descStorageSize: prometheus.NewDesc(ns+"_collection_storage_size_bytes",
			"Total storage allocated for the collection in bytes.", lbs, nil),
		descNindexes: prometheus.NewDesc(ns+"_collection_indexes_total",
			"Number of indexes on the collection.", lbs, nil),
		descTotalIndexSize: prometheus.NewDesc(ns+"_collection_index_size_bytes",
			"Total size of all indexes in bytes.", lbs, nil),
	}
}

func (c *CollStatsCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- c.descCount
	ch <- c.descSize
	ch <- c.descAvgObjSize
	ch <- c.descStorageSize
	ch <- c.descNindexes
	ch <- c.descTotalIndexSize
}

func (c *CollStatsCollector) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), c.timeout)
	defer cancel()

	dbNames, err := c.client.ListDatabaseNames(ctx, bson.D{})
	if err != nil {
		slog.Warn("collStats: listDatabases failed", "error", err)
		return
	}

	for _, dbName := range dbNames {
		if dbName == "local" {
			continue
		}
		c.collectDatabase(ctx, ch, dbName)
	}
}

func (c *CollStatsCollector) collectDatabase(ctx context.Context, ch chan<- prometheus.Metric, dbName string) {
	db := c.client.Database(dbName)
	collNames, err := db.ListCollectionNames(ctx, bson.D{})
	if err != nil {
		slog.Warn("collStats: listCollections failed", "database", dbName, "error", err)
		return
	}

	for _, collName := range collNames {
		// Skip internal and system collections
		if strings.HasPrefix(collName, "system.") {
			continue
		}

		var stats collectionStats
		err := db.RunCommand(ctx, bson.D{
			{Key: "collStats", Value: collName},
			{Key: "scale", Value: 1},
		}).Decode(&stats)
		if err != nil {
			slog.Warn("collStats command failed", "database", dbName, "collection", collName, "error", err)
			continue
		}

		g := func(d *prometheus.Desc, v float64) {
			ch <- prometheus.MustNewConstMetric(d, prometheus.GaugeValue, v, dbName, collName)
		}

		g(c.descCount, float64(stats.Count))
		g(c.descSize, stats.Size)
		g(c.descAvgObjSize, stats.AvgObjSize)
		g(c.descStorageSize, stats.StorageSize)
		g(c.descNindexes, float64(stats.Nindexes))
		g(c.descTotalIndexSize, stats.TotalIndexSize)
	}
}
