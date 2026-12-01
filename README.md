# Sqlsights

**Sqlsights** is an open-source SQL Server observability platform and Grafana app plugin that collects live session snapshots, blocking chains, query performance statistics, execution plans, and deadlocks—turning raw DMV and Extended Events telemetry into actionable insights directly inside Grafana.

Built for application engineers and SREs running database-heavy workloads, Sqlsights lets you pinpoint slow queries, diagnose lock contention and Error 1205 deadlocks, inspect multi-plan regressions, and copy ready-to-run index DDL—without needing a DBA on call.

> **Database support:** Microsoft SQL Server

---

## Core Features

| Area | Capabilities | Status |
| :--- | :--- | :--- |
| **Session Snapshots & Blocking** | High-frequency active session capture, wait-event histograms, interactive blocking chain trees, and deep-linking from query profiles | Released |
| **Query Metrics & Workload Stats** | Per-query CPU, duration, logical/physical reads, TempDB spills, memory grant waste, execution history time series, and active sample correlation | Released |
| **Multi-Plan Tracking & Diff** | Plan residency swimlanes, side-by-side plan shape diffing (`QueryPlanHash`), compile context, and parameter sniffing analysis | Released |
| **Automated Plan Analysis** | Detection of missing indexes (with copyable `CREATE NONCLUSTERED INDEX` DDL), implicit conversions (`CONVERT_IMPLICIT`), cardinality warnings, and interactive operator trees | Released |
| **Deadlocks Explorer (Error 1205)** | Persistent-cursor Extended Events capture, interactive Wait-For Graphs, automated root-cause diagnosis, and **Most Frequent Deadlock Victim Queries** ranking | Released |
| **Distributed Trace Correlation** | OpenTelemetry `trace_id` correlation via SQL Server `CONTEXT_INFO` (`TPRC`) with one-click jump to Grafana Tempo | Released |
| **Grafana Datasource & Alerting** | Bundled Grafana datasource for Explore & custom dashboards with `$variable` interpolation, plus Prometheus lock metrics | Released |

---

## Visual Tour

### 1. Session Snapshots & Blocking Chains

Track active connections and wait events across your SQL Server instances over time. Filter to blocking windows to surface lock storms immediately, expand any snapshot to inspect individual sessions, and click any blocked or blocking session to open its full **Blocking Chain** hierarchy.

![Snapshots Overview](docs/screenshots/01-snapshots-overview.png)

The **Query Sample Details** drawer reveals the full nested blocker/waiter tree—showing session IDs, wait types (`LCK_M_S`, `LCK_M_IX`, etc.), elapsed times, and SQL previews so you can trace head blockers at a glance.

![Blocking Chain Drawer](docs/screenshots/02-blocking-chain-drawer.png)

---

### 2. Query Metrics, Execution History & Multi-Plan Diff

The **Query Metrics & Workload Stats** view aggregates execution counts, total CPU, logical reads, TempDB spills, and memory grants across all normalized queries (`QueryHash`), helping you spot top resource consumers and regressed queries.

![Query Metrics Overview](docs/screenshots/03-query-metrics-overview.png)

Click any query to open its **Query Profile** drawer with execution history, throughput trends, **Deadlocks (Victim / Total)** correlation, formatted SQL, and active snapshot samples.

![Query Profile Drawer](docs/screenshots/04-query-profile-drawer.png)

Switch to the **Plans & Diff** tab to visualize **Plan Residency Swimlanes**, inspect every observed `QueryPlanHash` shape, compare compile contexts (`OptimizationLevel`, `DOP`, compile time), and inspect or diff execution plans directly.

![Query Profile Plans & Diff](docs/screenshots/05-query-profile-plans.png)

---

### 3. Automated Execution Plan Analysis

**Plan Analysis** continuously inspects captured XML execution plans to flag high-impact missing indexes, implicit conversions (`seek_plan_convert` / `cardinality_convert`), and plans involved in lock contention.

![Plan Analysis Explorer](docs/screenshots/06-plan-analysis.png)

Opening any flagged plan displays an interactive **Operator Tree** alongside a one-click **Copy CREATE INDEX** DDL banner with estimated impact percentage.

![Execution Plan Viewer](docs/screenshots/07-execution-plan-viewer.png)

---

### 4. Deadlocks Explorer (Error 1205) & Victim Query Analytics

The **Deadlocks Explorer** ingests SQL Server `system_health` / Extended Events deadlock graphs using a persistent Postgres cursor, aggregates recurring deadlock patterns, highlights the most contested objects, and ranks the **Most Frequent Deadlock Victim Queries (Error 1205)** with direct links to filter deadlocks or open the query's performance profile.

![Deadlocks Explorer](docs/screenshots/08-deadlocks-explorer.png)

Clicking any deadlock opens the **Deadlock Report & Analysis** drawer featuring **Automated Diagnosis** (e.g., *Reverse-Order Page Lock* with tailored mitigation steps), an interactive multi-process **Wait-For Graph** (`VICTIM` vs `SURVIVOR`, `KEY LOCK` / `PAGE LOCK` resources, `OWNS` / `WAITS` edges), and per-SPID links straight into Query Profile and Plan Analysis.

![Deadlock Graph & Automated Diagnosis](docs/screenshots/09-deadlock-graph-drawer.png)

---

## Architecture & Quick Start

Sqlsights runs as a lightweight Go backend (`agent`, `ingester`, and `querier`—deployable together via `sqlsights all` or scaled independently) backed by **PostgreSQL** and visualized through the **Sqlsights Grafana App & Datasource Plugin**.

```text
SQL Server (DMVs + Extended Events)
        │
        ▼
  Sqlsights Agent  ──(gRPC)──►  Ingester  ──►  PostgreSQL
                                                   │
  Grafana Plugin   ◄──(gRPC)──  Querier   ◄────────┘
```

### Local Stack with Docker Compose

The included [`docker-compose.yml`](docker-compose.yml) spins up Grafana with the Sqlsights plugin, `sqlsights` (`all` mode), PostgreSQL 17, Grafana Tempo, and an OpenTelemetry Collector:

```bash
# Install frontend dependencies and build the Grafana plugin
npm install
npm run build

# Start Grafana, Sqlsights, Postgres, and Tempo
docker compose up --build
```

Then open Grafana at `http://localhost:3000`.

---

## Grafana Plugin Configuration

Configure the plugin under **Apps → Sqlsights → Configuration**:

- **API Url**: `host:port` of your Sqlsights Querier gRPC endpoint (e.g., `sqlsights:9014`).
- **Tempo Datasource** *(optional)*: Select a Grafana Tempo datasource to enable one-click navigation from SQL samples carrying a `trace_id` directly into Grafana Explore.

---

## Distributed Trace Correlation (Tempo)

Sqlsights correlates SQL Server session snapshots, blocking chains, and problematic execution plans with OpenTelemetry distributed traces using SQL Server's `CONTEXT_INFO` register (`TPRC` binary header) and Grafana Tempo.

- Local [`docker-compose.yml`](docker-compose.yml) includes a pre-configured **Tempo** service (`tempo.yaml`), OTel Collector fan-out (`otel-collector-config.yaml`), and auto-provisioned Grafana Tempo datasource (`provisioning/datasources/datasources.yml`).
- See [docs/trace_correlation.md](docs/trace_correlation.md) for the binary payload specification, Go / .NET / Node.js instrumentation examples, connection-pooling best practices, and verification steps.

---

## Bundled Grafana Datasource

The bundled **SQL Sights Data source** works in Grafana **Explore** and custom **Dashboards**, supporting `$variable` interpolation and clickable Data Links into the Sqlsights app pages.

### Supported Query Types

| Query Type | Value | Best Visualization | Description |
| :--- | :--- | :--- | :--- |
| **Activity by Wait Event** | `chart` | Stacked Bar / Time Series | Active connections or wait time (ms) grouped by wait event over time (supports optional wait event filter). |
| **Connections & Blocking** | `blocking_timeseries` | Time Series / Stat | Active connections, blockers, waiters, and wait duration (s) over time. |
| **Wait Events Summary** | `wait_breakdown` | Pie Chart / Bar Gauge / Table | Total connections, wait time (ms), and share % per wait event across the selected range. |
| **Snapshots List** | `snapshot-list` | Table | Snapshot summaries (optional `Only Blocking` & wait event filters) with click-through to Sqlsights Snapshots. |
| **Snapshot Samples** | `snapshot` | Table | Active queries inside a snapshot ID (supports `$var`, database, and blocking filters). |
| **Bad Execution Plans** | `plan_analysis` | Table | Problematic plans filtered by database(s), issue type (`seek_plan_convert`, `missing_index`, `cardinality_convert`), lock involvement, min impact %, and search. |
| **Plan Analysis KPIs** | `plan_analysis_summary` | Stat / Bar Gauge | Single-row KPI counts (`totalPlans`, `seekPlanConversions`, `cardinalityConversions`, `missingIndexes`, `relatedLocks`, `maxImpact`) for executive/team dashboards. |
| **Monitored Servers** | `servers` | Table / Stat | Overview of all active SQL Server instances in the selected time range. |
| **Query Metrics Summary / Series** | `metrics` / `metrics_series` | Table / Time Series | Per-query execution counters and time-series trends by Query Hash. |

### Dashboard Query Variables

Configure Grafana Dashboard variables of type **Query** using the Sqlsights datasource:

- `servers` — lists monitored SQL Server instances
- `databases($server)` — lists databases observed on `$server`
- `snapshots($server)` — lists recent snapshot IDs on `$server`
- `issue_tags` — lists execution plan issue tags (`seek_plan_convert`, `missing_index`, etc.)

### Example Custom Dashboard

Combining datasource queries with Data Links on Snapshot ID lets you drill directly from overview dashboards into individual snapshots:

![Example Custom Grafana Dashboard](src/docs/dash.png)

---

## Development & Contributing

Contributions, bug reports, and feature ideas are welcome!

### Frontend (Grafana Plugin)

```bash
npm install

# Watch mode (development)
npm run dev

# Production bundle
npm run build

# Typecheck, lint, and unit tests (Jest)
npm run typecheck
npm run lint
npm run test:ci

# End-to-end tests (Playwright, requires Grafana running via `npm run server`)
npm run e2e
```

### Backend (Go), Protobufs & Migrations

```bash
# Run Go unit tests
go test ./internal/... ./pkg/...

# Regenerate Go/gRPC/vtprotobuf bindings after editing api/**/*.proto
make proto

# Create a new SQL migration
migrate create -ext sql -dir sql/migrations/ <filename>
```

---

## License

This project is licensed under the [Apache-2.0 License](LICENSE).
