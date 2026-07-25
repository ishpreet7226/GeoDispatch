#!/usr/bin/env bash
# scripts/migrate.sh
# Run golang-migrate database migrations.
# Usage: ./scripts/migrate.sh [up|down|version]
#
# docs/deployment.md - "Database Migrations"
# Requires: golang-migrate CLI (go install github.com/golang-migrate/migrate/v4/cmd/migrate@latest)

set -euo pipefail

COMMAND="${1:-up}"
ROOT_DIR="$(git rev-parse --show-toplevel)"
MIGRATIONS_DIR="${ROOT_DIR}/migrations"

POSTGRES_URL="${POSTGRES_URL:-postgres://geodispatch:geodispatch@localhost:5432/geodispatch?sslmode=disable}"

if ! command -v migrate &> /dev/null; then
  echo "ERROR: 'migrate' CLI not found."
  echo "Install: go install github.com/golang-migrate/migrate/v4/cmd/migrate@latest"
  exit 1
fi

echo "Running: migrate $COMMAND"
echo "Migrations: $MIGRATIONS_DIR"
echo "Database:   $POSTGRES_URL"
echo ""

migrate \
  -path "$MIGRATIONS_DIR" \
  -database "$POSTGRES_URL" \
  "$COMMAND"

echo ""
echo "Migration complete."
