// crd-migrate is a one-off tool to export AgenticSession and ProjectSettings
// CRDs (from kubectl get -o json dumps) into PostgreSQL tables.
package main

import (
	"context"
	"flag"
	"log"
	"os"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ambient-code/platform/tools/crd-migrate/migrate"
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

	sessionItems, err := migrate.LoadCRDList(*agenticSessionsPath, "AgenticSession")
	if err != nil {
		log.Fatalf("load agentic-sessions: %v", err)
	}
	settingsItems, err := migrate.LoadCRDList(*projectSettingsPath, "ProjectSettings")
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

	if err := migrate.EnsureSchema(ctx, pool); err != nil {
		log.Fatalf("ensure schema: %v", err)
	}

	var sessionsCreated, sessionsSkipped, sessionsConflict, sessionsErr int
	for _, it := range sessionItems {
		created, skipped, conflict, err := migrate.UpsertAgenticSession(ctx, pool, it)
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
		created, skipped, conflict, err := migrate.UpsertProjectSettings(ctx, pool, it)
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
