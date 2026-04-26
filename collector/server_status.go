// Package collector contains one file per MongoDB data source.
// Each collector implements prometheus.Collector strictly:
//   - Describe() registers static metric descriptors once.
//   - Collect() creates fresh MustNewConstMetric values per scrape
//     (thread-safe, no stale labels, per Prometheus best practices).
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
// BSON document types for db.serverStatus()
// ─────────────────────────────────────────────────────────────────────────────

type serverStatus struct {
	Host         string  `bson:"host"`
	Version      string  `bson:"version"`
	Process      string  `bson:"process"`
	Uptime       float64 `bson:"uptime"`
	UptimeMillis int64   `bson:"uptimeMillis"`

	Asserts      *ssAsserts      `bson:"asserts"`
	Connections  *ssConnections  `bson:"connections"`
	GlobalLock   *ssGlobalLock   `bson:"globalLock"`
	Mem          *ssMem          `bson:"mem"`
	Network      *ssNetwork      `bson:"network"`
	OpCounters   *ssOpCounters   `bson:"opcounters"`
	OpCountersR  *ssOpCounters   `bson:"opcountersRepl"`
	OpLatencies  *ssOpLatencies  `bson:"opLatencies"`
	Transactions *ssTransactions `bson:"transactions"`
	WiredTiger   *ssWiredTiger   `bson:"wiredTiger"`
	Metrics      *ssMetrics      `bson:"metrics"`
	FlowControl  *ssFlowControl  `bson:"flowControl"`
}

type ssAsserts struct {
	Regular   int64 `bson:"regular"`
	Warning   int64 `bson:"warning"`
	Msg       int64 `bson:"msg"`
	User      int64 `bson:"user"`
	Rollovers int64 `bson:"rollovers"`
}

type ssConnections struct {
	Current                 int64 `bson:"current"`
	Available               int64 `bson:"available"`
	TotalCreated            int64 `bson:"totalCreated"`
	Active                  int64 `bson:"active"`
	AwaitingTopologyChanges int64 `bson:"awaitingTopologyChanges"`
}

type ssGlobalLock struct {
	TotalTime     int64             `bson:"totalTime"`
	CurrentQueue  *ssGlobalLockQ    `bson:"currentQueue"`
	ActiveClients *ssGlobalLockQ    `bson:"activeClients"`
}

type ssGlobalLockQ struct {
	Total   int64 `bson:"total"`
	Readers int64 `bson:"readers"`
	Writers int64 `bson:"writers"`
}

type ssMem struct {
	Resident int64 `bson:"resident"` // MiB
	Virtual  int64 `bson:"virtual"`  // MiB
}

type ssNetwork struct {
	BytesIn              int64 `bson:"bytesIn"`
	BytesOut             int64 `bson:"bytesOut"`
	NumRequests          int64 `bson:"numRequests"`
	NumSlowDNSOperations int64 `bson:"numSlowDNSOperations"`
	NumSlowSSLOperations int64 `bson:"numSlowSSLOperations"`
}

type ssOpCounters struct {
	Insert  int64 `bson:"insert"`
	Query   int64 `bson:"query"`
	Update  int64 `bson:"update"`
	Delete  int64 `bson:"delete"`
	GetMore int64 `bson:"getmore"`
	Command int64 `bson:"command"`
}

type ssOpLatencies struct {
	Reads        *ssOpLatency `bson:"reads"`
	Writes       *ssOpLatency `bson:"writes"`
	Commands     *ssOpLatency `bson:"commands"`
	Transactions *ssOpLatency `bson:"transactions"`
}

type ssOpLatency struct {
	Latency int64 `bson:"latency"` // microseconds cumulative
	Ops     int64 `bson:"ops"`
}

type ssTransactions struct {
	CurrentActive   int64 `bson:"currentActive"`
	CurrentInactive int64 `bson:"currentInactive"`
	CurrentOpen     int64 `bson:"currentOpen"`
	CurrentPrepared int64 `bson:"currentPrepared"`
	TotalAborted    int64 `bson:"totalAborted"`
	TotalCommitted  int64 `bson:"totalCommitted"`
	TotalStarted    int64 `bson:"totalStarted"`
}

type ssWiredTiger struct {
	Cache                  *ssWTCache  `bson:"cache"`
	ConcurrentTransactions *ssWTConc   `bson:"concurrentTransactions"`
	Session                *ssWTSess   `bson:"session"`
	Transaction            *ssWTTxn    `bson:"transaction"`
	BlockManager           *ssWTBlkMgr `bson:"block-manager"`
	Log                    *ssWTLog    `bson:"log"`
}

// Note: WiredTiger BSON keys are long English strings.
type ssWTCache struct {
	BytesCurrentlyInCache       int64 `bson:"bytes currently in the cache"`
	TrackedDirtyBytesInCache    int64 `bson:"tracked dirty bytes in the cache"`
	BytesReadIntoCache          int64 `bson:"bytes read into cache"`
	BytesWrittenFromCache       int64 `bson:"bytes written from cache"`
	MaximumBytesConfigured      int64 `bson:"maximum bytes configured"`
	PagesCurrentlyHeldInCache   int64 `bson:"pages currently held in the cache"`
	PagesReadIntoCache          int64 `bson:"pages read into cache"`
	PagesWrittenFromCache       int64 `bson:"pages written from cache"`
	ModifiedPagesEvicted        int64 `bson:"modified pages evicted"`
	UnmodifiedPagesEvicted      int64 `bson:"unmodified pages evicted"`
	PagesEvictedAppThread       int64 `bson:"pages evicted by application threads"`
	PagesEvictedExceededMax     int64 `bson:"pages evicted because they exceeded the in-memory maximum"`
}

type ssWTConc struct {
	Read  *ssWTTicket `bson:"read"`
	Write *ssWTTicket `bson:"write"`
}

type ssWTTicket struct {
	Out          int64 `bson:"out"`
	Available    int64 `bson:"available"`
	TotalTickets int64 `bson:"totalTickets"`
}

type ssWTSess struct {
	CurrentlyActive      int64 `bson:"currently active"`
	CursorsCurrentlyOpen int64 `bson:"cursors currently open"`
}

type ssWTTxn struct {
	Begins                 int64 `bson:"transaction begins"`
	Checkpoints            int64 `bson:"transaction checkpoints"`
	CheckpointRunning      int64 `bson:"transaction checkpoint currently running"`
	Committed              int64 `bson:"transactions committed"`
	RolledBack             int64 `bson:"transactions rolled back"`
}

type ssWTBlkMgr struct {
	BytesRead    int64 `bson:"bytes read"`
	BytesWritten int64 `bson:"bytes written"`
	BlocksRead   int64 `bson:"blocks read"`
	BlocksWritten int64 `bson:"blocks written"`
}

type ssWTLog struct {
	BytesPayload int64 `bson:"log bytes of payload data"`
	BytesWritten int64 `bson:"log bytes written"`
	SyncOps      int64 `bson:"log sync operations"`
	WriteOps     int64 `bson:"log write operations"`
}

type ssMetrics struct {
	Cursor        *ssMetricsCursor    `bson:"cursor"`
	Document      *ssMetricsDoc       `bson:"document"`
	Operation     *ssMetricsOp        `bson:"operation"`
	QueryExecutor *ssMetricsQExec     `bson:"queryExecutor"`
	Record        *ssMetricsRecord    `bson:"record"`
	Repl          *ssMetricsRepl      `bson:"repl"`
	TTL           *ssMetricsTTL       `bson:"ttl"`
}

type ssMetricsCursor struct {
	Open     *ssMetricsCursorOpen `bson:"open"`
	TimedOut int64                `bson:"timedOut"`
}

type ssMetricsCursorOpen struct {
	MultiTarget  int64 `bson:"multiTarget"`
	SingleTarget int64 `bson:"singleTarget"`
	Pinned       int64 `bson:"pinned"`
	Total        int64 `bson:"total"`
	NoTimeout    int64 `bson:"noTimeout"`
}

type ssMetricsDoc struct {
	Deleted  int64 `bson:"deleted"`
	Inserted int64 `bson:"inserted"`
	Returned int64 `bson:"returned"`
	Updated  int64 `bson:"updated"`
}

type ssMetricsOp struct {
	ScanAndOrder   int64 `bson:"scanAndOrder"`
	WriteConflicts int64 `bson:"writeConflicts"`
}

type ssMetricsQExec struct {
	Scanned         int64              `bson:"scanned"`
	ScannedObjects  int64              `bson:"scannedObjects"`
	CollectionScans *ssCollectionScans `bson:"collectionScans"`
}

type ssCollectionScans struct {
	NonTailable int64 `bson:"nonTailable"`
	Total       int64 `bson:"total"`
}

type ssMetricsRecord struct {
	Moves int64 `bson:"moves"`
}

type ssMetricsRepl struct {
	Apply   *ssMetricsReplApply   `bson:"apply"`
	Buffer  *ssMetricsReplBuffer  `bson:"buffer"`
	Network *ssMetricsReplNetwork `bson:"network"`
}

type ssMetricsReplApply struct {
	Ops int64 `bson:"ops"`
}

type ssMetricsReplBuffer struct {
	Count        int64 `bson:"count"`
	MaxSizeBytes int64 `bson:"maxSizeBytes"`
	SizeBytes    int64 `bson:"sizeBytes"`
}

type ssMetricsReplNetwork struct {
	Bytes          int64 `bson:"bytes"`
	Ops            int64 `bson:"ops"`
	ReadersCreated int64 `bson:"readersCreated"`
}

type ssMetricsTTL struct {
	DeletedDocuments int64 `bson:"deletedDocuments"`
	Passes           int64 `bson:"passes"`
}

type ssFlowControl struct {
	Enabled             bool  `bson:"enabled"`
	TargetRateLimit     int64 `bson:"targetRateLimit"`
	TimeAcquiringMicros int64 `bson:"timeAcquiringMicros"`
	IsLagged            bool  `bson:"isLagged"`
	IsLaggedCount       int64 `bson:"isLaggedCount"`
}

// ─────────────────────────────────────────────────────────────────────────────
// ServerStatusCollector
// ─────────────────────────────────────────────────────────────────────────────

// ServerStatusCollector scrapes db.serverStatus() and exposes 60+ metrics.
type ServerStatusCollector struct {
	db      *mongo.Database
	timeout time.Duration

	// Uptime
	descUptime *prometheus.Desc

	// Asserts
	descAsserts *prometheus.Desc

	// Connections
	descConnsCurrentTotal    *prometheus.Desc
	descConnsAvailable       *prometheus.Desc
	descConnsTotalCreated    *prometheus.Desc
	descConnsActive          *prometheus.Desc
	descConnsAwaitingTopoChg *prometheus.Desc

	// Global lock queues / active clients
	descGLockQueue   *prometheus.Desc
	descGLockClients *prometheus.Desc

	// Memory
	descMemResident *prometheus.Desc
	descMemVirtual  *prometheus.Desc

	// Network
	descNetBytesIn    *prometheus.Desc
	descNetBytesOut   *prometheus.Desc
	descNetNumReqs    *prometheus.Desc
	descNetSlowDNS    *prometheus.Desc
	descNetSlowSSL    *prometheus.Desc

	// OpCounters
	descOpCounters     *prometheus.Desc
	descOpCountersRepl *prometheus.Desc

	// OpLatencies (cumulative microseconds)
	descOpLatencyTotal *prometheus.Desc
	descOpLatencyOps   *prometheus.Desc

	// Transactions
	descTxnCurrent *prometheus.Desc
	descTxnTotal   *prometheus.Desc

	// WiredTiger – cache
	descWTCacheBytes       *prometheus.Desc
	descWTCacheBytesIO     *prometheus.Desc
	descWTCacheMax         *prometheus.Desc
	descWTCachePages       *prometheus.Desc
	descWTCachePagesIO     *prometheus.Desc
	descWTCacheEvicted     *prometheus.Desc

	// WiredTiger – concurrent transactions
	descWTConcOut       *prometheus.Desc
	descWTConcAvail     *prometheus.Desc
	descWTConcTotal     *prometheus.Desc

	// WiredTiger – session
	descWTSessActive  *prometheus.Desc
	descWTSessCursors *prometheus.Desc

	// WiredTiger – transactions
	descWTTxnBegins       *prometheus.Desc
	descWTTxnCheckpoints  *prometheus.Desc
	descWTTxnCkptRunning  *prometheus.Desc
	descWTTxnCommitted    *prometheus.Desc
	descWTTxnRolledBack   *prometheus.Desc

	// WiredTiger – block manager
	descWTBlkBytes  *prometheus.Desc
	descWTBlkBlocks *prometheus.Desc

	// WiredTiger – log
	descWTLogBytes *prometheus.Desc
	descWTLogOps   *prometheus.Desc

	// Metrics – cursor
	descMetricsCursorOpen    *prometheus.Desc
	descMetricsCursorTimedOut *prometheus.Desc

	// Metrics – document
	descMetricsDoc *prometheus.Desc

	// Metrics – operation
	descMetricsOpScanAndOrder   *prometheus.Desc
	descMetricsOpWriteConflicts *prometheus.Desc

	// Metrics – query executor
	descMetricsQExecScanned    *prometheus.Desc
	descMetricsQExecScannedObj *prometheus.Desc
	descMetricsCollScans       *prometheus.Desc

	// Metrics – record
	descMetricsRecordMoves *prometheus.Desc

	// Metrics – replication network
	descMetricsReplNetBytes   *prometheus.Desc
	descMetricsReplNetOps     *prometheus.Desc
	descMetricsReplNetReaders *prometheus.Desc
	descMetricsReplBufCount   *prometheus.Desc
	descMetricsReplBufSz      *prometheus.Desc
	descMetricsReplBufMaxSz   *prometheus.Desc
	descMetricsReplApplyOps   *prometheus.Desc

	// Metrics – TTL
	descMetricsTTLDeleted *prometheus.Desc
	descMetricsTTLPasses  *prometheus.Desc

	// Flow control
	descFlowCtrlTargetRate  *prometheus.Desc
	descFlowCtrlAcquireMicros *prometheus.Desc
	descFlowCtrlIsLagged    *prometheus.Desc
}

// NewServerStatusCollector constructs a ready-to-use collector.
func NewServerStatusCollector(db *mongo.Database, timeout time.Duration) *ServerStatusCollector {
	const ns = "mongodb"
	labels := []string{}
	return &ServerStatusCollector{
		db:      db,
		timeout: timeout,

		descUptime: prometheus.NewDesc(ns+"_uptime_seconds",
			"Number of seconds since the MongoDB process started.", labels, nil),

		// Asserts
		descAsserts: prometheus.NewDesc(ns+"_asserts_total",
			"Cumulative assert counts by type (regular, warning, msg, user, rollovers).",
			[]string{"type"}, nil),

		// Connections
		descConnsCurrentTotal: prometheus.NewDesc(ns+"_connections_current",
			"Number of connections currently open.", labels, nil),
		descConnsAvailable: prometheus.NewDesc(ns+"_connections_available",
			"Number of unused connections available.", labels, nil),
		descConnsTotalCreated: prometheus.NewDesc(ns+"_connections_created_total",
			"Total connections created since process start.", labels, nil),
		descConnsActive: prometheus.NewDesc(ns+"_connections_active",
			"Number of active connections performing operations.", labels, nil),
		descConnsAwaitingTopoChg: prometheus.NewDesc(ns+"_connections_awaiting_topology_changes",
			"Connections waiting on topology change notifications.", labels, nil),

		// Global lock
		descGLockQueue: prometheus.NewDesc(ns+"_global_lock_current_queue",
			"Number of operations queued waiting for a lock.", []string{"type"}, nil),
		descGLockClients: prometheus.NewDesc(ns+"_global_lock_active_clients",
			"Number of clients actively using a lock.", []string{"type"}, nil),

		// Memory (converted to bytes)
		descMemResident: prometheus.NewDesc(ns+"_mem_resident_bytes",
			"Physical memory used by the mongod process in bytes.", labels, nil),
		descMemVirtual: prometheus.NewDesc(ns+"_mem_virtual_bytes",
			"Virtual memory used by the mongod process in bytes.", labels, nil),

		// Network
		descNetBytesIn: prometheus.NewDesc(ns+"_network_bytes_in_total",
			"Total bytes received over the network.", labels, nil),
		descNetBytesOut: prometheus.NewDesc(ns+"_network_bytes_out_total",
			"Total bytes sent over the network.", labels, nil),
		descNetNumReqs: prometheus.NewDesc(ns+"_network_requests_total",
			"Total distinct requests received.", labels, nil),
		descNetSlowDNS: prometheus.NewDesc(ns+"_network_slow_dns_operations_total",
			"Total slow DNS operations.", labels, nil),
		descNetSlowSSL: prometheus.NewDesc(ns+"_network_slow_ssl_operations_total",
			"Total slow SSL operations.", labels, nil),

		// OpCounters
		descOpCounters: prometheus.NewDesc(ns+"_opcounters_total",
			"Cumulative operation counts since process start.", []string{"type"}, nil),
		descOpCountersRepl: prometheus.NewDesc(ns+"_opcounters_repl_total",
			"Cumulative replicated operation counts since process start.", []string{"type"}, nil),

		// OpLatencies (microseconds cumulative)
		descOpLatencyTotal: prometheus.NewDesc(ns+"_op_latency_micros_total",
			"Cumulative latency in microseconds for operations by type.", []string{"type"}, nil),
		descOpLatencyOps: prometheus.NewDesc(ns+"_op_latency_ops_total",
			"Cumulative operation count for latency tracking by type.", []string{"type"}, nil),

		// Transactions
		descTxnCurrent: prometheus.NewDesc(ns+"_transactions_current",
			"Current multi-document transactions by state.", []string{"state"}, nil),
		descTxnTotal: prometheus.NewDesc(ns+"_transactions_total",
			"Cumulative multi-document transaction counts by outcome.", []string{"state"}, nil),

		// WT Cache (bytes)
		descWTCacheBytes: prometheus.NewDesc(ns+"_wiredtiger_cache_bytes",
			"WiredTiger cache usage in bytes.", []string{"type"}, nil),
		descWTCacheBytesIO: prometheus.NewDesc(ns+"_wiredtiger_cache_io_bytes_total",
			"WiredTiger cache I/O bytes cumulative.", []string{"direction"}, nil),
		descWTCacheMax: prometheus.NewDesc(ns+"_wiredtiger_cache_max_bytes",
			"Maximum WiredTiger cache size configured in bytes.", labels, nil),
		descWTCachePages: prometheus.NewDesc(ns+"_wiredtiger_cache_pages",
			"WiredTiger cache page count.", []string{"type"}, nil),
		descWTCachePagesIO: prometheus.NewDesc(ns+"_wiredtiger_cache_io_pages_total",
			"WiredTiger cache I/O pages cumulative.", []string{"direction"}, nil),
		descWTCacheEvicted: prometheus.NewDesc(ns+"_wiredtiger_cache_evicted_pages_total",
			"WiredTiger pages evicted from cache.", []string{"type"}, nil),

		// WT concurrent transactions
		descWTConcOut: prometheus.NewDesc(ns+"_wiredtiger_concurrent_transactions_out",
			"WiredTiger tickets in use.", []string{"type"}, nil),
		descWTConcAvail: prometheus.NewDesc(ns+"_wiredtiger_concurrent_transactions_available",
			"WiredTiger tickets available.", []string{"type"}, nil),
		descWTConcTotal: prometheus.NewDesc(ns+"_wiredtiger_concurrent_transactions_total_tickets",
			"WiredTiger total tickets.", []string{"type"}, nil),

		// WT session
		descWTSessActive: prometheus.NewDesc(ns+"_wiredtiger_session_active",
			"Currently active WiredTiger sessions.", labels, nil),
		descWTSessCursors: prometheus.NewDesc(ns+"_wiredtiger_session_cursors_open",
			"Currently open WiredTiger cursors.", labels, nil),

		// WT transactions
		descWTTxnBegins: prometheus.NewDesc(ns+"_wiredtiger_transactions_begins_total",
			"Cumulative WiredTiger transaction begins.", labels, nil),
		descWTTxnCheckpoints: prometheus.NewDesc(ns+"_wiredtiger_transactions_checkpoints_total",
			"Cumulative WiredTiger checkpoints.", labels, nil),
		descWTTxnCkptRunning: prometheus.NewDesc(ns+"_wiredtiger_transactions_checkpoint_running",
			"1 if a checkpoint is currently running.", labels, nil),
		descWTTxnCommitted: prometheus.NewDesc(ns+"_wiredtiger_transactions_committed_total",
			"Cumulative WiredTiger commits.", labels, nil),
		descWTTxnRolledBack: prometheus.NewDesc(ns+"_wiredtiger_transactions_rolled_back_total",
			"Cumulative WiredTiger rollbacks.", labels, nil),

		// WT block manager
		descWTBlkBytes: prometheus.NewDesc(ns+"_wiredtiger_block_manager_bytes_total",
			"WiredTiger block manager bytes.", []string{"direction"}, nil),
		descWTBlkBlocks: prometheus.NewDesc(ns+"_wiredtiger_block_manager_blocks_total",
			"WiredTiger block manager blocks.", []string{"direction"}, nil),

		// WT log
		descWTLogBytes: prometheus.NewDesc(ns+"_wiredtiger_log_bytes_total",
			"WiredTiger log bytes.", []string{"type"}, nil),
		descWTLogOps: prometheus.NewDesc(ns+"_wiredtiger_log_operations_total",
			"WiredTiger log operations.", []string{"type"}, nil),

		// Cursor metrics
		descMetricsCursorOpen: prometheus.NewDesc(ns+"_metrics_cursor_open",
			"Number of cursors open by state.", []string{"state"}, nil),
		descMetricsCursorTimedOut: prometheus.NewDesc(ns+"_metrics_cursor_timed_out_total",
			"Cumulative cursors timed out.", labels, nil),

		// Document metrics
		descMetricsDoc: prometheus.NewDesc(ns+"_metrics_document_total",
			"Cumulative document operation counts.", []string{"state"}, nil),

		// Operation metrics
		descMetricsOpScanAndOrder: prometheus.NewDesc(ns+"_metrics_operation_scan_and_order_total",
			"Cumulative in-memory sorts required.", labels, nil),
		descMetricsOpWriteConflicts: prometheus.NewDesc(ns+"_metrics_operation_write_conflicts_total",
			"Cumulative write conflicts.", labels, nil),

		// Query executor
		descMetricsQExecScanned: prometheus.NewDesc(ns+"_metrics_query_executor_scanned_total",
			"Cumulative index entries scanned.", labels, nil),
		descMetricsQExecScannedObj: prometheus.NewDesc(ns+"_metrics_query_executor_scanned_objects_total",
			"Cumulative documents scanned.", labels, nil),
		descMetricsCollScans: prometheus.NewDesc(ns+"_metrics_collection_scans_total",
			"Cumulative collection scans.", []string{"type"}, nil),

		// Record
		descMetricsRecordMoves: prometheus.NewDesc(ns+"_metrics_record_moves_total",
			"Cumulative record moves (MMAPv1).", labels, nil),

		// Replication network metrics
		descMetricsReplNetBytes: prometheus.NewDesc(ns+"_metrics_repl_network_bytes_total",
			"Cumulative bytes read during replication.", labels, nil),
		descMetricsReplNetOps: prometheus.NewDesc(ns+"_metrics_repl_network_ops_total",
			"Cumulative replication network operations.", labels, nil),
		descMetricsReplNetReaders: prometheus.NewDesc(ns+"_metrics_repl_network_readers_created_total",
			"Cumulative oplog readers created.", labels, nil),
		descMetricsReplBufCount: prometheus.NewDesc(ns+"_metrics_repl_buffer_count",
			"Ops in the replication buffer.", labels, nil),
		descMetricsReplBufSz: prometheus.NewDesc(ns+"_metrics_repl_buffer_size_bytes",
			"Current replication buffer size in bytes.", labels, nil),
		descMetricsReplBufMaxSz: prometheus.NewDesc(ns+"_metrics_repl_buffer_max_size_bytes",
			"Max replication buffer size in bytes.", labels, nil),
		descMetricsReplApplyOps: prometheus.NewDesc(ns+"_metrics_repl_apply_ops_total",
			"Cumulative replicated operations applied.", labels, nil),

		// TTL
		descMetricsTTLDeleted: prometheus.NewDesc(ns+"_metrics_ttl_deleted_documents_total",
			"Cumulative documents deleted by TTL monitor.", labels, nil),
		descMetricsTTLPasses: prometheus.NewDesc(ns+"_metrics_ttl_passes_total",
			"Cumulative TTL monitor passes.", labels, nil),

		// Flow control
		descFlowCtrlTargetRate: prometheus.NewDesc(ns+"_flow_control_target_rate_limit",
			"Flow control target ticket rate limit.", labels, nil),
		descFlowCtrlAcquireMicros: prometheus.NewDesc(ns+"_flow_control_time_acquiring_micros_total",
			"Cumulative microseconds spent acquiring flow control tickets.", labels, nil),
		descFlowCtrlIsLagged: prometheus.NewDesc(ns+"_flow_control_is_lagged",
			"1 if flow control is currently throttling due to replication lag.", labels, nil),
	}
}

// Describe implements prometheus.Collector.
func (c *ServerStatusCollector) Describe(ch chan<- *prometheus.Desc) {
	descs := []*prometheus.Desc{
		c.descUptime,
		c.descAsserts,
		c.descConnsCurrentTotal, c.descConnsAvailable, c.descConnsTotalCreated,
		c.descConnsActive, c.descConnsAwaitingTopoChg,
		c.descGLockQueue, c.descGLockClients,
		c.descMemResident, c.descMemVirtual,
		c.descNetBytesIn, c.descNetBytesOut, c.descNetNumReqs,
		c.descNetSlowDNS, c.descNetSlowSSL,
		c.descOpCounters, c.descOpCountersRepl,
		c.descOpLatencyTotal, c.descOpLatencyOps,
		c.descTxnCurrent, c.descTxnTotal,
		c.descWTCacheBytes, c.descWTCacheBytesIO, c.descWTCacheMax,
		c.descWTCachePages, c.descWTCachePagesIO, c.descWTCacheEvicted,
		c.descWTConcOut, c.descWTConcAvail, c.descWTConcTotal,
		c.descWTSessActive, c.descWTSessCursors,
		c.descWTTxnBegins, c.descWTTxnCheckpoints, c.descWTTxnCkptRunning,
		c.descWTTxnCommitted, c.descWTTxnRolledBack,
		c.descWTBlkBytes, c.descWTBlkBlocks,
		c.descWTLogBytes, c.descWTLogOps,
		c.descMetricsCursorOpen, c.descMetricsCursorTimedOut,
		c.descMetricsDoc,
		c.descMetricsOpScanAndOrder, c.descMetricsOpWriteConflicts,
		c.descMetricsQExecScanned, c.descMetricsQExecScannedObj, c.descMetricsCollScans,
		c.descMetricsRecordMoves,
		c.descMetricsReplNetBytes, c.descMetricsReplNetOps, c.descMetricsReplNetReaders,
		c.descMetricsReplBufCount, c.descMetricsReplBufSz, c.descMetricsReplBufMaxSz,
		c.descMetricsReplApplyOps,
		c.descMetricsTTLDeleted, c.descMetricsTTLPasses,
		c.descFlowCtrlTargetRate, c.descFlowCtrlAcquireMicros, c.descFlowCtrlIsLagged,
	}
	for _, d := range descs {
		ch <- d
	}
}

// Collect implements prometheus.Collector.
func (c *ServerStatusCollector) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), c.timeout)
	defer cancel()

	var ss serverStatus
	if err := c.db.RunCommand(ctx, bson.D{{Key: "serverStatus", Value: 1}}).Decode(&ss); err != nil {
		slog.Error("serverStatus failed", "error", err)
		return
	}

	g := func(d *prometheus.Desc, v float64, lv ...string) {
		ch <- prometheus.MustNewConstMetric(d, prometheus.GaugeValue, v, lv...)
	}
	cnt := func(d *prometheus.Desc, v float64, lv ...string) {
		ch <- prometheus.MustNewConstMetric(d, prometheus.CounterValue, v, lv...)
	}

	// ── Uptime ────────────────────────────────────────────────────────────────
	g(c.descUptime, ss.Uptime)

	// ── Asserts ───────────────────────────────────────────────────────────────
	if ss.Asserts != nil {
		cnt(c.descAsserts, float64(ss.Asserts.Regular), "regular")
		cnt(c.descAsserts, float64(ss.Asserts.Warning), "warning")
		cnt(c.descAsserts, float64(ss.Asserts.Msg), "msg")
		cnt(c.descAsserts, float64(ss.Asserts.User), "user")
		cnt(c.descAsserts, float64(ss.Asserts.Rollovers), "rollovers")
	}

	// ── Connections ───────────────────────────────────────────────────────────
	if ss.Connections != nil {
		conn := ss.Connections
		g(c.descConnsCurrentTotal, float64(conn.Current))
		g(c.descConnsAvailable, float64(conn.Available))
		cnt(c.descConnsTotalCreated, float64(conn.TotalCreated))
		g(c.descConnsActive, float64(conn.Active))
		g(c.descConnsAwaitingTopoChg, float64(conn.AwaitingTopologyChanges))
	}

	// ── Global lock ───────────────────────────────────────────────────────────
	if gl := ss.GlobalLock; gl != nil {
		if gl.CurrentQueue != nil {
			g(c.descGLockQueue, float64(gl.CurrentQueue.Readers), "readers")
			g(c.descGLockQueue, float64(gl.CurrentQueue.Writers), "writers")
		}
		if gl.ActiveClients != nil {
			g(c.descGLockClients, float64(gl.ActiveClients.Readers), "readers")
			g(c.descGLockClients, float64(gl.ActiveClients.Writers), "writers")
		}
	}

	// ── Memory (MiB → bytes) ─────────────────────────────────────────────────
	if ss.Mem != nil {
		g(c.descMemResident, float64(ss.Mem.Resident)*1024*1024)
		g(c.descMemVirtual, float64(ss.Mem.Virtual)*1024*1024)
	}

	// ── Network ───────────────────────────────────────────────────────────────
	if n := ss.Network; n != nil {
		cnt(c.descNetBytesIn, float64(n.BytesIn))
		cnt(c.descNetBytesOut, float64(n.BytesOut))
		cnt(c.descNetNumReqs, float64(n.NumRequests))
		cnt(c.descNetSlowDNS, float64(n.NumSlowDNSOperations))
		cnt(c.descNetSlowSSL, float64(n.NumSlowSSLOperations))
	}

	// ── OpCounters ────────────────────────────────────────────────────────────
	emitOpCounters := func(desc *prometheus.Desc, op *ssOpCounters) {
		if op == nil {
			return
		}
		cnt(desc, float64(op.Insert), "insert")
		cnt(desc, float64(op.Query), "query")
		cnt(desc, float64(op.Update), "update")
		cnt(desc, float64(op.Delete), "delete")
		cnt(desc, float64(op.GetMore), "getmore")
		cnt(desc, float64(op.Command), "command")
	}
	emitOpCounters(c.descOpCounters, ss.OpCounters)
	emitOpCounters(c.descOpCountersRepl, ss.OpCountersR)

	// ── OpLatencies ───────────────────────────────────────────────────────────
	if ol := ss.OpLatencies; ol != nil {
		emitLatency := func(typ string, l *ssOpLatency) {
			if l == nil {
				return
			}
			cnt(c.descOpLatencyTotal, float64(l.Latency), typ)
			cnt(c.descOpLatencyOps, float64(l.Ops), typ)
		}
		emitLatency("reads", ol.Reads)
		emitLatency("writes", ol.Writes)
		emitLatency("commands", ol.Commands)
		emitLatency("transactions", ol.Transactions)
	}

	// ── Transactions ──────────────────────────────────────────────────────────
	if t := ss.Transactions; t != nil {
		g(c.descTxnCurrent, float64(t.CurrentActive), "active")
		g(c.descTxnCurrent, float64(t.CurrentInactive), "inactive")
		g(c.descTxnCurrent, float64(t.CurrentOpen), "open")
		g(c.descTxnCurrent, float64(t.CurrentPrepared), "prepared")
		cnt(c.descTxnTotal, float64(t.TotalCommitted), "committed")
		cnt(c.descTxnTotal, float64(t.TotalAborted), "aborted")
		cnt(c.descTxnTotal, float64(t.TotalStarted), "started")
	}

	// ── WiredTiger ────────────────────────────────────────────────────────────
	if wt := ss.WiredTiger; wt != nil {
		if ca := wt.Cache; ca != nil {
			g(c.descWTCacheBytes, float64(ca.BytesCurrentlyInCache), "current")
			g(c.descWTCacheBytes, float64(ca.TrackedDirtyBytesInCache), "dirty")
			g(c.descWTCacheMax, float64(ca.MaximumBytesConfigured))
			cnt(c.descWTCacheBytesIO, float64(ca.BytesReadIntoCache), "read")
			cnt(c.descWTCacheBytesIO, float64(ca.BytesWrittenFromCache), "written")
			g(c.descWTCachePages, float64(ca.PagesCurrentlyHeldInCache), "current")
			cnt(c.descWTCachePagesIO, float64(ca.PagesReadIntoCache), "read")
			cnt(c.descWTCachePagesIO, float64(ca.PagesWrittenFromCache), "written")
			cnt(c.descWTCacheEvicted, float64(ca.ModifiedPagesEvicted), "modified")
			cnt(c.descWTCacheEvicted, float64(ca.UnmodifiedPagesEvicted), "unmodified")
			cnt(c.descWTCacheEvicted, float64(ca.PagesEvictedAppThread), "app_thread")
			cnt(c.descWTCacheEvicted, float64(ca.PagesEvictedExceededMax), "exceeded_max")
		}
		if co := wt.ConcurrentTransactions; co != nil {
			if co.Read != nil {
				g(c.descWTConcOut, float64(co.Read.Out), "read")
				g(c.descWTConcAvail, float64(co.Read.Available), "read")
				g(c.descWTConcTotal, float64(co.Read.TotalTickets), "read")
			}
			if co.Write != nil {
				g(c.descWTConcOut, float64(co.Write.Out), "write")
				g(c.descWTConcAvail, float64(co.Write.Available), "write")
				g(c.descWTConcTotal, float64(co.Write.TotalTickets), "write")
			}
		}
		if se := wt.Session; se != nil {
			g(c.descWTSessActive, float64(se.CurrentlyActive))
			g(c.descWTSessCursors, float64(se.CursorsCurrentlyOpen))
		}
		if tx := wt.Transaction; tx != nil {
			cnt(c.descWTTxnBegins, float64(tx.Begins))
			cnt(c.descWTTxnCheckpoints, float64(tx.Checkpoints))
			g(c.descWTTxnCkptRunning, float64(tx.CheckpointRunning))
			cnt(c.descWTTxnCommitted, float64(tx.Committed))
			cnt(c.descWTTxnRolledBack, float64(tx.RolledBack))
		}
		if bm := wt.BlockManager; bm != nil {
			cnt(c.descWTBlkBytes, float64(bm.BytesRead), "read")
			cnt(c.descWTBlkBytes, float64(bm.BytesWritten), "written")
			cnt(c.descWTBlkBlocks, float64(bm.BlocksRead), "read")
			cnt(c.descWTBlkBlocks, float64(bm.BlocksWritten), "written")
		}
		if lg := wt.Log; lg != nil {
			cnt(c.descWTLogBytes, float64(lg.BytesPayload), "payload")
			cnt(c.descWTLogBytes, float64(lg.BytesWritten), "written")
			cnt(c.descWTLogOps, float64(lg.SyncOps), "sync")
			cnt(c.descWTLogOps, float64(lg.WriteOps), "write")
		}
	}

	// ── metrics.* ────────────────────────────────────────────────────────────
	if m := ss.Metrics; m != nil {
		if cu := m.Cursor; cu != nil {
			if cu.Open != nil {
				g(c.descMetricsCursorOpen, float64(cu.Open.Total), "total")
				g(c.descMetricsCursorOpen, float64(cu.Open.Pinned), "pinned")
				g(c.descMetricsCursorOpen, float64(cu.Open.NoTimeout), "no_timeout")
				g(c.descMetricsCursorOpen, float64(cu.Open.MultiTarget), "multi_target")
				g(c.descMetricsCursorOpen, float64(cu.Open.SingleTarget), "single_target")
			}
			cnt(c.descMetricsCursorTimedOut, float64(cu.TimedOut))
		}
		if d := m.Document; d != nil {
			cnt(c.descMetricsDoc, float64(d.Deleted), "deleted")
			cnt(c.descMetricsDoc, float64(d.Inserted), "inserted")
			cnt(c.descMetricsDoc, float64(d.Returned), "returned")
			cnt(c.descMetricsDoc, float64(d.Updated), "updated")
		}
		if op := m.Operation; op != nil {
			cnt(c.descMetricsOpScanAndOrder, float64(op.ScanAndOrder))
			cnt(c.descMetricsOpWriteConflicts, float64(op.WriteConflicts))
		}
		if qe := m.QueryExecutor; qe != nil {
			cnt(c.descMetricsQExecScanned, float64(qe.Scanned))
			cnt(c.descMetricsQExecScannedObj, float64(qe.ScannedObjects))
			if qe.CollectionScans != nil {
				cnt(c.descMetricsCollScans, float64(qe.CollectionScans.Total), "total")
				cnt(c.descMetricsCollScans, float64(qe.CollectionScans.NonTailable), "non_tailable")
			}
		}
		if r := m.Record; r != nil {
			cnt(c.descMetricsRecordMoves, float64(r.Moves))
		}
		if rn := m.Repl; rn != nil {
			if rn.Network != nil {
				cnt(c.descMetricsReplNetBytes, float64(rn.Network.Bytes))
				cnt(c.descMetricsReplNetOps, float64(rn.Network.Ops))
				cnt(c.descMetricsReplNetReaders, float64(rn.Network.ReadersCreated))
			}
			if rn.Buffer != nil {
				g(c.descMetricsReplBufCount, float64(rn.Buffer.Count))
				g(c.descMetricsReplBufSz, float64(rn.Buffer.SizeBytes))
				g(c.descMetricsReplBufMaxSz, float64(rn.Buffer.MaxSizeBytes))
			}
			if rn.Apply != nil {
				cnt(c.descMetricsReplApplyOps, float64(rn.Apply.Ops))
			}
		}
		if t := m.TTL; t != nil {
			cnt(c.descMetricsTTLDeleted, float64(t.DeletedDocuments))
			cnt(c.descMetricsTTLPasses, float64(t.Passes))
		}
	}

	// ── Flow control ──────────────────────────────────────────────────────────
	if fc := ss.FlowControl; fc != nil {
		g(c.descFlowCtrlTargetRate, float64(fc.TargetRateLimit))
		cnt(c.descFlowCtrlAcquireMicros, float64(fc.TimeAcquiringMicros))
		lagged := 0.0
		if fc.IsLagged {
			lagged = 1.0
		}
		g(c.descFlowCtrlIsLagged, lagged)
	}
}
