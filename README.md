<p align="center">
  <img src="assets/header.svg" alt="Overtake: HTTP Race Condition Scanner" width="100%">
</p>

<p align="center">
  <a href="https://github.com/AmpedWasTaken/Overtake/actions/workflows/ci.yml"><img src="https://github.com/AmpedWasTaken/Overtake/actions/workflows/ci.yml/badge.svg" alt="Go CI"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue.svg" alt="MIT license"></a>
  <img src="https://img.shields.io/badge/Go-1.22%2B-00ADD8?logo=go&amp;logoColor=white" alt="Go 1.22 or later">
</p>

# Overtake

A lightweight Go CLI for identifying HTTP race-condition candidates in authorized application tests. It compares sequential and concurrent requests using an explicit success condition, so a successful HTTP status alone is not treated as a vulnerability.

No external Go dependencies. Runs on Linux, macOS and Windows.

## Install

Requires Go 1.22 or later.

~~~sh
go install github.com/AmpedWasTaken/Overtake@latest
~~~

For prebuilt CI binaries and checksummed archives, see [Actions](https://github.com/AmpedWasTaken/Overtake/actions). These are CI artifacts, not signed releases.

## Try it

Run the built-in demo. It starts an isolated local server with a deliberately vulnerable fixture and a safe implementation.

~~~sh
overtake demo
~~~

Example output (illustrative; ports and results vary):

~~~text
  //  OVERTAKE
  HTTP Race Condition Scanner

  Target   http://127.0.0.1:8080/vulnerable
  Version  0.3.1 | success field: "accepted"
  Lap 1    baseline 1/4 | concurrent 4/4 | candidate
  Lap 2    baseline 1/4 | concurrent 4/4 | candidate
  Lap 3    baseline 1/4 | concurrent 3/4 | candidate
  Result   REPEATED CANDIDATE
  Summary  3 candidate | 0 not observed | 0 inconclusive | 24 requests
  Next     Verify the result against authoritative server-side state.
~~~

The safe fixture is reported separately. Use `overtake demo --json` for machine-readable evidence.

## How it works

Overtake evaluates an application invariant: only one operation should succeed for each isolated test resource.

1. Establish a sequential baseline with exactly one accepted operation.
2. Compare the concurrent trial against the same invariant on a fresh resource.
3. Report the evidence and distinguish candidates from inconclusive results.

| Verdict | Meaning |
| --- | --- |
| `candidate` | Multiple successes in one valid concurrent trial. |
| `repeated_candidate` | Candidate observed in at least two trials. |
| `not_observed` | Exactly one success in every valid trial pair. |
| `inconclusive` | Invalid baseline, ambiguous response or execution error. |

A candidate requires independent verification against server-side state. A negative result is not proof of safety.

## Authorized assessments

Overtake supports local and remote HTTP(S) test endpoints. A compatible endpoint must accept POST JSON, return a top-level boolean success field, and use the `X-Overtake-Trial` header to isolate fresh disposable test resources. It is not a scanner for arbitrary URLs without that contract.

Validate a configuration without sending requests:

~~~sh
overtake scan --url https://staging.example.test/test --authorized --dry-run
~~~

Run `overtake scan --help` for options, including JSON output, a configurable timeout and strict CI exit codes. Requests are bounded, redirects are not followed, and TLS certificates are verified. Only test systems and disposable resources you are explicitly authorized to assess.

See [methodology and limitations](docs/methodology.md) for the full endpoint contract and result interpretation.

## Development

~~~sh
go vet ./...
go test -race ./...
go build -o overtake .
~~~

[Changelog](CHANGELOG.md) · [Security policy](SECURITY.md) · [MIT license](LICENSE)
