# CRD to Database Migration Tool

One-off tool to export **AgenticSession** and **ProjectSettings** Custom Resources (from `kubectl get -o json` dumps) into PostgreSQL tables. Used for the CRD-to-database migration path.

## Prerequisites

- **Go 1.24+**
- **PostgreSQL** running with a database and user (e.g. `ambient_platform` / `ambient_backend`)
- **kubectl** and a running cluster (to generate the JSON dumps)

## Database setup

Create a database and user if needed:

```sql
CREATE USER ambient_backend WITH PASSWORD 'your_secure_password';
CREATE DATABASE ambient_platform OWNER ambient_backend;
GRANT ALL PRIVILEGES ON DATABASE ambient_platform TO ambient_backend;
```

The tool creates `agentic_sessions` and `project_settings` tables automatically on first run (if they do not exist).

## Dump CRDs to JSON

From a machine that can reach your cluster:

```bash
kubectl get agenticsessions.vteam.ambient-code --all-namespaces -o json > agenticsessions.json
kubectl get projectsettings.vteam.ambient-code --all-namespaces -o json > projectsettings.json
```

Or per namespace:

```bash
kubectl get agenticsessions.vteam.ambient-code -n ambient-code -o json > agenticsessions.json
kubectl get projectsettings.vteam.ambient-code -n ambient-code -o json > projectsettings.json
```

## Build and run

```bash
cd tools/crd-migrate
go mod tidy
go build -o crd-migrate .
```

### Dry run (no database)

Validates JSON files and prints what would be migrated:

```bash
./crd-migrate -dry-run \
  -agentic-sessions=../../agenticsessions.json \
  -project-settings=../../projectsettings.json
```

### Run migration

Set `DATABASE_URL` or pass `-database-url`:

```bash
export DATABASE_URL="postgres://ambient_backend:yourpass@localhost:5432/ambient_platform?sslmode=disable"
./crd-migrate \
  -agentic-sessions=../../agenticsessions.json \
  -project-settings=../../projectsettings.json
```

Or with explicit paths and URL:

```bash
./crd-migrate \
  -agentic-sessions=agenticsessions.json \
  -project-settings=projectsettings.json \
  -database-url="postgres://user:pass@localhost:5432/dbname?sslmode=disable"
```

### Options

| Flag | Default | Description |
|------|---------|-------------|
| `-agentic-sessions` | `agenticsessions.json` | Path to AgenticSession list JSON |
| `-project-settings` | `projectsettings.json` | Path to ProjectSettings list JSON |
| `-database-url` | (none) | PostgreSQL URL (or set `DATABASE_URL`) |
| `-dry-run` | `false` | Parse and report only; no DB writes |
| `-fail-fast` | `false` | Stop on first error per resource type |

## Behavior

- **New row**: Inserts into `agentic_sessions` or `project_settings`.
- **Already migrated**: If a row exists with the same `crd_uid` (CR `metadata.uid`), the tool skips (no update).
- **Conflict**: If a row exists with a different `crd_uid`, the tool reports CONFLICT and does not overwrite.
- Progress is logged per resource; a summary (created/skipped/conflict/errors) is printed at the end. Exit code is 1 if any error occurred.

## Display tables (Python)

A small Python script prints the contents of both tables:

```bash
pip install psycopg2-binary
export DATABASE_URL="postgres://ambient_backend:yourpass@localhost:5432/ambient_platform?sslmode=disable"
python show_tables.py
```

Uses the same `DATABASE_URL` as the migration tool.

## Tests

Unit tests live in the project `tests/` folder. They cover JSON parsing, filtering by kind, and error cases. Integration tests (EnsureSchema + upserts) run only when `TEST_DATABASE_URL` is set and `-short` is not used.

```bash
cd tests/crd_migrate
go test -v -short .                    # unit only (no DB)
go test -v .                           # unit + integration (requires TEST_DATABASE_URL)
TEST_DATABASE_URL="postgres://..." go test -v .
```

## Schema

- **agentic_sessions**: `id`, `name`, `namespace`, `crd_uid`, `spec` (JSONB), `status` (JSONB), `metadata_annotations`, `metadata_labels`, `created_at`, `updated_at`. Unique on `(namespace, name)`.
- **project_settings**: `id`, `namespace`, `name`, `crd_uid`, `spec` (JSONB), `status` (JSONB), `created_at`, `updated_at`. Unique on `namespace`.
