<p align="left"><img src="assets/wordmark.svg" alt="Overtake" width="300"></p>

# Overtake

**Some requests aren't meant to win.**

A small, dependency-free Go CLI for testing HTTP race-condition candidates against local application fixtures. Overtake compares a sequential baseline with concurrent requests and evaluates an explicit application-level success condition instead of assuming that HTTP 200 means a vulnerability.

## Quick start

Requires Go 1.22 or later.

~~~sh
go install github.com/AmpedWasTaken/Overtake@latest
~~~

Or clone the repository and run:

~~~sh
go build -o overtake .
./overtake demo
./overtake demo --json
go test -race ./...
~~~

The demo starts an ephemeral loopback server and compares a deliberately non-atomic check-then-act fixture against an atomic implementation. No external service or account is required.

## Test your own local fixture

~~~sh
./overtake scan --url http://127.0.0.1:8080/test --requests 4 --rounds 3
~~~

The endpoint must accept POST JSON and return a top-level boolean (default: accepted) indicating whether the intended state-changing operation actually succeeded. It must use X-Overtake-Trial as an isolated, fresh test resource identifier for each trial, and permit at most one success per identifier. This is a test contract, not a header that ordinary applications automatically understand.

Use --field to select the boolean and --body to provide JSON. The CLI only accepts literal loopback addresses, does not use proxies, refuses redirects, limits requests and rounds, and applies request timeouts. Use disposable state. It is not a general-purpose remote scanner.

## Reading results

- candidate: more than one concurrent success with exactly one sequential success.
- repeated_candidate: candidate observed in at least two independent trial pairs.
- not_observed: exactly one success in all valid baseline and concurrent trials; not proof of safety.
- inconclusive: invalid baseline, missing success field, unexpected responses, or errors.

Candidates require manual verification against authoritative server-side state. Scheduling and application behavior affect reproducibility. The current version does not implement specialized packet synchronization or automatic vulnerability confirmation.

Use --json for structured evidence. It omits response bodies and the banner. The terminal banner supports NO_COLOR and automatically disables ANSI styling for redirected output.

## Scope

Designed for controlled local regression testing and education. Only test services and data you own or have explicit permission to test.

