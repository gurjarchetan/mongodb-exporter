package collector

import (
	"context"
	"log/slog"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// ─────────────────────────────────────────────────────────────────────────────
// BSON types for replSetGetStatus
// ─────────────────────────────────────────────────────────────────────────────

type replSetStatus struct {
	Set     string       `bson:"set"`
	MyState int32        `bson:"myState"`
	Members []replMember `bson:"members"`
}

type replMember struct {
	ID          int32              `bson:"_id"`
	Name        string             `bson:"name"`
	Health      float64            `bson:"health"`
	State       int32              `bson:"state"`
	StateStr    string             `bson:"stateStr"`
	Uptime      int64              `bson:"uptime"`
	OptimeDate  primitive.DateTime `bson:"optimeDate"`
	Self        bool               `bson:"self"`
}

// oplogStats holds oplog collection statistics.
type oplogStats struct {
	MaxSize     int64   `bson:"maxSize"`
	Size        int64   `bson:"size"`
	StorageSize int64   `bson:"storageSize"`
	Count       int64   `bson:"count"`
}

// oplogTimestamps is used to compute the oplog window.
type oplogEntry struct {
	TS primitive.Timestamp `bson:"ts"`
}

// ─────────────────────────────────────────────────────────────────────────────
// ReplicationCollector
// ─────────────────────────────────────────────────────────────────────────────

// ReplicationCollector scrapes replSetGetStatus and oplog metadata.
// It degrades gracefully if the instance is not part of a replica set.
type ReplicationCollector struct {
	client  *mongo.Client
	adminDB *mongo.Database
	timeout time.Duration

	// Replica set member metrics
	descMemberHealth    *prometheus.Desc
	descMemberState     *prometheus.Desc
	descMemberUptime    *prometheus.Desc
	descMemberLag       *prometheus.Desc

	// Oplog metrics
	descOplogMaxSizeBytes  *prometheus.Desc
	descOplogUsedBytes     *prometheus.Desc
	descOplogTimeDiffSecs  *prometheus.Desc
}

// NewReplicationCollector creates a new ReplicationCollector.
func NewReplicationCollector(client *mongo.Client, adminDB *mongo.Database, timeout time.Duration) *ReplicationCollector {
	const ns = "mongodb"
	mlb := []string{"member"}
	slb := []string{"member", "state"}
	return &ReplicationCollector{
		client:  client,
		adminDB: adminDB,
		timeout: timeout,

		descMemberHealth: prometheus.NewDesc(ns+"_repl_member_health",
			"Replica set member health: 1 = healthy, 0 = unhealthy.", mlb, nil),
		descMemberState: prometheus.NewDesc(ns+"_repl_member_state",
			"Replica set member state code (0=STARTUP, 1=PRIMARY, 2=SECONDARY, ...).", slb, nil),
		descMemberUptime: prometheus.NewDesc(ns+"_repl_member_uptime_seconds",
			"Uptime of the replica set member as seen from the primary.", mlb, nil),
		descMemberLag: prometheus.NewDesc(ns+"_repl_lag_seconds",
			"Replication lag of a secondary behind the primary in seconds.", mlb, nil),

		descOplogMaxSizeBytes: prometheus.NewDesc(ns+"_oplog_max_size_bytes",
			"Maximum configured oplog size in bytes.", nil, nil),
		descOplogUsedBytes: prometheus.NewDesc(ns+"_oplog_used_bytes",
			"Currently used oplog size in bytes.", nil, nil),
		descOplogTimeDiffSecs: prometheus.NewDesc(ns+"_oplog_time_diff_seconds",
			"Difference in seconds between the newest and oldest oplog entry.", nil, nil),
	}
}

func (c *ReplicationCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- c.descMemberHealth
	ch <- c.descMemberState
	ch <- c.descMemberUptime
	ch <- c.descMemberLag
	ch <- c.descOplogMaxSizeBytes
	ch <- c.descOplogUsedBytes
	ch <- c.descOplogTimeDiffSecs
}

func (c *ReplicationCollector) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), c.timeout)
	defer cancel()

	// ── replSetGetStatus ──────────────────────────────────────────────────────
	var rss replSetStatus
	err := c.adminDB.RunCommand(ctx, bson.D{{Key: "replSetGetStatus", Value: 1}}).Decode(&rss)
	if err != nil {
		// Not a replica set – emit nothing for these metrics.
		slog.Debug("replSetGetStatus unavailable (standalone?)", "error", err)
	} else {
		// Find primary optime to compute lag for each secondary.
		var primaryOptime primitive.DateTime
		for _, m := range rss.Members {
			if m.State == 1 { // PRIMARY
				primaryOptime = m.OptimeDate
				break
			}
		}

		for _, m := range rss.Members {
			name := m.Name
			ch <- prometheus.MustNewConstMetric(c.descMemberHealth, prometheus.GaugeValue, m.Health, name)
			ch <- prometheus.MustNewConstMetric(c.descMemberState, prometheus.GaugeValue,
				float64(m.State), name, m.StateStr)
			ch <- prometheus.MustNewConstMetric(c.descMemberUptime, prometheus.GaugeValue,
				float64(m.Uptime), name)

			// Compute lag only for non-primary members
			if m.State != 1 && !primaryOptime.Time().IsZero() && !m.OptimeDate.Time().IsZero() {
				lag := primaryOptime.Time().Sub(m.OptimeDate.Time()).Seconds()
				if lag < 0 {
					lag = 0
				}
				ch <- prometheus.MustNewConstMetric(c.descMemberLag, prometheus.GaugeValue, lag, name)
			}
		}
	}

	// ── Oplog ─────────────────────────────────────────────────────────────────
	c.collectOplog(ctx, ch)
}

func (c *ReplicationCollector) collectOplog(ctx context.Context, ch chan<- prometheus.Metric) {
	localDB := c.client.Database("local")
	oplogColl := localDB.Collection("oplog.rs")

	// Collection stats for size information
	var stats oplogStats
	err := localDB.RunCommand(ctx, bson.D{
		{Key: "collStats", Value: "oplog.rs"},
		{Key: "scale", Value: 1},
	}).Decode(&stats)
	if err != nil {
		slog.Debug("oplog collStats failed", "error", err)
		return
	}

	if stats.MaxSize > 0 {
		ch <- prometheus.MustNewConstMetric(c.descOplogMaxSizeBytes, prometheus.GaugeValue,
			float64(stats.MaxSize))
	}
	if stats.StorageSize > 0 {
		ch <- prometheus.MustNewConstMetric(c.descOplogUsedBytes, prometheus.GaugeValue,
			float64(stats.StorageSize))
	}

	// Time window: newest entry timestamp – oldest entry timestamp
	oldest, err := c.oplogEdge(ctx, oplogColl, 1)
	if err != nil {
		return
	}
	newest, err := c.oplogEdge(ctx, oplogColl, -1)
	if err != nil {
		return
	}
	diff := float64(newest.TS.T) - float64(oldest.TS.T)
	if diff < 0 {
		diff = 0
	}
	ch <- prometheus.MustNewConstMetric(c.descOplogTimeDiffSecs, prometheus.GaugeValue, diff)
}

func (c *ReplicationCollector) oplogEdge(ctx context.Context, coll *mongo.Collection, dir int) (*oplogEntry, error) {
	var entry oplogEntry
	opts := options.FindOne().SetSort(bson.D{{Key: "$natural", Value: dir}})
	if err := coll.FindOne(ctx, bson.D{}, opts).Decode(&entry); err != nil {
		slog.Debug("oplog edge query failed", "dir", dir, "error", err)
		return nil, err
	}
	return &entry, nil
}
