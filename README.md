<p align="center"><img src="assets/header.svg" alt="Overtake | HTTP Race Condition Scanner" width="100%"></p>

# Overtake

[![Go CI](https://github.com/AmpedWasTaken/Overtake/actions/workflows/ci.yml/badge.svg)](https://github.com/AmpedWasTaken/Overtake/actions/workflows/ci.yml) [![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

**Some requests aren't meant to win.**

A small, dependency-free Go CLI for testing HTTP race-condition candidates against authorized application test endpoints. Overtake compares a sequential baseline with concurrent requests and evaluates an explicit application-level success condition instead of assuming that HTTP 200 means a vulnerability.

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

## Test an application endpoint

~~~sh
./overtake scan --url http://127.0.0.1:8080/test --requests 4 --rounds 3
~~~

Remote HTTP(S) URLs (including DNS hostnames and private or public IP addresses) are supported with an explicit authorization flag. First validate configuration without network traffic:

~~~sh
./overtake scan --url https://staging.example.test/test --authorized --dry-run
~~~

Use the active scan only on a test endpoint and disposable resources that you have explicit permission to exercise. No external service is contacted by the built-in demo.

The endpoint must accept POST JSON and return a top-level boolean (default: accepted) indicating whether the intended state-changing operation actually succeeded. It must use X-Overtake-Trial as an isolated, fresh test resource identifier for each trial, and permit at most one success per identifier. This is a test contract, not a header that ordinary applications automatically understand.

Use `--field` to select the boolean and `--body` to provide JSON. The fixture should use HTTP 2xx for accepted requests and HTTP 2xx or 409 for rejected requests. Authentication failures, rate limits, redirects, contradictory status/boolean pairs, duplicate success fields, malformed JSON and other unexpected statuses are treated as invalid observations. If the sequential baseline does not produce exactly one success, the concurrent phase is skipped. The CLI accepts HTTP(S) endpoints, requires `--authorized` for non-loopback URLs, does not use proxies, refuses redirects, caps requests and rounds, and applies configurable request timeouts. It verifies TLS certificates normally. Use disposable state. The flag is an operator attestation, not a way to verify permission; it does not make an arbitrary application compatible with the fixture contract.

## Reading results

- candidate: more than one concurrent success with exactly one sequential success.
- repeated_candidate: candidate observed in at least two independent trial pairs.
- not_observed: exactly one success in all valid baseline and concurrent trials; not proof of safety.
- inconclusive: invalid baseline, missing success field, unexpected responses, or errors.

Candidates require manual verification against authoritative server-side state. Scheduling and application behavior affect reproducibility. The current version does not implement specialized packet synchronization or automatic vulnerability confirmation.

Use `--json` for structured evidence. It omits response bodies, URL query strings and the banner. Avoid putting secrets in URL paths or field names. The terminal banner supports NO_COLOR and automatically disables ANSI styling for redirected output.

## Scope

Designed for controlled security regression testing and authorized assessments. Overtake does not discover endpoints or automatically infer business-logic invariants. Only test services and data you own or have explicit permission to test.


## Automation

Use `--strict` to opt into meaningful CI exit codes: 0 = not observed, 1 = candidate, 2 = invalid input or execution error, 3 = inconclusive. Without it, a completed report exits 0 regardless of verdict. The demo intentionally exercises a candidate, so do not use strict mode for a normal demo smoke test.

## Build and verification

The CI workflow uses the stable Go toolchain to run vet, race-enabled tests, and native builds on Linux, Windows and macOS. Download the corresponding executable from a successful Actions run. These are CI artifacts, not signed releases. The [Package binaries workflow](https://github.com/AmpedWasTaken/Overtake/actions/workflows/package.yml) can also produce ZIP and tar.gz archives for Linux, macOS and Windows (amd64 and arm64), with a SHA256SUMS manifest. Packaging can be triggered manually, by a version tag, or by changes to the packaging workflow on main; it does not automatically publish a GitHub Release. Verify checksums against the manifest before using downloaded artifacts.

Overtake detects application-level logical races, not Go memory races. The Go race detector verifies Overtake's own implementation, independently of the HTTP experiment.

See [the methodology](docs/methodology.md) for the test contract and limitations. Licensed under [MIT](LICENSE).

## Output

Human-readable output includes trial outcomes, candidate/clean/inconclusive counts, total attempted requests and a next step. JSON reports include the same summary and per-request evidence. `--dry-run` validates the request budget without opening a connection. `--timeout` sets the per-request deadline (maximum 30 seconds).

## Benchmarks

Run `go test -run '^$' -bench . -benchmem ./...` to measure the response parser. These microbenchmarks measure local parser behavior, not real-world detection accuracy or network throughput.
