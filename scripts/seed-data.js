// seed-data.js – populates several databases with realistic demo data
// so Grafana panels show meaningful values immediately.

print("Seeding demo data…");

// ── ecommerce database ────────────────────────────────────────────────────────
const ec = db.getSiblingDB("ecommerce");

ec.products.drop();
ec.orders.drop();
ec.users.drop();

const categories = ["Electronics", "Clothing", "Books", "Home & Garden", "Sports"];
const statuses = ["pending", "processing", "shipped", "delivered", "cancelled"];

// Products
const products = [];
for (let i = 1; i <= 200; i++) {
  products.push({
    sku: `PROD-${i.toString().padStart(5, "0")}`,
    name: `Product ${i}`,
    category: categories[i % categories.length],
    price: parseFloat((Math.random() * 500 + 1).toFixed(2)),
    stock: Math.floor(Math.random() * 1000),
    createdAt: new Date(Date.now() - Math.random() * 30 * 24 * 60 * 60 * 1000),
  });
}
ec.products.insertMany(products);

// Users
const users = [];
for (let i = 1; i <= 500; i++) {
  users.push({
    username: `user${i}`,
    email: `user${i}@example.com`,
    country: ["US", "UK", "DE", "FR", "IN"][i % 5],
    registeredAt: new Date(Date.now() - Math.random() * 365 * 24 * 60 * 60 * 1000),
  });
}
ec.users.insertMany(users);

// Orders
const orders = [];
for (let i = 1; i <= 1000; i++) {
  const lineItems = Math.floor(Math.random() * 5) + 1;
  let total = 0;
  const items = [];
  for (let j = 0; j < lineItems; j++) {
    const qty = Math.floor(Math.random() * 5) + 1;
    const price = parseFloat((Math.random() * 200 + 5).toFixed(2));
    total += qty * price;
    items.push({ productId: Math.floor(Math.random() * 200) + 1, qty, price });
  }
  orders.push({
    orderId: `ORD-${i.toString().padStart(6, "0")}`,
    userId: Math.floor(Math.random() * 500) + 1,
    status: statuses[Math.floor(Math.random() * statuses.length)],
    items,
    total: parseFloat(total.toFixed(2)),
    createdAt: new Date(Date.now() - Math.random() * 60 * 24 * 60 * 60 * 1000),
  });
}
ec.orders.insertMany(orders);

// Indexes
ec.products.createIndex({ sku: 1 }, { unique: true });
ec.products.createIndex({ category: 1 });
ec.orders.createIndex({ orderId: 1 }, { unique: true });
ec.orders.createIndex({ userId: 1 });
ec.orders.createIndex({ status: 1 });
ec.orders.createIndex({ createdAt: -1 });
ec.users.createIndex({ email: 1 }, { unique: true });

print(`ecommerce: ${ec.products.countDocuments()} products, ${ec.orders.countDocuments()} orders, ${ec.users.countDocuments()} users`);

// ── analytics database ────────────────────────────────────────────────────────
const an = db.getSiblingDB("analytics");
an.events.drop();

const eventTypes = ["pageview", "click", "purchase", "signup", "logout"];
const events = [];
for (let i = 0; i < 5000; i++) {
  events.push({
    type: eventTypes[i % eventTypes.length],
    sessionId: `sess-${Math.floor(Math.random() * 1000)}`,
    userId: Math.floor(Math.random() * 500) + 1,
    page: ["/home", "/products", "/cart", "/checkout", "/account"][i % 5],
    ts: new Date(Date.now() - Math.random() * 7 * 24 * 60 * 60 * 1000),
    metadata: { ua: "Mozilla/5.0", ip: `192.168.${i % 255}.${(i * 3) % 255}` },
  });
}
an.events.insertMany(events);
an.events.createIndex({ ts: -1 });
an.events.createIndex({ type: 1, ts: -1 });

print(`analytics: ${an.events.countDocuments()} events`);

// ── iot_sensors database ──────────────────────────────────────────────────────
const iot = db.getSiblingDB("iot_sensors");
iot.readings.drop();

const sensors = ["temp-01", "temp-02", "humidity-01", "pressure-01", "co2-01"];
const readings = [];
for (let i = 0; i < 10000; i++) {
  readings.push({
    sensorId: sensors[i % sensors.length],
    value: parseFloat((Math.random() * 100).toFixed(3)),
    unit: ["°C", "°C", "%RH", "hPa", "ppm"][i % 5],
    ts: new Date(Date.now() - i * 5000), // every 5 seconds going back
  });
}
iot.readings.insertMany(readings);
iot.readings.createIndex({ sensorId: 1, ts: -1 });
// TTL index – auto-delete readings older than 30 days
iot.readings.createIndex({ ts: 1 }, { expireAfterSeconds: 2592000 });

print(`iot_sensors: ${iot.readings.countDocuments()} readings`);

print("✅  Seed data complete");
