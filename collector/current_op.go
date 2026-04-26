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
// BSON types for currentOp
// ─────────────────────────────────────────────────────────────────────────────

type currentOpResult struct {
	InProg []currentOp `bson:"inprog"`
}

type currentOp struct {
	Op        string  `bson:"op"`
	Active    bool    `bson:"active"`
	Secs      float64 `bson:"secs_running"`
	WaitingForLock bool `bson:"waitingForLock"`
}

// ─────────────────────────────────────────────────────────────────────────────
// CurrentOpCollector
// ─────────────────────────────────────────────────────────────────────────────

// CurrentOpCollector runs currentOp on every scrape and exposes aggregate
// counts. It does NOT expose per-operation details to keep cardinality low.
// Enable only when debugging slow operations; disable in steady-state.
type CurrentOpCollector struct {
	db      *mongo.Database
	timeout time.Duration

	descActiveOps      *prometheus.Desc
	descWaitingForLock *prometheus.Desc
	descSlowOpsTotal   *prometheus.Desc
}

// NewCurrentOpCollector creates a new CurrentOpCollector.
func NewCurrentOpCollector(adminDB *mongo.Database, timeout time.Duration) *CurrentOpCollector {
	const ns = "mongodb"
	return &CurrentOpCollector{
		db:      adminDB,
		timeout: timeout,

		descActiveOps: prometheus.NewDesc(ns+"_current_op_active",
			"Number of active operations currently running by op type.",
			[]string{"op"}, nil),
		descWaitingForLock: prometheus.NewDesc(ns+"_current_op_waiting_for_lock",
			"Number of operations waiting to acquire a lock.",
			[]string{"op"}, nil),
		descSlowOpsTotal: prometheus.NewDesc(ns+"_current_op_slow_ops_total",
			"Number of operations running for more than 1 second.",
			[]string{"op"}, nil),
	}
}

func (c *CurrentOpCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- c.descActiveOps
	ch <- c.descWaitingForLock
	ch <- c.descSlowOpsTotal
}

func (c *CurrentOpCollector) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), c.timeout)
	defer cancel()

	var result currentOpResult
	if err := c.db.RunCommand(ctx, bson.D{
		{Key: "currentOp", Value: 1},
		{Key: "active", Value: true},
	}).Decode(&result); err != nil {
		slog.Warn("currentOp failed", "error", err)
		return
	}

	// Aggregate counts per op-type – low cardinality (insert/query/update/delete/command/getmore/none)
	type counts struct {
		active      float64
		waiting     float64
		slow        float64
	}
	byType := map[string]*counts{}
	ensure := func(op string) *counts {
		if _, ok := byType[op]; !ok {
			byType[op] = &counts{}
		}
		return byType[op]
	}

	for _, op := range result.InProg {
		t := op.Op
		if t == "" {
			t = "none"
		}
		c := ensure(t)
		if op.Active {
			c.active++
		}
		if op.WaitingForLock {
			c.waiting++
		}
		if op.Secs >= 1 {
			c.slow++
		}
	}

	for opType, cnt := range byType {
		ch <- prometheus.MustNewConstMetric(c.descActiveOps, prometheus.GaugeValue, cnt.active, opType)
		ch <- prometheus.MustNewConstMetric(c.descWaitingForLock, prometheus.GaugeValue, cnt.waiting, opType)
		ch <- prometheus.MustNewConstMetric(c.descSlowOpsTotal, prometheus.GaugeValue, cnt.slow, opType)
	}
}
