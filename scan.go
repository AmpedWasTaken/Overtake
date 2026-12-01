package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const maxBody = 64 << 10

type Config struct {
	URL        string
	Body       string
	Field      string
	Requests   int
	Rounds     int
	Authorized bool
	Timeout    time.Duration
}

type Observation struct {
	Status   int    `json:"status,omitempty"`
	Accepted bool   `json:"accepted"`
	Millis   int64  `json:"duration_ms"`
	Error    string `json:"error,omitempty"`
}

type Trial struct {
	Baseline   []Observation `json:"baseline"`
	Concurrent []Observation `json:"concurrent"`
	Outcome    string        `json:"outcome"`
}

type Report struct {
	Version string  `json:"version"`
	Target  string  `json:"target"`
	Field   string  `json:"success_field"`
	Trials  []Trial `json:"trials"`
	Verdict string  `json:"verdict"`
	Summary Summary `json:"summary"`
}

type Summary struct {
	CandidateTrials    int `json:"candidate_trials"`
	CleanTrials        int `json:"not_observed_trials"`
	InconclusiveTrials int `json:"inconclusive_trials"`
	RequestsAttempted  int `json:"requests_attempted"`
}

func validate(c Config) error {
	u, err := url.Parse(c.URL)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" ||
		(u.Scheme != "http" && u.Scheme != "https") {
		return errors.New("expected an HTTP(S) URL without credentials or fragment")
	}
	ip := net.ParseIP(u.Hostname())
	if (ip == nil || !ip.IsLoopback()) && !c.Authorized {
		return errors.New("non-loopback URL requires --authorized: confirm explicit permission for state-changing tests")
	}
	if c.Timeout < 0 || c.Timeout > 30*time.Second {
		return errors.New("timeout must not exceed 30 seconds")
	}
	if c.Requests < 2 || c.Requests > 8 || c.Rounds < 1 || c.Rounds > 3 {
		return errors.New("requests must be 2-8 and rounds 1-3")
	}
	if c.Field == "" || len(c.Body) > maxBody || !json.Valid([]byte(c.Body)) {
		return errors.New("expected a nonempty success field and valid JSON body up to 64 KiB")
	}
	return nil
}

func trialID() (string, error) {
	var b [16]byte
	_, err := rand.Read(b[:])
	return hex.EncodeToString(b[:]), err
}

func observe(ctx context.Context, client *http.Client, c Config, id string) (o Observation) {
	start := time.Now()
	defer func() { o.Millis = time.Since(start).Milliseconds() }()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, strings.NewReader(c.Body))
	if err != nil {
		o.Error = err.Error()
		return
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Overtake-Trial", id)
	resp, err := client.Do(req)
	if err != nil {
		o.Error = "HTTP request failed or timed out"
		return
	}
	defer resp.Body.Close()

	o.Status = resp.StatusCode
	if (resp.StatusCode < 200 || resp.StatusCode >= 300) && resp.StatusCode != http.StatusConflict {
		o.Error = fmt.Sprintf("unexpected HTTP status %d (expected 2xx or 409)", resp.StatusCode)
		return
	}

	b, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil || len(b) > maxBody {
		o.Error = "response unreadable or larger than 64 KiB"
		return
	}

	accepted, err := parseSuccess(b, c.Field)
	if err != nil {
		o.Error = err.Error()
		return
	}
	if accepted && resp.StatusCode == http.StatusConflict {
		o.Error = "conflicting success signal and HTTP status"
		return
	}
	o.Accepted = accepted
	return
}

func count(obs []Observation) (int, bool) {
	n := 0
	for _, o := range obs {
		if o.Error != "" {
			return 0, false
		}
		if o.Accepted {
			n++
		}
	}
	return n, true
}

func classify(t Trial) string {
	b, bok := count(t.Baseline)
	c, cok := count(t.Concurrent)
	if !bok || !cok || b != 1 {
		return "inconclusive"
	}
	if c > 1 {
		return "candidate"
	}
	if c != 1 {
		return "inconclusive"
	}
	return "not_observed"
}

func scan(ctx context.Context, cfg Config) (Report, error) {
	report := Report{Version: version, Field: cfg.Field}
	if err := validate(cfg); err != nil {
		return report, err
	}

	// Do not include query parameters in reports.
	target, _ := url.Parse(cfg.URL)
	target.RawQuery = ""
	target.ForceQuery = false
	report.Target = target.String()

	transport := &http.Transport{
		Proxy:            nil,
		MaxConnsPerHost:  cfg.Requests,
		IdleConnTimeout: 5 * time.Second,
	}
	defer transport.CloseIdleConnections()

	timeout := cfg.Timeout
	if timeout == 0 {
		timeout = 5 * time.Second
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	for i := 0; i < cfg.Rounds; i++ {
		if err := ctx.Err(); err != nil {
			return report, err
		}

		baselineID, err := trialID()
		if err != nil {
			return report, err
		}
		concurrentID, err := trialID()
		if err != nil {
			return report, err
		}

		trial := Trial{Baseline: make([]Observation, cfg.Requests)}
		for j := range trial.Baseline {
			if err := ctx.Err(); err != nil {
				return report, err
			}
			trial.Baseline[j] = observe(ctx, client, cfg, baselineID)
		}

		// A valid baseline must allow exactly one operation.
		if accepted, ok := count(trial.Baseline); !ok || accepted != 1 {
			trial.Outcome = "inconclusive"
			report.Trials = append(report.Trials, trial)
			continue
		}

		trial.Concurrent = make([]Observation, cfg.Requests)
		var wg sync.WaitGroup

		for j := range trial.Concurrent {
			wg.Add(1)
			go func(j int) {
				defer wg.Done()
				trial.Concurrent[j] = observe(ctx, client, cfg, concurrentID)
			}(j)
		}
		wg.Wait()

		if err := ctx.Err(); err != nil {
			return report, err
		}

		trial.Outcome = classify(trial)
		report.Trials = append(report.Trials, trial)
	}

	for _, trial := range report.Trials {
		report.Summary.RequestsAttempted += len(trial.Baseline) + len(trial.Concurrent)
		switch trial.Outcome {
		case "candidate":
			report.Summary.CandidateTrials++
		case "not_observed":
			report.Summary.CleanTrials++
		default:
			report.Summary.InconclusiveTrials++
		}
	}

	switch {
	case report.Summary.CandidateTrials >= 2:
		report.Verdict = "repeated_candidate"
	case report.Summary.CandidateTrials == 1:
		report.Verdict = "candidate"
	case report.Summary.CleanTrials == cfg.Rounds:
		report.Verdict = "not_observed"
	default:
		report.Verdict = "inconclusive"
	}

	return report, nil
}

// Reject duplicate success fields rather than trusting the last value.
func parseSuccess(body []byte, field string) (bool, error) {
	d := json.NewDecoder(bytes.NewReader(body))
	t, err := d.Token()
	if err != nil || t != json.Delim('{') {
		return false, errors.New("expected JSON object")
	}
	found := false
	accepted := false
	for d.More() {
		key, err := d.Token()
		if err != nil {
			return false, errors.New("invalid JSON object")
		}
		var value json.RawMessage
		if err := d.Decode(&value); err != nil {
			return false, errors.New("invalid JSON value")
		}
		if key != field {
			continue
		}
		if found {
			return false, errors.New("duplicate success field")
		}
		found = true
		switch string(bytes.TrimSpace(value)) {
		case "true":
			accepted = true
		case "false":
		default:
			return false, errors.New("success field is not boolean")
		}
	}
	t, err = d.Token()
	if err != nil || t != json.Delim('}') {
		return false, errors.New("invalid JSON object")
	}
	if _, err := d.Token(); err != io.EOF {
		return false, errors.New("unexpected trailing JSON data")
	}
	if !found {
		return false, errors.New("success field missing")
	}
	return accepted, nil
}
