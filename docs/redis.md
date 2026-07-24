# Redis

> Data structures, TTL strategy, distributed locking, GEO indexing, and Pub/Sub routing.

---

## Why Redis

Redis provides three distinct capabilities that are each used for a different purpose in GeoDispatch:

| Capability | Used For |
|---|---|
| Sorted Set (GEO) | Real-time geospatial driver index |
| Hash with TTL | Per-driver ephemeral state |
| String with NX+EX | Distributed reservation mutex |
| String with EX | Surge pricing cache |
| Sorted Set (timestamp scores) | Rolling demand window |
| Pub/Sub channels | Multi-instance notification routing |

---

## Data Structures Reference

### drivers:geo (GEO Sorted Set)

```
Key:   drivers:geo
Type:  Sorted Set (GEO)
TTL:   None (entries managed individually)

GEOADD drivers:geo <lng> <lat> <driver_id>
GEORADIUS drivers:geo <lng> <lat> <radius> km WITHCOORD WITHDIST ASC COUNT 10
ZREM drivers:geo <driver_id>   // on driver offline
```

**Internals:** Redis GEO uses a 52-bit Geohash as the sorted set score. Resolution: ~0.6mm at equator. All standard sorted set operations apply.

---

### driver:<id> (Hash)

```
Key:    driver:<id>
Type:   Hash
TTL:    60s (refreshed on every location heartbeat)

Fields:
  status     → "online" | "offline" | "reserved" | "in_trip"
  lat        → "37.7749"
  lng        → "-122.4194"
  last_seen  → "1721820000"  (Unix timestamp)
  trip_id    → "" | "<trip_id>"
  vehicle    → "standard" | "xl" | "comfort"
```

**Operations:**
```
HSET driver:<id> status online lat 37.7749 lng -122.4194 last_seen 1721820000
HGETALL driver:<id>
EXPIRE driver:<id> 60
```

**TTL strategy:** Each location update resets the 60-second TTL. If no heartbeat for 60 seconds, the hash expires, and the driver is implicitly offline. The GEO sorted set entry must also be removed — handled by a cleanup goroutine that watches for expired hashes via keyspace notifications.

---

### driver:<id>:lock (Distributed Mutex)

```
Key:    driver:<id>:lock
Type:   String
TTL:    10s (non-renewable)
Value:  ride_request_id (identifies the lock holder)
```

**Acquisition (atomic):**
```
SET driver:<id>:lock <ride_request_id> NX EX 10
→ "OK"   if acquired
→ nil    if already locked
```

**Release (conditional, using Lua script):**
```lua
-- Only release if we own the lock (prevents accidental release by another caller)
if redis.call("GET", KEYS[1]) == ARGV[1] then
    return redis.call("DEL", KEYS[1])
else
    return 0
end
```

**Automatic release:** If the Matching Service crashes after acquiring the lock, the 10-second TTL ensures automatic release. No deadlocks possible.

---

### pricing:surge:<region_id> (String)

```
Key:    pricing:surge:<region_id>
Type:   String
TTL:    60s
Value:  "1.40"  (float, 2 decimal places)
```

**Operations:**
```
SET pricing:surge:9q8yy 1.40 EX 60
GET pricing:surge:9q8yy
```

Updated every 30 seconds by the Pricing Service background goroutine. TTL of 60 seconds means a Redis failure causes at most 60 seconds of stale data before the fallback in-memory cache kicks in.

---

### region:requests:<region_id> (Sorted Set — Rolling Demand)

```
Key:    region:requests:<region_id>
Type:   Sorted Set
Score:  Unix timestamp (float)
Member: ride_request_id
```

**Operations:**
```
// On each ride request:
ZADD region:requests:<region_id> <now_unix> <ride_request_id>

// During surge computation (trim old entries):
ZREMRANGEBYSCORE region:requests:<region_id> 0 <now_unix - 300>
demand_count = ZCARD region:requests:<region_id>
```

This gives an exact 5-minute sliding window of request count. Entries older than 5 minutes are pruned on every surge computation cycle.

---

### region:drivers:<region_id> (Set)

```
Key:    region:drivers:<region_id>
Type:   Set
TTL:    30s (refreshed when driver in region sends location)
Member: driver_id
```

**Operations:**
```
SADD region:drivers:<region_id> <driver_id>
EXPIRE region:drivers:<region_id> 30
SCARD region:drivers:<region_id>  // supply count for surge
```

---

### notify:<user_id> (Pub/Sub Channel)

```
Channel:  notify:<user_id>
Type:     Pub/Sub

SUBSCRIBE notify:<user_id>      // Notification Service subscribes on connection
PUBLISH   notify:<user_id> <json_payload>   // On Kafka event for this user
```

**Multi-instance routing:** Every Notification Service pod subscribes to all `notify:*` channels (or uses pattern subscribe). When a Kafka consumer on pod B has an event for user X (who is connected to pod A), pod B publishes to the channel and pod A delivers to the WebSocket.

---

## Redis Configuration (Development)

```
maxmemory          512mb
maxmemory-policy   allkeys-lru
notify-keyspace-events Ex    # enable expired key notifications (for GEO cleanup)
save               ""        # disable RDB snapshots in dev (ephemeral data)
appendonly         no        # disable AOF in dev
```

---

## Failure Handling

| Failure | Impact | Mitigation |
|---|---|---|
| Redis unavailable | Matching pauses; pricing uses in-memory fallback | Alert fires; auto-reconnect with exp. backoff |
| Key eviction (maxmemory) | Driver entries may be evicted | Use `allkeys-lru`; monitor `redis_evicted_keys_total` |
| Clock skew | Rolling demand window slightly inaccurate | Acceptable; NTP on all nodes reduces risk |
| Network partition | Stale locks may persist briefly | 10s TTL ensures auto-recovery |

---

## Monitoring

```
redis_connected_clients           (Gauge)
redis_memory_used_bytes           (Gauge)
redis_commands_processed_total    (Counter)
redis_keyspace_hits_total         (Counter)
redis_keyspace_misses_total       (Counter)
redis_evicted_keys_total          (Counter)
```

These are scraped by `redis_exporter` sidecar exposed to Prometheus.
