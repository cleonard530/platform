package crd_migrate_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ambient-code/platform/tools/crd-migrate/migrate"
)

const validAgenticSessionList = `{
  "apiVersion": "v1",
  "kind": "List",
  "items": [
    {
      "apiVersion": "vteam.ambient-code/v1alpha1",
      "kind": "AgenticSession",
      "metadata": {
        "name": "session-123",
        "namespace": "ambient-code",
        "uid": "uid-session-123",
        "creationTimestamp": "2026-02-13T20:50:27Z",
        "annotations": {"foo": "bar"},
        "labels": {"app": "test"}
      },
      "spec": {"displayName": "test", "timeout": 300},
      "status": {"phase": "Pending"}
    }
  ]
}`

const validProjectSettingsList = `{
  "apiVersion": "v1",
  "kind": "List",
  "items": [
    {
      "apiVersion": "vteam.ambient-code/v1alpha1",
      "kind": "ProjectSettings",
      "metadata": {
        "name": "projectsettings",
        "namespace": "ambient-code",
        "uid": "uid-ps-1",
        "creationTimestamp": "2026-02-13T20:45:15Z"
      },
      "spec": {"groupAccess": []},
      "status": {}
    }
  ]
}`

func TestLoadCRDList_ValidAgenticSession(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "agenticsessions.json")
	if err := os.WriteFile(path, []byte(validAgenticSessionList), 0600); err != nil {
		t.Fatal(err)
	}
	items, err := migrate.LoadCRDList(path, "AgenticSession")
	if err != nil {
		t.Fatalf("LoadCRDList: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("expected 1 item, got %d", len(items))
	}
	it := items[0]
	if it.Kind != "AgenticSession" || it.Name != "session-123" || it.Namespace != "ambient-code" || it.UID != "uid-session-123" {
		t.Errorf("item: kind=%q name=%q namespace=%q uid=%q", it.Kind, it.Name, it.Namespace, it.UID)
	}
	if it.Annotations["foo"] != "bar" || it.Labels["app"] != "test" {
		t.Errorf("annotations/labels: %+v %+v", it.Annotations, it.Labels)
	}
	if len(it.Spec) == 0 || len(it.Status) == 0 {
		t.Errorf("spec or status empty: spec=%s status=%s", it.Spec, it.Status)
	}
}

func TestLoadCRDList_ValidProjectSettings(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "projectsettings.json")
	if err := os.WriteFile(path, []byte(validProjectSettingsList), 0600); err != nil {
		t.Fatal(err)
	}
	items, err := migrate.LoadCRDList(path, "ProjectSettings")
	if err != nil {
		t.Fatalf("LoadCRDList: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("expected 1 item, got %d", len(items))
	}
	it := items[0]
	if it.Name != "projectsettings" || it.Namespace != "ambient-code" || it.UID != "uid-ps-1" {
		t.Errorf("item: name=%q namespace=%q uid=%q", it.Name, it.Namespace, it.UID)
	}
}

func TestLoadCRDList_EmptyItems(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "empty.json")
	if err := os.WriteFile(path, []byte(`{"apiVersion":"v1","kind":"List","items":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	items, err := migrate.LoadCRDList(path, "AgenticSession")
	if err != nil {
		t.Fatalf("LoadCRDList: %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("expected 0 items, got %d", len(items))
	}
}

func TestLoadCRDList_InvalidJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(path, []byte(`not json`), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := migrate.LoadCRDList(path, "AgenticSession")
	if err == nil {
		t.Fatal("expected error for invalid JSON")
	}
}

func TestLoadCRDList_FileNotFound(t *testing.T) {
	_, err := migrate.LoadCRDList(filepath.Join(t.TempDir(), "nonexistent.json"), "AgenticSession")
	if err == nil {
		t.Fatal("expected error for missing file")
	}
}

func TestLoadCRDList_WrongKindFiltered(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "mixed.json")
	mixed := `{"apiVersion":"v1","kind":"List","items":[
		{"kind":"AgenticSession","metadata":{"name":"s1","namespace":"ns1","uid":"u1"},"spec":{},"status":{}},
		{"kind":"ProjectSettings","metadata":{"name":"ps","namespace":"ns1","uid":"u2"},"spec":{},"status":{}}
	]}`
	if err := os.WriteFile(path, []byte(mixed), 0600); err != nil {
		t.Fatal(err)
	}
	items, err := migrate.LoadCRDList(path, "AgenticSession")
	if err != nil {
		t.Fatalf("LoadCRDList: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("expected 1 AgenticSession, got %d", len(items))
	}
	if items[0].Name != "s1" {
		t.Errorf("expected name s1, got %q", items[0].Name)
	}
}

func TestLoadCRDList_InvalidItemMetadata(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "badmeta.json")
	bad := `{"apiVersion":"v1","kind":"List","items":[{"kind":"AgenticSession","metadata":"not-an-object","spec":{},"status":{}}]}`
	if err := os.WriteFile(path, []byte(bad), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := migrate.LoadCRDList(path, "AgenticSession")
	if err == nil {
		t.Fatal("expected error for invalid metadata")
	}
}

// TestEnsureSchemaAndUpserts runs against a real Postgres when TEST_DATABASE_URL is set.
// Skip with: go test -short or unset TEST_DATABASE_URL.
func TestEnsureSchemaAndUpserts(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" || testing.Short() {
		t.Skip("TEST_DATABASE_URL not set or -short; skipping integration test")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer pool.Close()

	if err := migrate.EnsureSchema(ctx, pool); err != nil {
		t.Fatalf("EnsureSchema: %v", err)
	}

	ns := "test-migrate-ns"
	uid1 := "test-uid-1"
	uid2 := "test-uid-2"
	specJSON := json.RawMessage(`{"displayName":"test","timeout":300}`)
	statusJSON := json.RawMessage(`{"phase":"Pending"}`)

	item := migrate.CRDItem{
		Kind:        "AgenticSession",
		Name:        "session-test",
		Namespace:   ns,
		UID:         uid1,
		Spec:        specJSON,
		Status:      statusJSON,
		Annotations: map[string]interface{}{},
		Labels:      map[string]interface{}{},
	}

	created, skipped, conflict, err := migrate.UpsertAgenticSession(ctx, pool, item)
	if err != nil {
		t.Fatalf("first UpsertAgenticSession: %v", err)
	}
	if !created || skipped || conflict {
		t.Errorf("first insert: created=%v skipped=%v conflict=%v", created, skipped, conflict)
	}

	created, skipped, conflict, err = migrate.UpsertAgenticSession(ctx, pool, item)
	if err != nil {
		t.Fatalf("second UpsertAgenticSession: %v", err)
	}
	if !skipped || created || conflict {
		t.Errorf("second (same uid): created=%v skipped=%v conflict=%v", created, skipped, conflict)
	}

	item.UID = uid2
	created, skipped, conflict, err = migrate.UpsertAgenticSession(ctx, pool, item)
	if err != nil {
		t.Fatalf("third UpsertAgenticSession: %v", err)
	}
	if !conflict || created || skipped {
		t.Errorf("third (different uid): created=%v skipped=%v conflict=%v", created, skipped, conflict)
	}

	psItem := migrate.CRDItem{
		Kind:      "ProjectSettings",
		Name:      "projectsettings",
		Namespace: ns,
		UID:       uid1,
		Spec:      json.RawMessage(`{"groupAccess":[]}`),
		Status:    json.RawMessage(`{}`),
	}
	created, skipped, conflict, err = migrate.UpsertProjectSettings(ctx, pool, psItem)
	if err != nil {
		t.Fatalf("UpsertProjectSettings: %v", err)
	}
	if !created || skipped || conflict {
		t.Errorf("ps insert: created=%v skipped=%v conflict=%v", created, skipped, conflict)
	}

	created, skipped, conflict, err = migrate.UpsertProjectSettings(ctx, pool, psItem)
	if err != nil {
		t.Fatalf("UpsertProjectSettings second: %v", err)
	}
	if !skipped || created || conflict {
		t.Errorf("ps same uid: created=%v skipped=%v conflict=%v", created, skipped, conflict)
	}

	_, _ = pool.Exec(ctx, `DELETE FROM agentic_sessions WHERE namespace = $1`, ns)
	_, _ = pool.Exec(ctx, `DELETE FROM project_settings WHERE namespace = $1`, ns)
}
