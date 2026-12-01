# Methodology

Overtake evaluates a single invariant: a fresh test resource should allow exactly one accepted operation.

Each trial uses separate resource identifiers for a sequential baseline and a concurrent comparison. The target fixture must implement that contract. A failed baseline invalidates the comparison, so the concurrent phase is skipped. Each observation records status, explicit boolean acceptance, elapsed time and an error when the result is unusable.

Multiple successes in the concurrent phase are a candidate only if the baseline allowed exactly one. Two candidate trial pairs produce repeated_candidate. The tool does not infer a vulnerability from response timing, status codes alone or response body length.

A candidate is not proof of durable state corruption. Check authoritative application state and rule out fixture mistakes, eventual consistency, replay handling, or an incorrect success signal. A negative result is not proof that races are impossible. The scheduler, server and network stack can all influence the experiment.

The built-in demo compares a check-then-act fixture against a lock-protected operation. It intentionally models a logical race while protecting the Go map from unsafe concurrent memory access.

## Boundaries

HTTP(S) test services; non-loopback URLs require an explicit authorization attestation. Bounded request counts, no proxy, no redirect following, no credential import. TLS certificate validation remains enabled. Remote testing still requires an endpoint that implements the isolated resource and explicit success contract. Use isolated disposable data. JSON evidence excludes response bodies and URL query strings; do not include sensitive information in path names or the configured success field.
