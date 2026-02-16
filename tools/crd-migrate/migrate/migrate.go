// Package migrate provides CRD-to-PostgreSQL migration logic for AgenticSession and ProjectSettings.
package migrate

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// CRDItem is a parsed CRD list item (metadata + spec + status as raw JSON for DB).
type CRDItem struct {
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

// LoadCRDList reads a kubectl get -o json list file and returns items matching expectedKind.
func LoadCRDList(path, expectedKind string) ([]CRDItem, error) {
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
	var out []CRDItem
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
		out = append(out, CRDItem{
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

// EnsureSchema creates agentic_sessions and project_settings tables if they do not exist.
func EnsureSchema(ctx context.Context, pool *pgxpool.Pool) error {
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

// UpsertAgenticSession inserts or skips/conflicts. Returns created, skipped, conflict.
func UpsertAgenticSession(ctx context.Context, pool *pgxpool.Pool, it CRDItem) (created, skipped, conflict bool, err error) {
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

// UpsertProjectSettings inserts or skips/conflicts. Returns created, skipped, conflict.
func UpsertProjectSettings(ctx context.Context, pool *pgxpool.Pool, it CRDItem) (created, skipped, conflict bool, err error) {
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
