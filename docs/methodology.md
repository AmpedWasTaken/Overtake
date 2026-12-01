# Methodology

Overtake evaluates a single invariant: a fresh test resource should allow exactly one accepted operation.

Each trial uses separate resource identifiers for a sequential baseline and a concurrent comparison. The target fixture must implement that contract. A failed baseline invalidates the comparison, so the concurrent phase is skipped. Each observation records status, explicit boolean acceptance, elapsed time and an error when the result is unusable.

Multiple successes in the concurrent phase are a candidate only if the baseline allowed exactly one. Two candidate trial pairs produce repeated_candidate. The tool does not infer a vulnerability from response timing, status codes alone or response body length.

A candidate is not proof of durable state corruption. Check authoritative application state and rule out fixture mistakes, eventual consistency, replay handling, or an incorrect success signal. A negative result is not proof that races are impossible. The scheduler, server and network stack can all influence the experiment.

The built-in demo compares a check-then-act fixture against a lock-protected operation. It intentionally models a logical race while protecting the Go map from unsafe concurrent memory access.

## Boundaries

HTTP(S) test services; non-loopback URLs require an explicit authorization attestation. Bounded request counts, no proxy, no redirect following, no credential import. TLS certificate validation remains enabled. Remote testing still requires an endpoint that implements the isolated resource and explicit success contract. Use isolated disposable data. JSON evidence excludes response bodies and URL query strings; do not include sensitive information in path names or the configured success field.

## Endpoint contract

The endpoint accepts POST with JSON (default body: `{}`). It must return a top-level boolean success field (default: `accepted`). HTTP 2xx is valid for accepted operations; HTTP 2xx or 409 is valid for rejected operations. A 409 response cannot count as accepted. Authentication errors, rate limits, redirects, malformed JSON, duplicate success fields, and other unexpected statuses invalidate observations.

The application must interpret the X-Overtake-Trial header as a fresh resource identifier. This is a fixture contract, not behavior that arbitrary applications automatically implement.

## CLI reference

| Flag | Purpose |
| --- | --- |
| `--url` | Exact HTTP(S) test endpoint. |
| `--authorized` | Required for non-loopback URLs; operator attestation only. |
| `--dry-run` | Validate input and request budget without network access. |
| `--json` | Emit structured evidence without the banner. |
| `--strict` | Exit 1 for a candidate, 3 for inconclusive, 2 for invalid input or execution error, 0 otherwise. |
| `--timeout` | Per-request timeout, default 5s, maximum 30s. |

Without strict mode, a completed report exits 0 regardless of verdict. The built-in demo intentionally includes a candidate. The optional parser benchmark is not part of routine CI. It can be run with `go test -run '^$' -bench . -benchmem ./...`; it measures local parsing, not network throughput or detection accuracy.
