package main

import (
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

const version = "0.3.1"
const maxBody = 64 << 10

type Config struct {
	URL string
	Body string
	Field string
	Requests int
	Rounds int
	Authorized bool
	Timeout time.Duration
}

type Observation struct {
	Status int    `json:"status,omitempty"`
	Accepted bool `json:"accepted"`
	Millis int64  `json:"duration_ms"`
	Error string  `json:"error,omitempty"`
}

type Trial struct {
	Baseline []Observation `json:"baseline"`
	Concurrent []Observation `json:"concurrent"`
	Outcome string `json:"outcome"`
}

type Report struct {
	Version string `json:"version"`
	Target string `json:"target"`
	Field string `json:"success_field"`
	Trials []Trial `json:"trials"`
	Verdict string `json:"verdict"`
	Summary Summary `json:"summary"`
}

type Summary struct {
	CandidateTrials int `json:"candidate_trials"`
	CleanTrials int `json:"not_observed_trials"`
	InconclusiveTrials int `json:"inconclusive_trials"`
	RequestsAttempted int `json:"requests_attempted"`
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
		return errors.New("requests must be 2–8 and rounds 1–3")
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

func scan(ctx context.Context, c Config) (Report, error) {
	r := Report{Version:version, Field:c.Field}
	if err := validate(c); err != nil {
		return r, err
	}
	u, _ := url.Parse(c.URL)
	u.RawQuery = ""
	u.ForceQuery = false
	r.Target = u.String()
	transport := &http.Transport{Proxy:nil, MaxConnsPerHost:c.Requests,
		IdleConnTimeout:5*time.Second}
	defer transport.CloseIdleConnections()
	timeout := c.Timeout
	if timeout == 0 {timeout = 5*time.Second}
	client := &http.Client{Transport:transport, Timeout:timeout,
		CheckRedirect:func(*http.Request, []*http.Request) error {return http.ErrUseLastResponse}}
	candidates, clean := 0, 0
	for i:=0; i<c.Rounds; i++ {
		if err:=ctx.Err(); err!=nil {return r,err}
		bid, err := trialID()
		if err != nil {return r,err}
		cid, err := trialID()
		if err != nil {return r,err}
		t := Trial{Baseline:make([]Observation,c.Requests), Concurrent:make([]Observation,c.Requests)}
		for j := range t.Baseline {
			if err := ctx.Err(); err != nil {return r, err}
			t.Baseline[j] = observe(ctx,client,c,bid)
		}
		if n, ok := count(t.Baseline); !ok || n != 1 {
			t.Concurrent = nil
			t.Outcome = "inconclusive"
			r.Trials = append(r.Trials,t)
			continue
		}
		var wg sync.WaitGroup
		for j := range t.Concurrent {
			wg.Add(1)
			go func(j int) {
				defer wg.Done()
				t.Concurrent[j] = observe(ctx,client,c,cid)
			}(j)
		}
		wg.Wait()
		if err:=ctx.Err(); err!=nil {return r,err}
		t.Outcome = classify(t)
		switch t.Outcome {
		case "candidate": candidates++
		case "not_observed": clean++
		}
		r.Trials=append(r.Trials,t)
	}
	for _, t := range r.Trials {
		r.Summary.RequestsAttempted += len(t.Baseline)+len(t.Concurrent)
		switch t.Outcome {
		case "candidate": r.Summary.CandidateTrials++
		case "not_observed": r.Summary.CleanTrials++
		default: r.Summary.InconclusiveTrials++
		}
	}
	switch {
	case candidates>=2: r.Verdict="repeated_candidate"
	case candidates==1: r.Verdict="candidate"
	case clean==c.Rounds: r.Verdict="not_observed"
	default: r.Verdict="inconclusive"
	}
	return r,nil
}

