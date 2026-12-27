# GeoDispatch architecture and implementation plan

## What changed

The repository started as an API gateway and seven Go services. It had registration, a location socket, automatic matching and trip transitions. It had no browser client. The Docker configuration passed host-only connection strings to containers. The gateway routed both driver sockets to notifications. A location heartbeat could overwrite a reservation, and cancelling the request could leave its trip active.

The new browser app runs as a modular Node.js service with a PostgreSQL transaction boundary. That keeps signup, offers, acceptance and trip state consistent without making a demonstration depend on running a message broker. The Go profile remains an independent way to study distributed matching. Both profiles apply the SQL migrations in `migrations/`. Use separate databases because the migration runners keep their own histories.

## Delivery sequence

| Step | Implementation | Verification |
| --- | --- | --- |
| 1. Trace existing paths | Inspect routing, matching, persistence, security and startup order | Review services and SQL together |
| 2. Protect trip state | Add partial unique indexes, ownership checks, trigger and idempotency keys | Concurrent acceptance, late cancellation and duplicate submission tests |
| 3. Build the web application | Serve the UI and JSON endpoints from one origin | Two independent Chromium sessions and a mobile demo |
| 4. Repair the Go profile | Correct WebSocket routes, check token roles, preserve reservations, synchronize cancellation and provide container readiness probes | Run Go tests and the Compose profile on a Docker-capable host |
| 5. Prepare Render | Pin the runtime, lock dependencies, bind the platform port and provide a private database URL | Build and test in a clean copy, then verify the actual deployment with the [runbook](render.md) |

## Runtime layout

```mermaid
flowchart TD
  Rider["Rider browser"] --> HTTP["Web service"]
  Driver["Driver browser"] --> HTTP
  HTTP --> Front["Built assets"]
  HTTP --> Session["Session and role checks"]
  Session --> Dispatch["Offers and trip commands"]
  Dispatch --> Store[("PostgreSQL")]
  Session --> Store
  Model["Meeting points and fare model"] --> Front
  Model --> Dispatch
```

| Source | Responsibility |
| --- | --- |
| `app/server.js` | Startup, migration, cleanup, listening port and graceful shutdown |
| `app/http.js` | Route allowlist, JSON validation, request IDs, origin checks, rate limits and error mapping |
| `app/auth.js` | Password verification, session rotation, expiry, logout and disposable demo identities |
| `app/db.js` | Managed connection pool or local embedded PostgreSQL, transaction handling and migration history |
| `app/dispatch.js` | Request creation, vehicle and distance matching, acceptance, trip changes, receipts and ratings |
| `web/city.js` | Stop catalogue, schematic geometry, distance and fare functions shared by browser and server |
| `web/main.js`, `web/map.js` | Screens, account and location dialogs, polling, interactive map and accessible controls |
| `migrations/000008_dispatch.up.sql` | Shared trip guarantees, sessions, driver heartbeats, declines and indexes |

## User and trip lifecycle

```mermaid
stateDiagram-v2
  [*] --> Pending
  Pending --> Accepted : Eligible driver accepts
  Pending --> Unmatched : Two minutes pass
  Pending --> Cancelled : Rider cancels
  Accepted --> InProgress : Driver starts
  Accepted --> Cancelled : Either party cancels
  InProgress --> Completed : Driver finishes
  Completed --> [*]
  Cancelled --> [*]
  Unmatched --> [*]
```

A pending request has no trip. Acceptance inserts a trip with status `accepted` and the database trigger marks the request `matched`. The request stays matched throughout the trip. Terminal states update both rows in one transaction. The browser reports expired requests as unmatched immediately. The next booking also closes expired rows before the new insert.

A signed-out user can start a private simulation. The server creates a temporary rider and driver, skips the live offer pool and lets only that rider advance their demo. These accounts have no usable passwords. The hourly cleanup removes expired sessions and the associated demo data. Registered users retain their rides.

### From request to receipt

1. The user chooses named stops. A browser location request, if explicitly triggered, resolves to the nearest supported stop in the browser. The server receives stop IDs. Map lines illustrate sector roads and are unsuitable for navigation.
2. The server recomputes the price. It takes approximate distance in km, multiplies by 1.25, rounds to one decimal and applies a 0.5 km minimum. The example from Sector 17 Plaza to Elante Mall gives 5.3 km. City costs ₹38 plus ₹15/km, or ₹118 after rounding. Premier uses ₹65 plus ₹21/km. Auto uses ₹25 plus ₹11/km. These are demonstration tariffs.
3. A rider row lock serializes duplicate submissions. A unique rider and booking-key pair returns the original request on retry. Reusing the same key for different stops or class gives HTTP 409. Partial indexes prevent two pending or matched requests for one rider, and two active trips for a driver or rider.
4. Only drivers in the requested vehicle class, within approximately 8 km, with an online status, a heartbeat in the past 45 seconds and no active trip qualify. An explicit decline removes a driver from that request. The closest qualifying driver gets the first 15 seconds. After that all qualifying drivers may accept until the two-minute deadline.
5. Acceptance locks the driver and request, then rechecks eligibility. A cancelled or expired request cannot be matched by a delayed insert. One concurrent accept succeeds. A losing browser sees a conflict and reloads state. The in-memory tests exercise concurrent HTTP requests through a single embedded database connection. The CI PostgreSQL job repeats them with a real connection pool.
6. Starting and finishing require the assigned driver. A rider can cancel before pickup and rate a completed ride from 1 to 5. On completion the fixed fare is copied to the receipt and the driver’s meeting point changes to the destination. Cash collection is external.
7. Active clients poll about every 2.4 seconds. Idle clients poll about every 12 seconds. Polling pauses for hidden tabs. A visible online driver sends periodic heartbeats. If the tab stays hidden beyond the freshness window the driver must go online again. The database retains a matched trip through reloads and reconnects.

## API contract

All mutation requests use JSON. Authentication uses the server-issued `gd` cookie. Passwords use salted bcrypt through pgcrypto. Only a digest of the random session token is persisted. The production cookie is Secure, HttpOnly and SameSite Lax. Browser state omits email addresses, password hashes and private session identifiers.

| Method and path | Input | Result |
| --- | --- | --- |
| POST `/api/register` | name, email, password, role, vehicle for drivers | Account and a 24-hour session |
| POST `/api/login` | email, password, role | Rotated session |
| POST `/api/demo` | Empty object | Isolated demo session |
| POST `/api/logout` | Empty object | Invalidates cookie and marks driver offline |
| GET `/api/state` | Session cookie if present | Profile, 40 most recent rides and up to 10 eligible offers |
| POST `/api/availability` | online and stop, or heartbeat | Driver presence update |
| POST `/api/book` | from, to, vehicle, key as UUID | Request ID |
| POST `/api/ride` | Request ID as id, action and optional rating | accept, decline, cancel, start, finish or rate |
| GET `/healthz`, `/readyz` | None | Liveness and database readiness |

Errors include a short message. HTTP 400 indicates invalid input, 401 an invalid session, 403 a forbidden role, 404 an unavailable resource, 409 a conflicting state and 429 an exceeded rate limit. Unexpected server errors return 503 and a request ID. Use that identifier in service logs.

## Operations and growth

The web service has a bounded eight-connection pool. Keep aggregate connection budgets below the database limit when scaling. The initial candidate query ranks active drivers against pending requests, which grows with both counts. Measure p95 offer latency and rows scanned before increasing capacity. Add a spatial index or a Redis GEO candidate cache if needed. Keep the final claim and uniqueness checks in PostgreSQL.

Polling is straightforward for demonstrations. At higher volume, add a transactionally written event outbox, an idempotent delivery worker and authenticated push subscriptions. Retain a state refresh on reconnect. The Go stack demonstrates Kafka and WebSocket components, but its current best-effort publishers can lose or duplicate events. There is no measured exactly-once guarantee.

Before public use, add verified driver identity, pickup confirmation, support for abandoned active trips, route-provider integration, data retention controls, cross-instance abuse protection, incident monitoring and backup drills. The local rate limiter is process-scoped. This project has no verified production throughput or safety certification.
