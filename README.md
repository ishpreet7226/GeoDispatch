# GeoDispatch

GeoDispatch is a ride-booking project with a browser app for Chandigarh and a separate Go microservice stack. The app runs with a single Node.js process and PostgreSQL. You can book a simulated ride alone or sign in with separate rider and driver accounts for a live dispatch test.

**[Deploy on Render](docs/render.md)** · [Architecture and design decisions](docs/web-architecture.md) · [Go services](docs/architecture.md) · [Test procedures](docs/testing.md)

## Run the application on Windows

Use Node.js 24.18 or another compatible 24.x release. Double-click [Start-GeoDispatch.cmd](Start-GeoDispatch.cmd) to install missing dependencies, rebuild the app and start it on port 3100. Keep its window open while using the app. Press Ctrl+C to stop it.

For a clean install and test, run these commands in PowerShell from the repository root.

```powershell
npm.cmd ci
npm.cmd run build
npm.cmd test
npm.cmd start
```

Open [http://127.0.0.1:3100](http://127.0.0.1:3100). No API keys or Docker containers are required for local use. Without `DATABASE_URL`, local development stores data in `.data/` using PGlite. Keep one local process per data directory. After changing files in `web/`, rebuild the assets. To use a different port, set `$env:PORT="3131"` before starting.

## Try a ride

1. Choose two stops, then select City, Premier or Auto. The estimate updates when the route or vehicle changes.
2. Select **Book demo ride**, **Start demo trip**, then **Finish demo trip**. Review the receipt, choose a star rating and open **Activity**. The simulation sends no car and takes no payment.
3. To test two real accounts, open a second browser profile or private window. In that window choose **Drive → Create driver account**, select City, leave the location at Sector 17 Plaza and select **Go online**.
4. In the original window choose **Sign in → New here? Create account**. Register as a rider. Request City from Sector 17 Plaza to Elante Mall.
5. Accept, start and finish from the driver window. Confirm that both receipts show ₹118 for this example. Keep the driver tab visible while waiting. Inactive drivers fall out of matching after 45 seconds.

The web app uses 32 curated meeting points, approximate routes, fixed cash quotes and status polling. Device coordinates are used locally only when you choose **Find nearest stop**. It does not provide road navigation, continuous vehicle tracking, driver verification, card processing or an emergency service. Use it for a portfolio demonstration or controlled test.

## Choose a runtime

| Feature | Browser app and Render | Go distributed profile |
| --- | --- | --- |
| Start | `npm start` after building | `docker compose up --build -d` |
| Entry point | `app/server.js`, browser on port 3100 locally | API gateway on port 8080 |
| Storage | Managed PostgreSQL or local PGlite | PostgreSQL, Redis and Kafka |
| Matching | Nearest eligible driver gets first refusal | Redis GEO and automatic reservation |
| Trip updates | Same-origin JSON, session cookies and polling | REST, bearer tokens and WebSockets |
| Pricing | Fixed INR estimate for each vehicle | Separate fare and demand-pricing experiments |

The profiles share SQL migrations and database invariants. Give each its own database because they track migration versions separately and use different product rules. The Render Blueprint runs the browser app. It does not run the eight Go services. Historical system-design notes in `docs/` cover the distributed experiments and planned features. Do not treat their performance targets as measured results.

## Verify changes

```powershell
npm.cmd run build
npm.cmd test
npx.cmd playwright-core install chromium
npm.cmd run test:browser
docker compose config -q
```

The browser suite can use an existing Chromium executable via `CHROMIUM_PATH`. The API tests default to an isolated temporary database. Set `TEST_DATABASE_URL` only for a fresh disposable PostgreSQL database. CI also builds the Go packages, runs race tests and vets them.

## Run the distributed services separately

Use Docker Desktop with Linux containers and Compose 2.24 or newer. Grafana uses local port 3101 and the browser app uses 3100. Copy `.env.example` to `.env` if you want to override local settings. Keep credentials out of Git.

```powershell
docker compose config -q
docker compose up --build -d
docker compose ps -a
Invoke-RestMethod http://127.0.0.1:8080/healthz
docker compose down
```

Compose starts PostgreSQL, Redis and Kafka, runs the migration and topic setup jobs, then starts the Go services. Both jobs should exit with code 0. Use `/ws/driver` on the gateway for driver locations, `/notifications/ws/driver` for driver notifications and `/ws/rider` for rider notifications. The gateway blocks the internal location index. Bound ports are loopback-only. Do not publish this development topology directly on the internet.

For native Go verification, run `go build ./...`, `go vet ./...` and `go test -race -count=1 ./...` from `backend/` with the appropriate toolchain. See [distributed deployment](docs/deployment.md) for the service map and [benchmark scenarios](docs/benchmarks.md) for load-testing ideas.
