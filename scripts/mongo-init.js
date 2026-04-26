// mongo-init.js – runs once after replica set is healthy.
// Creates the minimal-privilege user for mongodb-prometheus-exporter.

// ── 1. Create monitoring user ─────────────────────────────────────────────────
const adminDB = db.getSiblingDB("admin");

const userExists = adminDB
  .getUsers()
  .users.some((u) => u.user === "mongodb_exporter");

if (!userExists) {
  adminDB.createUser({
    user: "mongodb_exporter",
    pwd: "exporterpassword",
    roles: [
      // Read-only cluster metrics
      { role: "clusterMonitor", db: "admin" },
      // Read oplog (for replication metrics)
      { role: "read", db: "local" },
    ],
  });
  print("✅  User mongodb_exporter created");
} else {
  print("ℹ️   User mongodb_exporter already exists – skipping");
}

// ── 2. Enable query profiling on application databases ─────────────────────
// Level 1 = log operations slower than slowms
// Level 2 = log ALL operations (use only in dev)
const profilingDbs = ["ecommerce", "analytics", "iot_sensors"];
for (const dbName of profilingDbs) {
  const appDB = db.getSiblingDB(dbName);
  appDB.setProfilingLevel(1, { slowms: 50 });
  print(`✅  Profiling enabled on ${dbName} (slowms=50)`);
}
