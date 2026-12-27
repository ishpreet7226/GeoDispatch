# Deploy GeoDispatch on Render

Use the [root Blueprint](../render.yaml). It describes one public web service and one PostgreSQL database in Singapore. The web service serves the UI and API on the same origin. Render supplies the internal database URL and the listening port. There is no map key, separate frontend URL, public database address or manual SQL step.

## 1. Choose a plan before deploying

The checked-in plans are **free** for a short-lived preview. Free web instances sleep after 15 minutes without requests. Free PostgreSQL databases expire after 30 days. Upgrade before expiry if you need to keep the data. Review availability and charges in your workspace before approving the resources. For a longer-running deployment, change the web and database plans in the Blueprint to paid plans supported in your region and check backup and restore coverage.

Run one environment per database. Use an empty database when provisioning this app. The distributed Docker stack uses a different migration history. The app deliberately fails on untracked existing tables instead of dropping or silently adopting them.

## 2. Prepare the repository

Use a Git repository you can deploy. If the existing origin belongs to another account, use a fork or a separate repository you control. Check that your selected branch contains the project root, including the following files.

| Path | Required content |
| --- | --- |
| `render.yaml` | Web and Postgres definitions |
| `package.json`, `package-lock.json` | Exact Node dependencies |
| `app/`, `web/` | HTTP server, dispatch logic, frontend and shared pricing |
| `migrations/` | All numbered SQL migrations |
| `scripts/build.js`, `tests/` | Build and test commands |

Check `git status --short` and `git diff --check`. Commit the intended project changes and push the branch to your chosen remote. Exclude `.env`, `.data`, `.work`, `dist` and `node_modules`. The server rebuilds assets during deployment. The optional Render CLI command `render blueprints validate render.yaml` checks the file with Render when signed in.

## 3. Create the Blueprint

1. In the [Render dashboard](https://dashboard.render.com/), choose **New → Blueprint** and connect the repository containing your changes.
2. Select the intended branch. Use the repository root and the path `render.yaml`. Do not set the root directory to `backend` or `web`.
3. Review **geodispatch** and **geodispatch-db**. Both should be in the same region. Verify the plans and confirm external database access is disabled. Choose **Deploy Blueprint**.
4. Watch the build and runtime logs. The build installs locked packages, checks JavaScript, copies local assets, runs the test suite with isolated databases, then removes development packages. Startup applies SQL migrations under a transaction lock before accepting requests.
5. Open the public URL from the web-service dashboard. Render may suffix a resource name, so use the URL it assigns.

### Configuration reference

| Field | Value or source |
| --- | --- |
| Runtime | Node 24.18.0 |
| Build | `npm ci --include=dev && npm run build && npm test && npm prune --omit=dev` |
| Start | `npm start` |
| Health check | `/readyz` |
| `NODE_ENV` | `production` |
| `DATABASE_URL` | Private connection string from `geodispatch-db` |
| `PORT` | Injected by Render. The server binds to all interfaces in production. |
| Database | PostgreSQL 17 with pgcrypto. The migration enables the extension. |

Production refuses to boot without a database URL. Session cookies require HTTPS in production. Do not set `TEST_DATABASE_URL` on Render. Tests should never run against the live database.

## 4. Verify after deployment

- Open `/healthz` and `/readyz`. Both must return HTTP 200 and a JSON object with `ok` set to true. Readiness queries the session table.
- Load the home page over HTTPS. Complete a demo ride, rate it and reload Activity.
- In two independent browser profiles, sign up a City driver and a rider. Keep the driver online at Sector 17 Plaza. Request a City ride from there to Elante Mall. Accept and start as the driver. The rider should see the state change within a few seconds.
- Finish, compare fares and reload both profiles. Book again and cancel before pickup. The driver should become available again.
- After a redeploy, verify a registered account can sign in and see the completed ride. A demo session expires after 24 hours.

## 5. Troubleshoot and recover

| Symptom | Next check |
| --- | --- |
| Build cannot find package files | Check the branch and root directory. Ensure the lockfile was committed. |
| Database startup failure | Confirm both resources are in Singapore, the database is active and the private URL is wired correctly. Check for an existing incompatible schema. |
| Migration checksum changed | Restore the original applied SQL file. Submit a new forward migration with the next number. |
| Login appears to reset | Use the same HTTPS origin and allow first-party cookies. Two regular tabs share a session. |
| No offer | Check matching vehicle class, pickup within 8 km, online status and an open driver tab. Requests expire after two minutes. |
| Long first load | A free web service may be waking. Check service events and retry readiness. |
| Error response with request ID | Search logs for that ID. Keep database URLs, emails and session tokens out of issue reports. |

Keep the last good commit reachable. For an application regression, roll back to a schema-compatible deploy or revert the code on the linked branch. Startup only applies forward migrations. A failed migration rolls back its transaction. Check the database before retrying. For a destructive schema change, first take and verify a backup, restore into a separate database, test the app there and switch only after validation. Do not run down migrations against live trips.

## Scope and references

This is a demonstration of ride dispatch. Before carrying passengers, arrange identity checks, actual navigation, trip safety operations, payment reconciliation, support, data retention and operational monitoring. The preview has no managed driver vetting or payment collection.

[Blueprint setup](https://render.com/docs/infrastructure-as-code) · [Blueprint fields](https://render.com/docs/blueprint-spec) · [Free instance limits](https://render.com/docs/free) · [PostgreSQL extensions](https://render.com/docs/postgresql-extensions) · [Node versions](https://render.com/docs/node-version)
