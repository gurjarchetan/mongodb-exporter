#!/usr/bin/env python3
"""Generate best-in-class MongoDB Grafana dashboard JSON."""
import json, os

DS   = {"type": "prometheus", "uid": "prometheus"}
INST = 'instance=~"$instance"'

# ── Target helpers ─────────────────────────────────────────────────────────────
def tgt(expr, legend, ref):
    return {"datasource": DS, "expr": expr, "legendFormat": legend, "refId": ref}

def tgt_instant(expr, legend, ref):
    return {"datasource": DS, "expr": expr, "instant": True, "legendFormat": legend, "refId": ref}

# ── Field-config helpers ───────────────────────────────────────────────────────
def ts_field_config(unit="short", fill=10, gradient="opacity"):
    return {
        "color": {"mode": "palette-classic"},
        "custom": {
            "axisCenteredZero": False, "axisColorMode": "text",
            "axisPlacement": "auto", "barAlignment": 0, "drawStyle": "line",
            "fillOpacity": fill, "gradientMode": gradient,
            "hideFrom": {"legend": False, "tooltip": False, "viz": False},
            "lineInterpolation": "smooth", "lineWidth": 2, "pointSize": 5,
            "scaleDistribution": {"type": "linear"}, "showPoints": "never",
            "spanNulls": False, "stacking": {"group": "A", "mode": "none"},
            "thresholdsStyle": {"mode": "off"}
        },
        "mappings": [],
        "thresholds": {"mode": "absolute", "steps": [{"color": "green", "value": None}]},
        "unit": unit
    }

def ts_opts(placement="bottom", calcs=None):
    return {
        "legend": {"calcs": calcs or ["lastNotNull", "max", "mean"],
                   "displayMode": "table", "placement": placement, "showLegend": True},
        "tooltip": {"mode": "multi", "sort": "desc"}
    }

# ── ID counter ────────────────────────────────────────────────────────────────
pid = [1]
def nid():
    v = pid[0]; pid[0] += 1; return v

# ── Panel constructors ────────────────────────────────────────────────────────
def stat(title, expr, unit, steps, mappings=None, w=4, x=0, y=0,
         color_mode="value", graph_mode="area", text_mode="auto"):
    return {
        "datasource": DS,
        "fieldConfig": {
            "defaults": {
                "color": {"mode": "thresholds"},
                "mappings": mappings or [],
                "thresholds": {"mode": "absolute", "steps": steps},
                "unit": unit
            },
            "overrides": []
        },
        "gridPos": {"h": 4, "w": w, "x": x, "y": y},
        "id": nid(),
        "options": {
            "colorMode": color_mode, "graphMode": graph_mode,
            "justifyMode": "center", "orientation": "auto",
            "reduceOptions": {"calcs": ["lastNotNull"], "fields": "", "values": False},
            "textMode": text_mode
        },
        "targets": [{"datasource": DS, "expr": expr, "legendFormat": "", "refId": "A"}],
        "title": title, "type": "stat"
    }

def ts(title, targets, unit, w, x, y, h=8, stacking="none", fill=10,
       placement="bottom", calcs=None, bar=False, gradient="opacity", overrides=None):
    fd = ts_field_config(unit, fill, gradient)
    if stacking != "none":
        fd["custom"]["stacking"]["mode"] = stacking
    if bar:
        fd["custom"]["drawStyle"] = "bars"
        fd["custom"]["fillOpacity"] = 80
        fd["custom"]["gradientMode"] = "none"
    return {
        "datasource": DS,
        "fieldConfig": {"defaults": fd, "overrides": overrides or []},
        "gridPos": {"h": h, "w": w, "x": x, "y": y},
        "id": nid(),
        "options": ts_opts(placement, calcs),
        "targets": targets,
        "title": title, "type": "timeseries"
    }

def gauge(title, expr, unit, steps, max_=100, w=4, x=0, y=0, h=8):
    return {
        "datasource": DS,
        "fieldConfig": {
            "defaults": {
                "color": {"mode": "thresholds"}, "mappings": [], "max": max_, "min": 0,
                "thresholds": {"mode": "absolute", "steps": steps}, "unit": unit
            },
            "overrides": []
        },
        "gridPos": {"h": h, "w": w, "x": x, "y": y}, "id": nid(),
        "options": {"minVizHeight": 75, "minVizWidth": 75, "orientation": "auto",
                    "reduceOptions": {"calcs": ["lastNotNull"], "fields": "", "values": False},
                    "showThresholdLabels": False, "showThresholdMarkers": True},
        "targets": [{"datasource": DS, "expr": expr, "legendFormat": "", "refId": "A"}],
        "title": title, "type": "gauge"
    }

def row(title, y):
    return {"collapsed": False, "gridPos": {"h": 1, "w": 24, "x": 0, "y": y}, "id": nid(), "title": title, "type": "row"}

def bargauge(title, targets, unit, steps, w=12, x=0, y=0, h=8, orientation="horizontal"):
    return {
        "datasource": DS,
        "fieldConfig": {
            "defaults": {
                "color": {"mode": "thresholds"},
                "mappings": [],
                "min": 0,
                "thresholds": {"mode": "absolute", "steps": steps},
                "unit": unit
            },
            "overrides": []
        },
        "gridPos": {"h": h, "w": w, "x": x, "y": y},
        "id": nid(),
        "options": {
            "displayMode": "gradient",
            "minVizHeight": 10,
            "minVizWidth": 0,
            "namePlacement": "auto",
            "orientation": orientation,
            "reduceOptions": {"calcs": ["lastNotNull"], "fields": "", "values": False},
            "showUnfilled": True,
            "valueMode": "color"
        },
        "targets": targets,
        "title": title,
        "type": "bargauge"
    }

# ── Value mappings reused for profiler level ──────────────────────────────────
PROFILER_MAPPINGS = [{"options": {
    "0": {"color": "red",     "index": 0, "text": "0  OFF"},
    "1": {"color": "#FF9900", "index": 1, "text": "1  SLOW OPS"},
    "2": {"color": "green",   "index": 2, "text": "2  ALL OPS"}
}, "type": "value"}]

PROFILER_STEPS = [
    {"color": "red",     "value": None},
    {"color": "#FF9900", "value": 1},
    {"color": "green",   "value": 2}
]

panels = []

# ══════════════════════════════════════════════════════════════════════════════
# ROW 0 — STATUS BAR  (y=0)
# ══════════════════════════════════════════════════════════════════════════════
panels.append(stat(
    "MongoDB Status", f'mongodb_up{{{INST}}}', "short",
    [{"color": "red", "value": None}, {"color": "green", "value": 1}],
    mappings=[{"options": {
        "0": {"color": "red",   "index": 0, "text": "DOWN"},
        "1": {"color": "green", "index": 1, "text": "UP"}
    }, "type": "value"}],
    w=3, x=0, y=0, color_mode="background", graph_mode="none", text_mode="value_and_name"
))
panels.append(stat(
    "Uptime", f'mongodb_uptime_seconds{{{INST}}}', "dtdurations",
    [{"color": "blue", "value": None}],
    w=3, x=3, y=0, graph_mode="none"
))
panels.append(stat(
    "Total Ops / s",
    f'sum(rate(mongodb_opcounters_total{{{INST}}}[$__rate_interval]))', "ops",
    [{"color": "green", "value": None}, {"color": "yellow", "value": 5000}, {"color": "red", "value": 20000}],
    w=3, x=6, y=0
))
panels.append(stat(
    "Open Connections", f'mongodb_connections_current{{{INST}}}', "short",
    [{"color": "green", "value": None}, {"color": "yellow", "value": 300}, {"color": "red", "value": 450}],
    w=3, x=9, y=0
))
panels.append(stat(
    "Active Connections", f'mongodb_connections_active{{{INST}}}', "short",
    [{"color": "green", "value": None}, {"color": "yellow", "value": 100}, {"color": "red", "value": 300}],
    w=3, x=12, y=0
))
panels.append(stat(
    "Resident Memory", f'mongodb_mem_resident_bytes{{{INST}}}', "bytes",
    [{"color": "green", "value": None}, {"color": "yellow", "value": 1073741824}, {"color": "red", "value": 4294967296}],
    w=3, x=15, y=0
))
panels.append(stat(
    "WT Cache Used %",
    f'mongodb_wiredtiger_cache_bytes{{{INST},type="current"}} / mongodb_wiredtiger_cache_max_bytes{{{INST}}} * 100',
    "percent",
    [{"color": "green", "value": None}, {"color": "yellow", "value": 70}, {"color": "red", "value": 90}],
    w=3, x=18, y=0, color_mode="background"
))
panels.append(stat(
    "Replication Lag (max)",
    f'max(mongodb_repl_lag_seconds{{{INST}}})', "s",
    [{"color": "green", "value": None}, {"color": "yellow", "value": 10}, {"color": "red", "value": 60}],
    w=3, x=21, y=0, color_mode="background"
))

# ══════════════════════════════════════════════════════════════════════════════
# ROW 1 — OPERATIONS  (y=5)
# ══════════════════════════════════════════════════════════════════════════════
panels.append(row("Operations & Documents", 4))

panels.append(ts("Opcounters — Rate by Op Type", [
    tgt(f'rate(mongodb_opcounters_total{{{INST},type="insert"}}[$__rate_interval])',  "insert",  "A"),
    tgt(f'rate(mongodb_opcounters_total{{{INST},type="query"}}[$__rate_interval])',   "query",   "B"),
    tgt(f'rate(mongodb_opcounters_total{{{INST},type="update"}}[$__rate_interval])',  "update",  "C"),
    tgt(f'rate(mongodb_opcounters_total{{{INST},type="delete"}}[$__rate_interval])',  "delete",  "D"),
    tgt(f'rate(mongodb_opcounters_total{{{INST},type="command"}}[$__rate_interval])', "command", "E"),
    tgt(f'rate(mongodb_opcounters_total{{{INST},type="getmore"}}[$__rate_interval])', "getmore", "F"),
], "ops", 12, 0, 5, h=8, placement="right", calcs=["lastNotNull", "max", "mean"],
   overrides=[
       {"matcher": {"id": "byName", "options": "delete"},
        "properties": [{"id": "color", "value": {"fixedColor": "red", "mode": "fixed"}}]},
       {"matcher": {"id": "byName", "options": "insert"},
        "properties": [{"id": "color", "value": {"fixedColor": "green", "mode": "fixed"}}]},
   ]))

panels.append(ts("Document Operations Rate", [
    tgt(f'rate(mongodb_metrics_document_total{{{INST},state="inserted"}}[$__rate_interval])', "inserted", "A"),
    tgt(f'rate(mongodb_metrics_document_total{{{INST},state="returned"}}[$__rate_interval])', "returned", "B"),
    tgt(f'rate(mongodb_metrics_document_total{{{INST},state="updated"}}[$__rate_interval])',  "updated",  "C"),
    tgt(f'rate(mongodb_metrics_document_total{{{INST},state="deleted"}}[$__rate_interval])',  "deleted",  "D"),
], "short", 12, 12, 5, h=8, placement="right", calcs=["lastNotNull", "max", "mean"]))

# ══════════════════════════════════════════════════════════════════════════════
# ROW 2 — LATENCY  (y=14)
# ══════════════════════════════════════════════════════════════════════════════
panels.append(row("Latency", 13))

panels.append(ts("Read Latency  (µs / op)", [
    tgt(f'rate(mongodb_op_latency_micros_total{{{INST},type="reads"}}[$__rate_interval]) / clamp_min(rate(mongodb_op_latency_ops_total{{{INST},type="reads"}}[$__rate_interval]),0.001)',
        "read µs/op", "A"),
], "µs", 8, 0, 14, h=8, fill=20, gradient="opacity", calcs=["lastNotNull", "max", "mean"],
   overrides=[{"matcher": {"id": "byName", "options": "read µs/op"},
               "properties": [{"id": "color", "value": {"fixedColor": "blue", "mode": "fixed"}}]}]))

panels.append(ts("Write Latency  (µs / op)", [
    tgt(f'rate(mongodb_op_latency_micros_total{{{INST},type="writes"}}[$__rate_interval]) / clamp_min(rate(mongodb_op_latency_ops_total{{{INST},type="writes"}}[$__rate_interval]),0.001)',
        "write µs/op", "A"),
], "µs", 8, 8, 14, h=8, fill=20, calcs=["lastNotNull", "max", "mean"],
   overrides=[{"matcher": {"id": "byName", "options": "write µs/op"},
               "properties": [{"id": "color", "value": {"fixedColor": "orange", "mode": "fixed"}}]}]))

panels.append(ts("Command Latency  (µs / op)", [
    tgt(f'rate(mongodb_op_latency_micros_total{{{INST},type="commands"}}[$__rate_interval]) / clamp_min(rate(mongodb_op_latency_ops_total{{{INST},type="commands"}}[$__rate_interval]),0.001)',
        "command µs/op", "A"),
], "µs", 8, 16, 14, h=8, fill=20, calcs=["lastNotNull", "max", "mean"],
   overrides=[{"matcher": {"id": "byName", "options": "command µs/op"},
               "properties": [{"id": "color", "value": {"fixedColor": "purple", "mode": "fixed"}}]}]))

# ══════════════════════════════════════════════════════════════════════════════
# ROW 3 — CONNECTIONS  (y=23)
# ══════════════════════════════════════════════════════════════════════════════
panels.append(row("Connections & Global Lock", 22))

panels.append(ts("Connection Pool", [
    tgt(f'mongodb_connections_current{{{INST}}}',   "current",   "A"),
    tgt(f'mongodb_connections_available{{{INST}}}', "available", "B"),
    tgt(f'mongodb_connections_active{{{INST}}}',    "active",    "C"),
    tgt(f'rate(mongodb_connections_created_total{{{INST}}}[$__rate_interval])', "new/s", "D"),
], "short", 12, 0, 23))

panels.append(ts("Global Lock — Queue Depth", [
    tgt(f'mongodb_global_lock_current_queue{{{INST},type="readers"}}', "reader queue", "A"),
    tgt(f'mongodb_global_lock_current_queue{{{INST},type="writers"}}', "writer queue", "B"),
], "short", 8, 12, 23))

panels.append(ts("Open Cursors", [
    tgt(f'mongodb_metrics_cursor_open{{{INST},state="total"}}',      "total",       "A"),
    tgt(f'mongodb_metrics_cursor_open{{{INST},state="no_timeout"}}', "no-timeout",  "B"),
    tgt(f'rate(mongodb_metrics_cursor_timed_out_total{{{INST}}}[$__rate_interval])', "timed out/s", "C"),
], "short", 4, 20, 23))

# ══════════════════════════════════════════════════════════════════════════════
# ROW 4 — MEMORY & WIREDTIGER  (y=32)
# ══════════════════════════════════════════════════════════════════════════════
panels.append(row("Memory & WiredTiger Cache", 31))

panels.append(ts("Process Memory", [
    tgt(f'mongodb_mem_resident_bytes{{{INST}}}', "resident", "A"),
    tgt(f'mongodb_mem_virtual_bytes{{{INST}}}',  "virtual",  "B"),
], "bytes", 8, 0, 32))

panels.append(gauge("WT Cache Utilization",
    f'mongodb_wiredtiger_cache_bytes{{{INST},type="current"}} / mongodb_wiredtiger_cache_max_bytes{{{INST}}} * 100',
    "percent",
    [{"color": "green", "value": None}, {"color": "yellow", "value": 70}, {"color": "red", "value": 90}],
    w=4, x=8, y=32, h=8))

panels.append(ts("WT Cache Breakdown", [
    tgt(f'mongodb_wiredtiger_cache_max_bytes{{{INST}}}',            "cache max",   "A"),
    tgt(f'mongodb_wiredtiger_cache_bytes{{{INST},type="current"}}', "cache used",  "B"),
    tgt(f'mongodb_wiredtiger_cache_bytes{{{INST},type="dirty"}}',   "dirty bytes", "C"),
], "bytes", 12, 12, 32))

# ══════════════════════════════════════════════════════════════════════════════
# ROW 5 — WIREDTIGER INTERNALS  (y=41)
# ══════════════════════════════════════════════════════════════════════════════
panels.append(row("WiredTiger Internals", 40))

panels.append(ts("Concurrent Transaction Tickets", [
    tgt(f'mongodb_wiredtiger_concurrent_transactions_out{{{INST},type="read"}}',        "read in-use",     "A"),
    tgt(f'mongodb_wiredtiger_concurrent_transactions_out{{{INST},type="write"}}',       "write in-use",    "B"),
    tgt(f'mongodb_wiredtiger_concurrent_transactions_available{{{INST},type="read"}}',  "read available",  "C"),
    tgt(f'mongodb_wiredtiger_concurrent_transactions_available{{{INST},type="write"}}', "write available", "D"),
], "short", 8, 0, 41))

panels.append(ts("Cache Evictions & Disk I/O", [
    tgt(f'rate(mongodb_wiredtiger_cache_evicted_pages_total{{{INST},type="modified"}}[$__rate_interval])',   "evict modified/s",  "A"),
    tgt(f'rate(mongodb_wiredtiger_cache_evicted_pages_total{{{INST},type="unmodified"}}[$__rate_interval])', "evict clean/s",     "B"),
    tgt(f'rate(mongodb_wiredtiger_cache_io_pages_total{{{INST},direction="read"}}[$__rate_interval])',       "pages from disk/s", "C"),
], "short", 8, 8, 41))

panels.append(ts("Transactions & Checkpoints", [
    tgt(f'rate(mongodb_wiredtiger_transactions_committed_total{{{INST}}}[$__rate_interval])',   "committed/s",    "A"),
    tgt(f'rate(mongodb_wiredtiger_transactions_rolled_back_total{{{INST}}}[$__rate_interval])', "rolled back/s",  "B"),
    tgt(f'rate(mongodb_wiredtiger_transactions_checkpoints_total{{{INST}}}[$__rate_interval])', "checkpoints/s",  "C"),
], "short", 8, 16, 41))

# ══════════════════════════════════════════════════════════════════════════════
# ROW 6 — NETWORK  (y=50)
# ══════════════════════════════════════════════════════════════════════════════
panels.append(row("Network", 49))

panels.append(ts("Network Throughput", [
    tgt(f'rate(mongodb_network_bytes_in_total{{{INST}}}[$__rate_interval])',  "bytes in/s",  "A"),
    tgt(f'rate(mongodb_network_bytes_out_total{{{INST}}}[$__rate_interval])', "bytes out/s", "B"),
], "Bps", 12, 0, 50))

panels.append(ts("Network Requests / s", [
    tgt(f'rate(mongodb_network_requests_total{{{INST}}}[$__rate_interval])', "requests/s", "A"),
], "reqps", 12, 12, 50))

# ══════════════════════════════════════════════════════════════════════════════
# ROW 7 — REPLICATION  (y=59)
# ══════════════════════════════════════════════════════════════════════════════
panels.append(row("Replication", 58))

panels.append(stat(
    "Oplog Window", f'mongodb_oplog_time_diff_seconds{{{INST}}}', "dtdurations",
    [{"color": "green", "value": None}, {"color": "yellow", "value": 3600}, {"color": "red", "value": 86400}],
    w=4, x=0, y=59, graph_mode="none"
))
panels.append(gauge(
    "Oplog Used %",
    f'mongodb_oplog_used_bytes{{{INST}}} / mongodb_oplog_max_size_bytes{{{INST}}} * 100',
    "percent",
    [{"color": "green", "value": None}, {"color": "yellow", "value": 60}, {"color": "red", "value": 80}],
    w=4, x=4, y=59, h=8
))
panels.append(stat(
    "Oplog Used", f'mongodb_oplog_used_bytes{{{INST}}}', "bytes",
    [{"color": "blue", "value": None}], w=4, x=8, y=59, graph_mode="none"
))
panels.append(stat(
    "Apply Ops / s",
    f'rate(mongodb_metrics_repl_apply_ops_total{{{INST}}}[$__rate_interval])', "ops",
    [{"color": "blue", "value": None}], w=4, x=12, y=59
))

# Replication lag timeseries (right panel at y=59)
panels.append(ts("Replication Lag per Member", [
    tgt(f'mongodb_repl_lag_seconds{{{INST}}}', "{{member}}", "A"),
], "s", 8, 16, 59, h=4, calcs=["lastNotNull", "max"]))

# Apply buffer (left panel at y=63)
panels.append(ts("Apply Buffer", [
    tgt(f'mongodb_metrics_repl_buffer_size_bytes{{{INST}}}',     "used",    "A"),
    tgt(f'mongodb_metrics_repl_buffer_max_size_bytes{{{INST}}}', "maximum", "B"),
], "bytes", 16, 0, 63, h=4, placement="right", calcs=["lastNotNull"]))

# Replica Set members table
panels.append({
    "datasource": DS,
    "fieldConfig": {
        "defaults": {
            "color": {"mode": "thresholds"},
            "custom": {"align": "left", "cellOptions": {"type": "auto"},
                       "filterable": True, "inspect": False},
            "mappings": [],
            "thresholds": {"mode": "absolute", "steps": [{"color": "green", "value": None}]}
        },
        "overrides": [
            {"matcher": {"id": "byName", "options": "Health"}, "properties": [
                {"id": "mappings", "value": [{"options": {
                    "0": {"color": "red",   "index": 0, "text": "DOWN"},
                    "1": {"color": "green", "index": 1, "text": "UP"}
                }, "type": "value"}]},
                {"id": "custom.cellOptions", "value": {"type": "color-background", "mode": "gradient"}},
                {"id": "custom.width", "value": 100}
            ]},
            {"matcher": {"id": "byName", "options": "Lag (s)"}, "properties": [
                {"id": "unit", "value": "s"},
                {"id": "custom.cellOptions", "value": {"type": "color-background", "mode": "gradient"}},
                {"id": "thresholds", "value": {"mode": "absolute", "steps": [
                    {"color": "green", "value": None},
                    {"color": "yellow", "value": 5},
                    {"color": "red", "value": 30}
                ]}},
                {"id": "custom.width", "value": 100}
            ]},
            {"matcher": {"id": "byName", "options": "Uptime"}, "properties": [
                {"id": "unit", "value": "dtdurations"},
                {"id": "custom.width", "value": 130}
            ]},
            {"matcher": {"id": "byName", "options": "Member"}, "properties": [
                {"id": "custom.width", "value": 200}
            ]}
        ]
    },
    "gridPos": {"h": 8, "w": 8, "x": 16, "y": 63},
    "id": nid(),
    "options": {
        "cellHeight": "sm",
        "footer": {"countRows": False, "fields": "", "reducer": ["sum"], "show": False},
        "showHeader": True
    },
    "targets": [
        tgt_instant(f'mongodb_repl_member_health{{{INST}}}',         "__auto", "A"),
        tgt_instant(f'mongodb_repl_lag_seconds{{{INST}}}',           "__auto", "B"),
        tgt_instant(f'mongodb_repl_member_uptime_seconds{{{INST}}}', "__auto", "C"),
    ],
    "title": "Replica Set Members",
    "transformations": [
        {"id": "merge", "options": {}},
        {"id": "organize", "options": {
            "excludeByName": {"Time": True, "instance": True, "job": True},
            "renameByName": {
                "member":   "Member",
                "Value #A": "Health",
                "Value #B": "Lag (s)",
                "Value #C": "Uptime"
            }
        }}
    ],
    "type": "table"
})

# ══════════════════════════════════════════════════════════════════════════════
# ROW 8 — DATABASE STATISTICS  (y=72)
# ══════════════════════════════════════════════════════════════════════════════
panels.append(row("Database Statistics", 71))

# Bar gauge — storage by database (visual, instant, left half)
panels.append(bargauge(
    "Storage Size per Database",
    [tgt_instant(f'mongodb_db_total_size_bytes{{{INST}}}', "{{database}}", "A")],
    "bytes",
    [{"color": "green", "value": None}, {"color": "yellow", "value": 104857600}, {"color": "red", "value": 1073741824}],
    w=8, x=0, y=72, h=10
))

# Bar gauge — objects per database
panels.append(bargauge(
    "Documents per Database",
    [tgt_instant(f'mongodb_db_objects_total{{{INST}}}', "{{database}}", "A")],
    "short",
    [{"color": "green", "value": None}, {"color": "yellow", "value": 1000000}, {"color": "red", "value": 10000000}],
    w=4, x=8, y=72, h=10
))

# Detailed DB metrics table (right 12 cols)
panels.append({
    "datasource": DS,
    "fieldConfig": {
        "defaults": {
            "color": {"mode": "thresholds"},
            "custom": {"align": "left", "cellOptions": {"type": "auto"},
                       "filterable": True, "inspect": False},
            "mappings": [],
            "thresholds": {"mode": "absolute", "steps": [{"color": "green", "value": None}]}
        },
        "overrides": [
            {"matcher": {"id": "byName", "options": "Database"},
             "properties": [{"id": "custom.width", "value": 120}]},
            {"matcher": {"id": "byName", "options": "Total Size"},
             "properties": [
                 {"id": "unit", "value": "bytes"},
                 {"id": "custom.width", "value": 110},
                 {"id": "custom.cellOptions", "value": {"type": "color-background", "mode": "gradient"}},
                 {"id": "thresholds", "value": {"mode": "absolute", "steps": [
                     {"color": "green", "value": None},
                     {"color": "yellow", "value": 104857600},
                     {"color": "red", "value": 1073741824}
                 ]}}
             ]},
            {"matcher": {"id": "byName", "options": "Data Size"},
             "properties": [{"id": "unit", "value": "bytes"}, {"id": "custom.width", "value": 100}]},
            {"matcher": {"id": "byName", "options": "Storage"},
             "properties": [{"id": "unit", "value": "bytes"}, {"id": "custom.width", "value": 90}]},
            {"matcher": {"id": "byName", "options": "Index Size"},
             "properties": [{"id": "unit", "value": "bytes"}, {"id": "custom.width", "value": 95}]},
            {"matcher": {"id": "byName", "options": "Avg Doc"},
             "properties": [{"id": "unit", "value": "bytes"}, {"id": "custom.width", "value": 85}]},
            {"matcher": {"id": "byName", "options": "Docs"},
             "properties": [{"id": "unit", "value": "short"}, {"id": "custom.width", "value": 80}]},
            {"matcher": {"id": "byName", "options": "Collections"},
             "properties": [{"id": "unit", "value": "short"}, {"id": "custom.width", "value": 90}]},
            {"matcher": {"id": "byName", "options": "Indexes"},
             "properties": [{"id": "unit", "value": "short"}, {"id": "custom.width", "value": 70}]},
        ]
    },
    "gridPos": {"h": 10, "w": 12, "x": 12, "y": 72},
    "id": nid(),
    "options": {
        "cellHeight": "sm",
        "footer": {"countRows": False, "fields": "", "reducer": ["sum"], "show": False},
        "showHeader": True,
        "sortBy": [{"desc": True, "displayName": "Total Size"}]
    },
    "targets": [
        tgt_instant(f'mongodb_db_data_size_bytes{{{INST}}}',    "__auto", "A"),
        tgt_instant(f'mongodb_db_storage_size_bytes{{{INST}}}', "__auto", "B"),
        tgt_instant(f'mongodb_db_index_size_bytes{{{INST}}}',   "__auto", "C"),
        tgt_instant(f'mongodb_db_total_size_bytes{{{INST}}}',   "__auto", "D"),
        tgt_instant(f'mongodb_db_objects_total{{{INST}}}',      "__auto", "E"),
        tgt_instant(f'mongodb_db_collections_total{{{INST}}}',  "__auto", "F"),
        tgt_instant(f'mongodb_db_indexes_total{{{INST}}}',      "__auto", "G"),
        tgt_instant(f'mongodb_db_avg_obj_size_bytes{{{INST}}}', "__auto", "H"),
    ],
    "title": "Database Detail",
    "transformations": [
        {"id": "merge", "options": {}},
        {"id": "organize", "options": {
            "excludeByName": {"Time": True, "instance": True, "job": True},
            "indexByName": {
                "database": 0,
                "Value #D": 1, "Value #A": 2, "Value #B": 3, "Value #C": 4,
                "Value #E": 5, "Value #F": 6, "Value #G": 7, "Value #H": 8
            },
            "renameByName": {
                "database":  "Database",
                "Value #A":  "Data Size",
                "Value #B":  "Storage",
                "Value #C":  "Index Size",
                "Value #D":  "Total Size",
                "Value #E":  "Docs",
                "Value #F":  "Collections",
                "Value #G":  "Indexes",
                "Value #H":  "Avg Doc"
            }
        }}
    ],
    "type": "table"
})

# ══════════════════════════════════════════════════════════════════════════════
# ROW 9 — QUERY EFFICIENCY  (y=83)
# ══════════════════════════════════════════════════════════════════════════════
panels.append(row("Query Efficiency", 82))

panels.append(ts("Query Executor — Scanned vs Returned", [
    tgt(f'rate(mongodb_metrics_query_executor_scanned_objects_total{{{INST}}}[$__rate_interval])', "objects scanned/s", "A"),
    tgt(f'rate(mongodb_metrics_query_executor_scanned_total{{{INST}}}[$__rate_interval])',         "index keys/s",     "B"),
    tgt(f'rate(mongodb_metrics_document_total{{{INST},state="returned"}}[$__rate_interval])',     "docs returned/s",  "C"),
], "short", 12, 0, 83))

panels.append(ts("Collection Scans, Sorts & Write Conflicts", [
    tgt(f'rate(mongodb_metrics_collection_scans_total{{{INST},type="total"}}[$__rate_interval])',  "collection scans/s",    "A"),
    tgt(f'rate(mongodb_metrics_operation_scan_and_order_total{{{INST}}}[$__rate_interval])',        "sort-without-index/s",  "B"),
    tgt(f'rate(mongodb_metrics_operation_write_conflicts_total{{{INST}}}[$__rate_interval])',       "write conflicts/s",     "C"),
    tgt(f'rate(mongodb_metrics_ttl_deleted_documents_total{{{INST}}}[$__rate_interval])',           "TTL deletes/s",         "D"),
], "short", 12, 12, 83))

# ══════════════════════════════════════════════════════════════════════════════
# ROW 10 — SLOW QUERY PROFILER  (y=92)
# ══════════════════════════════════════════════════════════════════════════════
panels.append(row("Slow Query Profiler  —  enable with --collector.profile=true", 91))

# ── A: Current profiler level per database — large coloured stat boxes ────────
#    FIX: legendFormat uses "{{database}}" (two curly braces, not four)
#    so Grafana correctly shows the database label value.
panels.append({
    "datasource": DS,
    "fieldConfig": {
        "defaults": {
            "color": {"mode": "thresholds"},
            "mappings": PROFILER_MAPPINGS,
            "thresholds": {"mode": "absolute", "steps": PROFILER_STEPS},
            "unit": "short",
            "noValue": "no data"
        },
        "overrides": []
    },
    "gridPos": {"h": 5, "w": 24, "x": 0, "y": 92},
    "id": nid(),
    "options": {
        "colorMode": "background",
        "graphMode": "none",
        "justifyMode": "center",
        "orientation": "auto",
        "reduceOptions": {"calcs": ["lastNotNull"], "fields": "", "values": False},
        "textMode": "value_and_name"
    },
    "targets": [{"datasource": DS,
                 "expr": f'mongodb_profiling_level{{{INST}}}',
                 "legendFormat": "{{database}}", "refId": "A"}],
    "title": "Current Profiler Level per Database   ·   OFF = no data collected · SLOW OPS = queries > slowms · ALL OPS = every query",
    "type": "stat"
})

# ── B: State timeline — profiler level history per database ───────────────────
panels.append({
    "datasource": DS,
    "fieldConfig": {
        "defaults": {
            "color": {"mode": "thresholds"},
            "custom": {
                "fillOpacity": 90,
                "hideFrom": {"legend": False, "tooltip": False, "viz": False},
                "insertNulls": False,
                "lineWidth": 0,
                "spanNulls": False
            },
            "mappings": PROFILER_MAPPINGS,
            "thresholds": {"mode": "absolute", "steps": PROFILER_STEPS},
            "noValue": "no data"
        },
        "overrides": []
    },
    "gridPos": {"h": 4, "w": 24, "x": 0, "y": 97},
    "id": nid(),
    "options": {
        "alignValue": "center",
        "legend": {"displayMode": "list", "placement": "bottom", "showLegend": True},
        "mergeValues": True,
        "rowHeight": 0.9,
        "showValue": "always",
        "tooltip": {"mode": "single", "sort": "none"}
    },
    "targets": [{"datasource": DS,
                 "expr": f'mongodb_profiling_level{{{INST}}}',
                 "legendFormat": "{{database}}", "refId": "A"}],
    "title": "Profiler Level History (state timeline)",
    "type": "state-timeline"
})

# ── C: Slow query rate — stacked bar ─────────────────────────────────────────
panels.append(ts("Slow Query Rate  (queries / s  by DB · collection · op)", [
    tgt(f'sum by (database, collection, op) (rate(mongodb_slow_queries_total{{{INST}}}[$__rate_interval]))',
        "{{database}} · {{collection}} / {{op}}", "A"),
], "ops", 12, 0, 101, h=8, bar=True, stacking="normal",
   placement="right", calcs=["lastNotNull", "max"]))

# ── D: Avg slow query duration per collection ─────────────────────────────────
panels.append(ts("Avg Slow Query Duration  (ms)  by DB · collection", [
    tgt((f'sum by (database, collection, op) (rate(mongodb_slow_query_millis_total{{{INST}}}[$__rate_interval])) /'
         f' clamp_min(sum by (database, collection, op) (rate(mongodb_slow_queries_total{{{INST}}}[$__rate_interval])),0.001)'),
        "{{database}} · {{collection}} / {{op}}", "A"),
], "ms", 12, 12, 101, h=8, placement="right", calcs=["lastNotNull", "max"]))

# ══════════════════════════════════════════════════════════════════════════════
# ROW 11 — ASSERTS & TRANSACTIONS  (y=110)
# ══════════════════════════════════════════════════════════════════════════════
panels.append(row("Asserts & Multi-document Transactions", 109))

panels.append(ts("Assert Rate", [
    tgt(f'rate(mongodb_asserts_total{{{INST},type="regular"}}[$__rate_interval])', "regular", "A"),
    tgt(f'rate(mongodb_asserts_total{{{INST},type="warning"}}[$__rate_interval])', "warning", "B"),
    tgt(f'rate(mongodb_asserts_total{{{INST},type="msg"}}[$__rate_interval])',     "msg",     "C"),
    tgt(f'rate(mongodb_asserts_total{{{INST},type="user"}}[$__rate_interval])',    "user",    "D"),
], "short", 12, 0, 110))

panels.append(ts("Multi-document Transactions", [
    tgt(f'mongodb_transactions_current{{{INST},state="open"}}',                            "open",        "A"),
    tgt(f'mongodb_transactions_current{{{INST},state="active"}}',                          "active",      "B"),
    tgt(f'rate(mongodb_transactions_total{{{INST},state="committed"}}[$__rate_interval])', "committed/s", "C"),
    tgt(f'rate(mongodb_transactions_total{{{INST},state="aborted"}}[$__rate_interval])',   "aborted/s",   "D"),
], "short", 12, 12, 110))

# ══════════════════════════════════════════════════════════════════════════════
# ASSEMBLE DASHBOARD
# ══════════════════════════════════════════════════════════════════════════════
dashboard = {
    "annotations": {"list": [
        {"builtIn": 1,
         "datasource": {"type": "grafana", "uid": "-- Grafana --"},
         "enable": True, "hide": True,
         "iconColor": "rgba(0, 211, 255, 1)",
         "name": "Annotations & Alerts",
         "type": "dashboard"}
    ]},
    "description": "Production-grade MongoDB observability — ops, latency, connections, WiredTiger, replication, DB stats, profiler.",
    "editable": True,
    "fiscalYearStartMonth": 0,
    "graphTooltip": 1,
    "id": None,
    "links": [],
    "panels": panels,
    "refresh": "30s",
    "schemaVersion": 39,
    "tags": ["mongodb", "database", "production"],
    "templating": {"list": [
        {
            "current": {},
            "datasource": {"type": "prometheus", "uid": "prometheus"},
            "definition": "label_values(mongodb_up, instance)",
            "hide": 0,
            "includeAll": False,
            "label": "Instance",
            "multi": False,
            "name": "instance",
            "options": [],
            "query": {"query": "label_values(mongodb_up, instance)", "refId": "StandardVariableQuery"},
            "refresh": 2,
            "sort": 1,
            "type": "query"
        }
    ]},
    "time": {"from": "now-1h", "to": "now"},
    "timepicker": {},
    "timezone": "browser",
    "title": "MongoDB \u2014 Production Overview",
    "uid": "mongodb-prod-v2",
    "version": 3
}

out = os.path.join(os.path.dirname(__file__), "monitoring/grafana/dashboards/mongodb.json")
with open(out, "w") as f:
    json.dump(dashboard, f, indent=2)

print(f"OK: {len(panels)} panels written to {out}")
print(f"uid={dashboard['uid']}")
