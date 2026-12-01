<p align="center">
  <img src="assets/header.svg" alt="Overtake" width="100%">
</p>

<p align="center">
  <a href="https://github.com/AmpedWasTaken/Overtake/actions/workflows/ci.yml"><img src="https://github.com/AmpedWasTaken/Overtake/actions/workflows/ci.yml/badge.svg" alt="Build"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue.svg" alt="MIT"></a>
</p>

Overtake is a small HTTP race condition scanner written in Go. It compares sequential and concurrent requests to identify operations that succeed more than once when they should only succeed once.

## Install

Requires Go 1.22 or newer.

~~~sh
go install github.com/AmpedWasTaken/Overtake@latest
~~~

Or clone the repository and run `go build -o overtake .`.

## Usage

Inspect a response using a single GET request before testing. This reports the HTTP status, content type and response format without running a race test.

~~~sh
overtake inspect --url https://staging.example.test/test --authorized
~~~

~~~sh
overtake scan --help
~~~

Overtake works with local and authorized remote HTTP(S) test endpoints. The endpoint must accept POST JSON, return a boolean success field (default: `accepted`), and use `X-Overtake-Trial` to isolate fresh disposable test resources. Accepted responses must use HTTP 2xx; rejected responses can use 2xx or 409. Ordinary endpoints without this contract are not supported.

Check a configuration without sending requests:

~~~sh
overtake scan --url https://staging.example.test/test --authorized --dry-run
~~~

Use `--json` for JSON output and `--strict` for CI exit codes (0: not observed, 1: candidate, 2: execution/input error, 3: inconclusive).

## Output

Illustrative report:

~~~text
  //  OVERTAKE
  HTTP Race Condition Scanner

  Target   https://staging.example.test/test
  Version  0.3.2 | success field: "accepted"
  Lap 1    baseline 1/4 | concurrent 4/4 | candidate
  Lap 2    baseline 1/4 | concurrent 3/4 | candidate
  Lap 3    baseline 1/4 | concurrent 1/4 | not_observed
  Result   REPEATED CANDIDATE
  Summary  2 candidate | 1 not observed | 0 inconclusive | 24 requests
  Next     Verify the result against authoritative server-side state.
~~~

Candidates require verification against server-side state. An inconclusive result means the response or baseline could not be validated. Invalid baselines stop the scan early; output includes response metadata and skipped trial counts. A negative result does not prove an endpoint is safe.

Only use Overtake on systems and disposable resources you have explicit permission to test.

## License

[MIT](LICENSE)
