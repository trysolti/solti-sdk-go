// Package solti provides a Go client for the Solti Platform API
// (https://api.solti.run/1). It covers workload (job) submission and
// lifecycle polling, DAG workflows, cronjobs, cloud connections, API key
// management, resource discovery, and interactive agent sessions.
//
// Wire parity: mirrors the Python (`solti-sdk`) and TypeScript (`@solti/sdk`)
// clients — API-key auth via the `X-Solti-API-Key` header, project selection
// via `X-Solti-Project-Id` (per-project wildcard hosts are NOT deployed —
// never resolve `<project>.api.solti.run`), and 429 auto-retry of idempotent
// reads honoring `Retry-After`.
package solti

// DefaultAPIURL is the global API host all project-surface calls target.
const DefaultAPIURL = "https://api.solti.run/1"

// PreviewAPIURL is the preview environment host (local development convention:
// local dev connects to preview, never live).
const PreviewAPIURL = "https://preview.api.solti.run/1"
