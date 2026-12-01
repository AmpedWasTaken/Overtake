package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"time"
)

const version = "0.3.2"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)

	info, err := os.Stdout.Stat()
	_, noColor := os.LookupEnv("NO_COLOR")
	color := err == nil && info.Mode()&os.ModeCharDevice != 0 && os.Getenv("TERM") != "dumb" && !noColor

	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr, color)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string, out, errOut io.Writer, color bool) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		banner(out, color)
		fmt.Fprintln(out, "  Usage: overtake scan --url URL [--json] | inspect --url URL | version")
		fmt.Fprintln(out, "  Run 'overtake scan --help' for flags.")
		fmt.Fprintf(out, "  Version: %s\n", version)
		fmt.Fprintln(out, "  Remote tests require explicit permission and --authorized.")
		return 0
	}

	if args[0] == "version" || args[0] == "--version" {
		fmt.Fprintln(out, version)
		return 0
	}

	if args[0] == "inspect" {
		return runInspect(ctx, args[1:], out, errOut, color)
	}

	if args[0] != "scan" {
		fmt.Fprintln(errOut, "unknown command; use overtake help")
		return 2
	}

	var cfg Config

	flags := flag.NewFlagSet("scan", flag.ContinueOnError)
	flags.SetOutput(errOut)

	asJSON := flags.Bool("json", false, "emit JSON only")
	strict := flags.Bool("strict", false, "exit 1 for candidates or 3 for inconclusive results")
	dryRun := flags.Bool("dry-run", false, "validate configuration and print request budget without network access")

	flags.StringVar(&cfg.URL, "url", "", "authorized HTTP(S) test endpoint")
	flags.StringVar(&cfg.Body, "body", "{}", "JSON request body")
	flags.StringVar(&cfg.Field, "field", "accepted", "top-level boolean success field")
	flags.BoolVar(&cfg.Authorized, "authorized", false, "confirm permission to test this exact URL and disposable state")
	flags.DurationVar(&cfg.Timeout, "timeout", 5*time.Second, "per-request timeout (up to 30s)")
	flags.IntVar(&cfg.Requests, "requests", 4, "requests per trial (2-8)")
	flags.IntVar(&cfg.Rounds, "rounds", 3, "trial pairs (1-3)")

	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(errOut, "unexpected positional argument")
		return 2
	}

	// Validate the request budget without opening a connection.
	if *dryRun {
		if err := validate(cfg); err != nil {
			fmt.Fprintln(errOut, err)
			return 2
		}

		maxRequests := 2 * cfg.Requests * cfg.Rounds
		if *asJSON {
			result := map[string]any{
				"dry_run":      true,
				"max_requests": maxRequests,
				"timeout":      cfg.Timeout.String(),
			}
			if err := json.NewEncoder(out).Encode(result); err != nil {
				fmt.Fprintln(errOut, "could not write JSON report")
				return 2
			}
		} else {
			banner(out, color)
			fmt.Fprintf(out, "  DRY RUN: configuration valid; no requests sent.\n  Maximum requests: %d | per-request timeout: %s\n", maxRequests, cfg.Timeout)
		}
		return 0
	}

	if !*asJSON {
		banner(out, color)
	}

	report, err := scan(ctx, cfg)
	if err != nil {
		fmt.Fprintln(errOut, err)
		return 2
	}

	if *asJSON {
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(report); err != nil {
			fmt.Fprintln(errOut, "could not write JSON report")
			return 2
		}
	} else {
		show(out, report, color)
	}

	if *strict {
		switch report.Verdict {
		case "candidate", "repeated_candidate":
			return 1
		case "inconclusive":
			return 3
		}
	}

	return 0
}

func banner(w io.Writer, color bool) {
	if color {
		fmt.Fprintln(w, "\n  \x1b[1;38;2;239;68;68m//\x1b[0m  \x1b[1;3;97mOVERTAKE\x1b[0m")
		fmt.Fprintln(w, "  \x1b[38;2;156;163;175mHTTP Race Condition Scanner\x1b[0m")
	} else {
		fmt.Fprintln(w, "\n  //  OVERTAKE")
		fmt.Fprintln(w, "  HTTP Race Condition Scanner")
	}
	fmt.Fprintln(w)
}

func show(w io.Writer, report Report, color bool) {
	fmt.Fprintf(w, "  Target   %s\n", report.Target)
	fmt.Fprintf(w, "  Version  %s | success field: %q\n", report.Version, report.Field)

	for i, trial := range report.Trials {
		baseline, baselineOK := count(trial.Baseline)
		concurrent, concurrentOK := count(trial.Concurrent)

		switch {
		case len(trial.Concurrent) == 0:
			fmt.Fprintf(w, "  Lap %d    INCONCLUSIVE: concurrent phase skipped\n", i+1)
			if baselineOK {
				fmt.Fprintf(w, "           baseline accepted %d/%d; expected exactly 1\n", baseline, len(trial.Baseline))
			}
			showError(w, trial.Baseline)
		case !baselineOK || !concurrentOK:
			fmt.Fprintf(w, "  Lap %d    %s (invalid observation)\n", i+1, trial.Outcome)
			showError(w, trial.Baseline)
			showError(w, trial.Concurrent)
		default:
			fmt.Fprintf(w, "  Lap %d    baseline %d/%d | concurrent %d/%d | %s\n", i+1, baseline, len(trial.Baseline), concurrent, len(trial.Concurrent), trial.Outcome)
		}
	}

	verdict := strings.ToUpper(strings.ReplaceAll(report.Verdict, "_", " "))
	if color {
		code := "33"
		switch report.Verdict {
		case "not_observed":
			code = "32"
		case "candidate", "repeated_candidate":
			code = "31"
		}
		verdict = "\x1b[" + code + "m" + verdict + "\x1b[0m"
	}

	summary := report.Summary
	fmt.Fprintf(w, "  Result   %s\n", verdict)
	fmt.Fprintf(w, "  Summary  %d candidate | %d not observed | %d inconclusive | %d requests\n",
		summary.CandidateTrials, summary.CleanTrials, summary.InconclusiveTrials, summary.RequestsAttempted)
	if summary.TrialsSkipped > 0 {
		fmt.Fprintf(w, "  Skipped  %d remaining trials\n", summary.TrialsSkipped)
	}

	switch report.Verdict {
	case "candidate", "repeated_candidate":
		fmt.Fprintln(w, "  Next     Verify the result against authoritative server-side state.")
	case "not_observed":
		fmt.Fprintln(w, "  Next     No candidate observed in these trials; not proof of safety.")
	default:
		fmt.Fprintln(w, "  Next     Use inspect to check the response format and review the test contract.")
	}
	fmt.Fprintln(w)
}

func showError(w io.Writer, observations []Observation) {
	for _, obs := range observations {
		if obs.Error != "" {
			if obs.Status != 0 {
				fmt.Fprintf(w, "           HTTP %d | %s | %d bytes read\n", obs.Status, obs.ContentType, obs.BodyBytes)
			}
			fmt.Fprintf(w, "           %s\n", obs.Error)
			return
		}
	}
}

func runInspect(ctx context.Context, args []string, out, errOut io.Writer, color bool) int {
	cfg := Config{Body: "{}", Field: "accepted", Requests: 2, Rounds: 1}
	flags := flag.NewFlagSet("inspect", flag.ContinueOnError)
	flags.SetOutput(errOut)

	flags.StringVar(&cfg.URL, "url", "", "authorized HTTP(S) endpoint")
	flags.BoolVar(&cfg.Authorized, "authorized", false, "confirm permission to inspect this URL")
	flags.DurationVar(&cfg.Timeout, "timeout", 5*time.Second, "request timeout (up to 30s)")
	asJSON := flags.Bool("json", false, "emit JSON only")

	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(errOut, "unexpected positional argument")
		return 2
	}

	result, err := inspect(ctx, cfg)
	if err != nil {
		fmt.Fprintln(errOut, err)
		return 2
	}
	if *asJSON {
		if err := json.NewEncoder(out).Encode(result); err != nil {
			return 2
		}
		return 0
	}

	banner(out, color)
	fmt.Fprintf(out, "  Target   %s\n", result.Target)
	fmt.Fprintf(out, "  Method   GET\n  HTTP     %d\n", result.Status)
	fmt.Fprintf(out, "  Type     %s\n  Format   %s\n", result.ContentType, result.Format)
	fmt.Fprintf(out, "  Size     %d bytes read\n", result.BodyBytes)
	if result.Truncated {
		fmt.Fprintln(out, "  Note     Response exceeds inspection limit.")
	}
	fmt.Fprintln(out, "  Result   INSPECTION ONLY (no race test performed)")
	return 0
}
