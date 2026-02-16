// crd-migrate is a one-off tool to export AgenticSession and ProjectSettings
// CRDs (from kubectl get -o json dumps) into PostgreSQL tables.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	agenticSessionsPath := flag.String("agentic-sessions", "agenticsessions.json", "Path to agenticsessions JSON file (kubectl get agenticsessions.vteam.ambient-code -A -o json)")
	projectSettingsPath := flag.String("project-settings", "projectsettings.json", "Path to projectsettings JSON file (kubectl get projectsettings.vteam.ambient-code -A -o json)")
	databaseURL := flag.String("database-url", "", "PostgreSQL connection URL (e.g. postgres://user:pass@localhost:5432/dbname?sslmode=disable). Can also set DATABASE_URL env.")
	dryRun := flag.Bool("dry-run", false, "If set, parse files and report what would be done without writing to DB")
	failFast := flag.Bool("fail-fast", false, "Stop on first error per resource type (default: continue and report)")
	flag.Parse()

	if *databaseURL == "" {
		*databaseURL = os.Getenv("DATABASE_URL")
	}
	if !*dryRun && *databaseURL == "" {
		log.Fatal("database-url or DATABASE_URL is required when not using -dry-run")
	}

	ctx := context.Background()

	// Load and parse JSON files
	sessionItems, err := loadCRDList(*agenticSessionsPath, "AgenticSession")
	if err != nil {
		log.Fatalf("load agentic-sessions: %v", err)
	}
	settingsItems, err := loadCRDList(*projectSettingsPath, "ProjectSettings")
	if err != nil {
		log.Fatalf("load project-settings: %v", err)
	}

	if *dryRun {
		log.Printf("DRY RUN: Would migrate %d AgenticSessions and %d ProjectSettings", len(sessionItems), len(settingsItems))
		for _, it := range sessionItems {
			log.Printf("  AgenticSession: namespace=%s name=%s uid=%s", it.Namespace, it.Name, it.UID)
		}
		for _, it := range settingsItems {
			log.Printf("  ProjectSettings: namespace=%s name=%s uid=%s", it.Namespace, it.Name, it.UID)
		}
		os.Exit(0)
	}

	pool, err := pgxpool.New(ctx, *databaseURL)
	if err != nil {
		log.Fatalf("connect to database: %v", err)
	}
	defer pool.Close()

	if err := ensureSchema(ctx, pool); err != nil {
		log.Fatalf("ensure schema: %v", err)
	}

	var sessionsCreated, sessionsSkipped, sessionsConflict, sessionsErr int
	for _, it := range sessionItems {
		created, skipped, conflict, err := upsertAgenticSession(ctx, pool, it)
		if err != nil {
			sessionsErr++
			log.Printf("ERROR AgenticSession %s/%s: %v", it.Namespace, it.Name, err)
			if *failFast {
				log.Fatalf("fail-fast: stopping after first error")
			}
			continue
		}
		if created {
			sessionsCreated++
			log.Printf("INSERT AgenticSession namespace=%s name=%s", it.Namespace, it.Name)
		} else if skipped {
			sessionsSkipped++
			log.Printf("SKIP AgenticSession namespace=%s name=%s (already migrated)", it.Namespace, it.Name)
		} else if conflict {
			sessionsConflict++
			log.Printf("CONFLICT AgenticSession namespace=%s name=%s (different crd_uid)", it.Namespace, it.Name)
		}
	}

	var settingsCreated, settingsSkipped, settingsConflict, settingsErr int
	for _, it := range settingsItems {
		created, skipped, conflict, err := upsertProjectSettings(ctx, pool, it)
		if err != nil {
			settingsErr++
			log.Printf("ERROR ProjectSettings %s/%s: %v", it.Namespace, it.Name, err)
			if *failFast {
				log.Fatalf("fail-fast: stopping after first error")
			}
			continue
		}
		if created {
			settingsCreated++
			log.Printf("INSERT ProjectSettings namespace=%s name=%s", it.Namespace, it.Name)
		} else if skipped {
			settingsSkipped++
			log.Printf("SKIP ProjectSettings namespace=%s name=%s (already migrated)", it.Namespace, it.Name)
		} else if conflict {
			settingsConflict++
			log.Printf("CONFLICT ProjectSettings namespace=%s name=%s (different crd_uid)", it.Namespace, it.Name)
		}
	}

	log.Println("--- Summary ---")
	log.Printf("AgenticSessions: created=%d skipped=%d conflict=%d errors=%d", sessionsCreated, sessionsSkipped, sessionsConflict, sessionsErr)
	log.Printf("ProjectSettings: created=%d skipped=%d conflict=%d errors=%d", settingsCreated, settingsSkipped, settingsConflict, settingsErr)
	if sessionsErr > 0 || settingsErr > 0 {
		os.Exit(1)
	}
}

// crdItem is a generic parsed CRD list item (metadata + spec + status as raw JSON for DB).
type crdItem struct {
	Kind        string
	Name        string
	Namespace   string
	UID         string
	CreatedAt   time.Time
	Annotations map[string]interface{}
	Labels      map[string]interface{}
	Spec        json.RawMessage
	Status      json.RawMessage
}

func loadCRDList(path, expectedKind string) ([]crdItem, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var list struct {
		Items []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, err
	}
	var out []crdItem
	for i, raw := range list.Items {
		var item struct {
			Kind     string          `json:"kind"`
			Metadata json.RawMessage `json:"metadata"`
			Spec     json.RawMessage `json:"spec"`
			Status   json.RawMessage `json:"status"`
		}
		if err := json.Unmarshal(raw, &item); err != nil {
			return nil, fmt.Errorf("item %d: %w", i, err)
		}
		if item.Kind != expectedKind {
			continue
		}
		var meta struct {
			Name              string                 `json:"name"`
			Namespace         string                 `json:"namespace"`
			UID               string                 `json:"uid"`
			CreationTimestamp string                 `json:"creationTimestamp"`
			Annotations       map[string]interface{} `json:"annotations"`
			Labels            map[string]interface{} `json:"labels"`
		}
		if err := json.Unmarshal(item.Metadata, &meta); err != nil {
			return nil, fmt.Errorf("item %d metadata: %w", i, err)
		}
		createdAt := time.Time{}
		if meta.CreationTimestamp != "" {
			if t, err := time.Parse(time.RFC3339, meta.CreationTimestamp); err == nil {
				createdAt = t
			}
		}
		out = append(out, crdItem{
			Kind:        item.Kind,
			Name:        meta.Name,
			Namespace:   meta.Namespace,
			UID:         meta.UID,
			CreatedAt:   createdAt,
			Annotations: meta.Annotations,
			Labels:      meta.Labels,
			Spec:        item.Spec,
			Status:      item.Status,
		})
	}
	return out, nil
}

func ensureSchema(ctx context.Context, pool *pgxpool.Pool) error {
	_, err := pool.Exec(ctx, `
CREATE TABLE IF NOT EXISTS agentic_sessions (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  name TEXT NOT NULL,
  namespace TEXT NOT NULL,
  crd_uid TEXT,
  spec JSONB,
  status JSONB,
  metadata_annotations JSONB,
  metadata_labels JSONB,
  created_at TIMESTAMPTZ,
  updated_at TIMESTAMPTZ DEFAULT now(),
  UNIQUE(namespace, name)
);

CREATE TABLE IF NOT EXISTS project_settings (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  namespace TEXT NOT NULL UNIQUE,
  name TEXT NOT NULL,
  crd_uid TEXT,
  spec JSONB,
  status JSONB,
  created_at TIMESTAMPTZ,
  updated_at TIMESTAMPTZ DEFAULT now()
);
`)
	return err
}

func upsertAgenticSession(ctx context.Context, pool *pgxpool.Pool, it crdItem) (created, skipped, conflict bool, err error) {
	var existingUID *string
	err = pool.QueryRow(ctx, `SELECT crd_uid FROM agentic_sessions WHERE namespace = $1 AND name = $2`, it.Namespace, it.Name).Scan(&existingUID)
	if err != nil && err != pgx.ErrNoRows {
		return false, false, false, err
	}
	if err == nil {
		if existingUID != nil && *existingUID == it.UID {
			return false, true, false, nil
		}
		if existingUID != nil && *existingUID != it.UID {
			return false, false, true, nil
		}
	}
	ann, _ := json.Marshal(it.Annotations)
	lbl, _ := json.Marshal(it.Labels)
	_, err = pool.Exec(ctx, `
INSERT INTO agentic_sessions (name, namespace, crd_uid, spec, status, metadata_annotations, metadata_labels, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, now())
ON CONFLICT (namespace, name) DO UPDATE SET
  crd_uid = EXCLUDED.crd_uid,
  spec = EXCLUDED.spec,
  status = EXCLUDED.status,
  metadata_annotations = EXCLUDED.metadata_annotations,
  metadata_labels = EXCLUDED.metadata_labels,
  created_at = EXCLUDED.created_at,
  updated_at = now()
WHERE agentic_sessions.crd_uid IS DISTINCT FROM EXCLUDED.crd_uid OR agentic_sessions.crd_uid IS NULL
`, it.Name, it.Namespace, nullStr(it.UID), it.Spec, it.Status, ann, lbl, nullTime(it.CreatedAt))
	if err != nil {
		return false, false, false, err
	}
	return true, false, false, nil
}

func upsertProjectSettings(ctx context.Context, pool *pgxpool.Pool, it crdItem) (created, skipped, conflict bool, err error) {
	var existingUID *string
	err = pool.QueryRow(ctx, `SELECT crd_uid FROM project_settings WHERE namespace = $1`, it.Namespace).Scan(&existingUID)
	if err != nil && err != pgx.ErrNoRows {
		return false, false, false, err
	}
	if err == nil {
		if existingUID != nil && *existingUID == it.UID {
			return false, true, false, nil
		}
		if existingUID != nil && *existingUID != it.UID {
			return false, false, true, nil
		}
	}
	_, err = pool.Exec(ctx, `
INSERT INTO project_settings (namespace, name, crd_uid, spec, status, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, now())
ON CONFLICT (namespace) DO UPDATE SET
  name = EXCLUDED.name,
  crd_uid = EXCLUDED.crd_uid,
  spec = EXCLUDED.spec,
  status = EXCLUDED.status,
  created_at = EXCLUDED.created_at,
  updated_at = now()
WHERE project_settings.crd_uid IS DISTINCT FROM EXCLUDED.crd_uid OR project_settings.crd_uid IS NULL
`, it.Namespace, it.Name, nullStr(it.UID), it.Spec, it.Status, nullTime(it.CreatedAt))
	if err != nil {
		return false, false, false, err
	}
	return true, false, false, nil
}

func nullStr(s string) interface{} {
	if s == "" {
		return nil
	}
	return s
}

func nullTime(t time.Time) interface{} {
	if t.IsZero() {
		return nil
	}
	return t
}
