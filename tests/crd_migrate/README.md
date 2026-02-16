# CRD-to-Database Migration Tests

Unit and integration tests for the CRD migration tool (`tools/crd-migrate`).

## Run tests

```bash
cd tests/crd_migrate

# Unit tests only (no database)
go test -v -short .

# Unit + integration tests (requires TEST_DATABASE_URL)
TEST_DATABASE_URL="postgres://user:pass@localhost:5432/dbname?sslmode=disable" go test -v .
```

## Test coverage

- **LoadCRDList**: Valid AgenticSession/ProjectSettings JSON, empty items, invalid JSON, missing file, wrong-kind filtering, invalid metadata.
- **EnsureSchemaAndUpserts** (integration): Schema creation, AgenticSession insert → skip (same UID) → conflict (different UID), ProjectSettings insert → skip; cleanup of test rows.
