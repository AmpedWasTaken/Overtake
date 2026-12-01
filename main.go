package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/signal"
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

// The demo models a logical check-then-act race without a Go memory data race.
func fixture(vulnerable bool) http.Handler {
	var mu sync.Mutex
	seen:=map[string]bool{}
	return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		id:=r.Header.Get("X-Overtake-Trial")
		if r.Method!=http.MethodPost || id=="" {
			http.Error(w,"invalid fixture request",http.StatusBadRequest)
			return
		}
		mu.Lock()
		accepted:=!seen[id]
		if vulnerable && accepted {
			mu.Unlock()
			time.Sleep(40*time.Millisecond)
			mu.Lock()
		}
		if accepted {seen[id]=true}
		mu.Unlock()
		w.Header().Set("Content-Type","application/json")
		if !accepted {w.WriteHeader(http.StatusConflict)}
		_ = json.NewEncoder(w).Encode(map[string]bool{"accepted":accepted})
	})
}

func banner(w io.Writer, color bool) {
	if color {
		fmt.Fprintln(w,"\n  \x1b[1;38;2;239;68;68m//\x1b[0m  \x1b[1;3;97mOVERTAKE\x1b[0m")
		fmt.Fprintln(w,"  \x1b[38;2;156;163;175mHTTP Race Condition Scanner\x1b[0m")
	} else {
		fmt.Fprintln(w,"\n  //  OVERTAKE")
		fmt.Fprintln(w,"  HTTP Race Condition Scanner")
	}
	fmt.Fprintln(w)
}

func show(w io.Writer,r Report, color bool) {
	fmt.Fprintf(w,"  Target   %s\n",r.Target)
	fmt.Fprintf(w,"  Version  %s | success field: %q\n",r.Version,r.Field)
	for i,t:=range r.Trials {
		b,bok:=count(t.Baseline)
		c,cok:=count(t.Concurrent)
		if len(t.Concurrent)==0 {
			fmt.Fprintf(w,"  Lap %d    INCONCLUSIVE: concurrent phase skipped\n",i+1)
			if bok {fmt.Fprintf(w,"           baseline accepted %d/%d; expected exactly 1\n",b,len(t.Baseline))}
			for _, obs := range t.Baseline {
				if obs.Error != "" {fmt.Fprintf(w,"           %s\n",obs.Error); break}
			}
			continue
		}
		if !bok || !cok {
			fmt.Fprintf(w,"  Lap %d    %s (invalid observation)\n",i+1,t.Outcome)
			for _, group := range [][]Observation{t.Baseline,t.Concurrent} {
				for _, obs := range group {
					if obs.Error != "" {fmt.Fprintf(w,"           %s\n",obs.Error); break}
				}
			}
			continue
		}
		fmt.Fprintf(w,"  Lap %d    baseline %d/%d | concurrent %d/%d | %s\n",i+1,b,len(t.Baseline),c,len(t.Concurrent),t.Outcome)
	}
	v:=strings.ToUpper(strings.ReplaceAll(r.Verdict,"_"," "))
	if color {
		code:="33"
		if r.Verdict=="not_observed" {code="32"} else if strings.Contains(r.Verdict,"candidate") {code="31"}
		v="\x1b["+code+"m"+v+"\x1b[0m"
	}
	fmt.Fprintf(w,"  Result   %s\n",v)
	fmt.Fprintf(w,"  Summary  %d candidate | %d not observed | %d inconclusive | %d requests\n",r.Summary.CandidateTrials,r.Summary.CleanTrials,r.Summary.InconclusiveTrials,r.Summary.RequestsAttempted)
	switch r.Verdict {
	case "candidate","repeated_candidate":
		fmt.Fprintln(w,"  Next     Verify the result against authoritative server-side state.")
	case "not_observed":
		fmt.Fprintln(w,"  Next     No candidate observed in these trials; not proof of safety.")
	default:
		fmt.Fprintln(w,"  Next     Review the baseline, response contract and errors before retesting.")
	}
	fmt.Fprintln(w)
}

func run(ctx context.Context,args []string,out,errOut io.Writer,color bool) int {
	if len(args)==0 || args[0]=="help" || args[0]=="--help" || args[0]=="-h" {
		banner(out,color)
		fmt.Fprintln(out,"  Usage: overtake demo | scan --url URL [--json] | version")
		fmt.Fprintln(out,"  Run 'overtake scan --help' for flags.")
		fmt.Fprintf(out,"  Version: %s\n",version)
		fmt.Fprintln(out,"  Remote tests require explicit permission and --authorized.")
		return 0
	}
	if args[0]=="version" || args[0]=="--version" {
		fmt.Fprintln(out,version)
		return 0
	}
	if args[0]!="scan" && args[0]!="demo" {
		fmt.Fprintln(errOut,"unknown command; use overtake help")
		return 2
	}
	flags:=flag.NewFlagSet(args[0],flag.ContinueOnError)
	flags.SetOutput(errOut)
	asJSON:=flags.Bool("json",false,"emit JSON only")
	strict:=flags.Bool("strict",false,"exit 1 for candidates or 3 for inconclusive results")
	var c Config
	var dryRun bool
	flags.DurationVar(&c.Timeout,"timeout",5*time.Second,"per-request timeout (up to 30s)")
	flags.IntVar(&c.Requests,"requests",4,"requests per trial (2–8)")
	flags.IntVar(&c.Rounds,"rounds",3,"trial pairs (1–3)")
	c.Body="{}"
	c.Field="accepted"
	if args[0]=="scan" {
		flags.StringVar(&c.URL,"url","","authorized HTTP(S) test endpoint")
		flags.BoolVar(&c.Authorized,"authorized",false,"confirm permission to test this exact URL and disposable state")
		flags.BoolVar(&dryRun,"dry-run",false,"validate configuration and print request budget without network access")
		flags.StringVar(&c.Body,"body","{}","JSON request body")
		flags.StringVar(&c.Field,"field","accepted","top-level boolean success field")
	}
	if err:=flags.Parse(args[1:]);err!=nil {
		if errors.Is(err,flag.ErrHelp) {return 0}
		return 2
	}
	if flags.NArg()!=0 {fmt.Fprintln(errOut,"unexpected positional argument");return 2}
	if dryRun {
		if err := validate(c); err != nil {fmt.Fprintln(errOut,err);return 2}
		if *asJSON {
			if err := json.NewEncoder(out).Encode(map[string]any{"dry_run":true,"max_requests":2*c.Requests*c.Rounds,"timeout":c.Timeout.String()});err!=nil {return 2}
		} else {
			banner(out,color)
			fmt.Fprintf(out,"  DRY RUN: configuration valid; no requests sent.\n  Maximum requests: %d | per-request timeout: %s\n",2*c.Requests*c.Rounds,c.Timeout)
		}
		return 0
	}
	if !*asJSON {banner(out,color)}
	var reports []Report
	if args[0]=="demo" {
		mux:=http.NewServeMux()
		mux.Handle("/vulnerable",fixture(true))
		mux.Handle("/safe",fixture(false))
		s:=httptest.NewServer(mux)
		defer s.Close()
		for _,p:=range []string{"/vulnerable","/safe"} {
			c.URL=s.URL+p
			r,err:=scan(ctx,c)
			if err!=nil {fmt.Fprintln(errOut,err);return 2}
			reports=append(reports,r)
		}
	} else {
		r,err:=scan(ctx,c)
		if err!=nil {fmt.Fprintln(errOut,err);return 2}
		reports=append(reports,r)
	}
	if *asJSON {
		e:=json.NewEncoder(out)
		e.SetIndent("","  ")
		var value any=reports
		if args[0]=="scan" {value=reports[0]}
		if err:=e.Encode(value);err!=nil {fmt.Fprintln(errOut,"could not write JSON report");return 2}
	} else {
		for _,r:=range reports {show(out,r,color)}
	}
	if *strict {
		for _, r := range reports {
			if r.Verdict == "candidate" || r.Verdict == "repeated_candidate" {return 1}
		}
		for _, r := range reports {
			if r.Verdict == "inconclusive" {return 3}
		}
	}
	return 0
}

func main() {
	ctx,stop:=signal.NotifyContext(context.Background(),os.Interrupt)
	defer stop()
	info,err:=os.Stdout.Stat()
	color:=err==nil && info.Mode()&os.ModeCharDevice!=0 && os.Getenv("TERM")!="dumb"
	_,noColor:=os.LookupEnv("NO_COLOR")
	os.Exit(run(ctx,os.Args[1:],os.Stdout,os.Stderr,color&&!noColor))
}
