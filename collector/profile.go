package collector

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// ─────────────────────────────────────────────────────────────────────────────
// BSON types for system.profile
// ─────────────────────────────────────────────────────────────────────────────

type profileEntry struct {
	Op      string          `bson:"op"`
	Ns      string          `bson:"ns"`
	Millis  float64         `bson:"millis"`
	Command bson.Raw        `bson:"command"`
}

// collectionName extracts the collection name from a profile entry.
// For command ops (find/aggregate/etc.), MongoDB 4+ stores the collection
// inside the command document. For legacy query/update/delete ops, it is
// the part after the first dot in the ns field.
func (e *profileEntry) collectionName() string {
	if e.Op == "command" && len(e.Command) > 0 {
		// Try common command keys that carry the collection name.
		for _, key := range []string{"find", "aggregate", "update", "delete", "insert", "count", "distinct", "findAndModify"} {
			val, err := e.Command.LookupErr(key)
			if err == nil {
				if s, ok := val.StringValueOK(); ok && s != "" && s != "1" {
					return s
				}
			}
		}
	}
	// Fall back to ns: strip "database." prefix.
	if idx := strings.Index(e.Ns, "."); idx >= 0 {
		return e.Ns[idx+1:]
	}
	if e.Ns != "" {
		return e.Ns
	}
	return "unknown"
}

// ─────────────────────────────────────────────────────────────────────────────
// ProfileCollector
// ─────────────────────────────────────────────────────────────────────────────

// ProfileCollector reads the most recent slow-query entries written to
// system.profile and emits aggregate counts per database+collection.
//
// To enable profiling in MongoDB run:
//
//	db.setProfilingLevel(1, { slowms: 100 })
//
// Labels are database and collection. Collection cardinality can be high on
// large deployments; consider disabling or adding a collection allow-list.
type ProfileCollector struct {
	client  *mongo.Client
	timeout time.Duration

	descSlowQueriesTotal     *prometheus.Desc
	descSlowQueryMillisTotal *prometheus.Desc
	descProfilingLevel       *prometheus.Desc
}

// NewProfileCollector creates a new ProfileCollector.
func NewProfileCollector(client *mongo.Client, timeout time.Duration) *ProfileCollector {
	const ns = "mongodb"
	lbs := []string{"database", "collection", "op"}
	return &ProfileCollector{
		client:  client,
		timeout: timeout,

		descSlowQueriesTotal: prometheus.NewDesc(ns+"_slow_queries_total",
			"Number of slow queries per database/collection/op observed since last scrape.",
			lbs, nil),
		descSlowQueryMillisTotal: prometheus.NewDesc(ns+"_slow_query_millis_total",
			"Total milliseconds spent in slow queries per database/collection/op since last scrape.",
			lbs, nil),
		descProfilingLevel: prometheus.NewDesc(ns+"_profiling_level",
			"Current MongoDB query profiler level per database (0=off, 1=slow ops, 2=all ops).",
			[]string{"database"}, nil),
	}
}

func (c *ProfileCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- c.descSlowQueriesTotal
	ch <- c.descSlowQueryMillisTotal
	ch <- c.descProfilingLevel
}

func (c *ProfileCollector) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), c.timeout)
	defer cancel()

	names, err := c.client.ListDatabaseNames(ctx, bson.D{})
	if err != nil {
		slog.Warn("profile: listDatabases failed", "error", err)
		return
	}

	// Only look at entries from the last scrape window (60 s) to avoid double-counting.
	since := time.Now().Add(-60 * time.Second)

	for _, dbName := range names {
		if dbName == "local" || dbName == "admin" || dbName == "config" {
			continue
		}
		c.collectProfilingLevel(ctx, ch, dbName)
		c.collectDB(ctx, ch, dbName, since)
	}
}

// collectProfilingLevel emits mongodb_profiling_level{database} = 0 | 1 | 2.
func (c *ProfileCollector) collectProfilingLevel(ctx context.Context, ch chan<- prometheus.Metric, dbName string) {
	var result bson.M
	err := c.client.Database(dbName).RunCommand(ctx, bson.D{{Key: "profile", Value: -1}}).Decode(&result)
	if err != nil {
		return
	}
	// The response field is "was" for the current level.
	level := float64(0)
	if v, ok := result["was"]; ok {
		switch n := v.(type) {
		case int32:
			level = float64(n)
		case int64:
			level = float64(n)
		case float64:
			level = n
		}
	}
	ch <- prometheus.MustNewConstMetric(c.descProfilingLevel, prometheus.GaugeValue, level, dbName)
}

type profileKey struct{ db, coll, op string }

func (c *ProfileCollector) collectDB(ctx context.Context, ch chan<- prometheus.Metric, dbName string, since time.Time) {
	coll := c.client.Database(dbName).Collection("system.profile")

	filter := bson.D{{Key: "ts", Value: bson.D{{Key: "$gte", Value: since}}}}
	opts := options.Find().
		SetProjection(bson.D{
			{Key: "op", Value: 1},
			{Key: "ns", Value: 1},
			{Key: "millis", Value: 1},
			{Key: "command", Value: 1},
		}).
		SetLimit(10_000) // safety cap

	cur, err := coll.Find(ctx, filter, opts)
	if err != nil {
		// system.profile may not exist if profiling is disabled – silently skip.
		return
	}
	defer cur.Close(ctx)

	counts := map[profileKey]float64{}
	millis := map[profileKey]float64{}

	for cur.Next(ctx) {
		var entry profileEntry
		if err := cur.Decode(&entry); err != nil {
			continue
		}
		collName := entry.collectionName()
		// Skip self-monitoring entries on the profiler collection itself.
		if strings.HasPrefix(collName, "system.profile") {
			continue
		}
		key := profileKey{db: dbName, coll: collName, op: entry.Op}
		counts[key]++
		millis[key] += entry.Millis
	}

	for k, v := range counts {
		ch <- prometheus.MustNewConstMetric(c.descSlowQueriesTotal,
			prometheus.GaugeValue, v, k.db, k.coll, k.op)
		ch <- prometheus.MustNewConstMetric(c.descSlowQueryMillisTotal,
			prometheus.GaugeValue, millis[k], k.db, k.coll, k.op)
	}
}
