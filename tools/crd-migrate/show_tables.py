#!/usr/bin/env python3
"""Display agentic_sessions and project_settings tables from the migration database."""

import os
import sys

try:
    import psycopg2
    from psycopg2.extras import RealDictCursor
except ImportError:
    print("Install psycopg2: pip install psycopg2-binary", file=sys.stderr)
    sys.exit(1)


def main():
    url = os.environ.get("DATABASE_URL", "postgres://ambient_backend:yourpass@localhost:5432/ambient_platform?sslmode=disable")
    try:
        conn = psycopg2.connect(url)
    except Exception as e:
        print(f"Failed to connect: {e}", file=sys.stderr)
        sys.exit(1)

    with conn.cursor(cursor_factory=RealDictCursor) as cur:
        print("=== agentic_sessions ===")
        cur.execute(
            "SELECT name, namespace, crd_uid, created_at, "
            "spec->>'displayName' AS display_name, status->>'phase' AS phase "
            "FROM agentic_sessions ORDER BY namespace, name"
        )
        rows = cur.fetchall()
        if not rows:
            print("(no rows)")
        else:
            for r in rows:
                print(f"  {r['namespace']}/{r['name']}  display_name={r['display_name']!r}  phase={r['phase']!r}  crd_uid={r['crd_uid']}  created_at={r['created_at']}")

        print("\n=== project_settings ===")
        cur.execute(
            "SELECT namespace, name, crd_uid, created_at, spec "
            "FROM project_settings ORDER BY namespace"
        )
        rows = cur.fetchall()
        if not rows:
            print("(no rows)")
        else:
            for r in rows:
                print(f"  {r['namespace']}/{r['name']}  crd_uid={r['crd_uid']}  created_at={r['created_at']}  spec={r['spec']}")

    conn.close()
    print("\nDone.")


if __name__ == "__main__":
    main()
