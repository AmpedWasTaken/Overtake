package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestRemoteURLValidation(t *testing.T) {
	for _, u := range []string{"https://staging.example.test/test", "http://192.0.2.5:8080/test", "https://[2001:db8::1]/test", "http://localhost:8000/test", "http://127.0.0.1.evil.test"} {
		c := Config{URL:u, Body:"{}", Field:"accepted", Requests:4, Rounds:3, Authorized:true}
		if err:=validate(c);err!=nil {t.Errorf("%s: %v",u,err)}
		c.Authorized=false
		if validate(c)==nil {t.Errorf("missing authorization accepted for %s",u)}
	}
	for _, u := range []string{"file:///tmp/test", "http://user:pass@staging.example.test/", "http://:8080/", "https://staging.example.test/#fragment"} {
		if validate(Config{URL:u,Body:"{}",Field:"accepted",Requests:4,Rounds:3,Authorized:true})==nil {
			t.Errorf("invalid URL accepted: %s",u)
		}
	}
}

func TestTimeoutBound(t *testing.T) {
	c:=Config{URL:"http://127.0.0.1:8080",Body:"{}",Field:"accepted",Requests:2,Rounds:1,Timeout:31*time.Second}
	if validate(c)==nil {t.Fatal("oversized timeout accepted")}
}

func TestClassify(t *testing.T) {
	yes,no,bad:=Observation{Accepted:true},Observation{},Observation{Error:"bad response"}
	tests:=[]struct{b,c []Observation; want string}{
		{[]Observation{yes,no},[]Observation{yes,yes},"candidate"},
		{[]Observation{yes,no},[]Observation{yes,no},"not_observed"},
		{[]Observation{yes,yes},[]Observation{yes,yes},"inconclusive"},
		{[]Observation{yes,no},[]Observation{yes,bad},"inconclusive"},
		{[]Observation{yes,no},[]Observation{no,no},"inconclusive"},
	}
	for _,tc:=range tests {
		if got:=classify(Trial{Baseline:tc.b,Concurrent:tc.c});got!=tc.want {
			t.Errorf("got %s, want %s",got,tc.want)
		}
	}
}

func TestParseSuccess(t *testing.T) {
	tests := []struct {
		body string
		want bool
		valid bool
	}{
		{`{"accepted":true}`, true, true},
		{`{"accepted":false,"meta":{"accepted":true}}`, false, true},
		{`{"accepted":false,"accepted":true}`, false, false},
		{`{"accepted":null}`, false, false},
		{`{"accepted":"true"}`, false, false},
		{`{"other":true}`, false, false},
		{`{"accepted":true}{}`, false, false},
		{`["accepted",true]`, false, false},
		{`{"accepted":true`, false, false},
	}
	for _, tc := range tests {
		got, err := parseSuccess([]byte(tc.body), "accepted")
		if (err == nil) != tc.valid || (tc.valid && got != tc.want) {
			t.Errorf("%s: got %v, error %v", tc.body, got, err)
		}
	}
}

func TestMalformedAndRedirect(t *testing.T) {
	for _,status:=range []int{200,302,500} {
		s:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
			w.Header().Set("Location","https://example.com")
			w.WriteHeader(status)
			_,_=w.Write([]byte("{\"accepted\":\"true\"}"))
		}))
		r,err:=scan(context.Background(),Config{URL:s.URL,Body:"{}",Field:"accepted",Requests:2,Rounds:1})
		s.Close()
		if err!=nil || r.Verdict!="inconclusive" {t.Fatalf("%+v %v",r,err)}
	}
}

func TestInvalidBaselineSkipsConcurrent(t *testing.T) {
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"accepted":true}`))
	}))
	defer s.Close()
	r, err := scan(context.Background(), Config{URL:s.URL+"?token=private", Body:"{}", Field:"accepted", Requests:4, Rounds:1})
	if err != nil || r.Verdict != "inconclusive" || calls.Load() != 4 || len(r.Trials[0].Concurrent) != 0 {
		t.Fatalf("report=%+v calls=%d err=%v",r,calls.Load(),err)
	}
	if strings.Contains(r.Target,"private") {t.Fatal("query leaked")}
}

func TestConflictCannotCountAsSuccess(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_,_ = w.Write([]byte(`{"accepted":true}`))
	}))
	defer s.Close()
	r,err := scan(context.Background(),Config{URL:s.URL,Body:"{}",Field:"accepted",Requests:2,Rounds:1})
	if err != nil || r.Verdict != "inconclusive" {t.Fatalf("%+v %v",r,err)}
}

func TestStrictAndCancellation(t *testing.T) {
	s := httptest.NewServer(safeFixture())
	defer s.Close()
	var out, errOut bytes.Buffer
	if code := run(context.Background(),[]string{"scan","--url",s.URL,"--strict","--json","--rounds","1"},&out,&errOut,false); code != 0 {
		t.Fatalf("code=%d %s",code,errOut.String())
	}
	ctx,cancel := context.WithCancel(context.Background())
	cancel()
	if _,err := scan(ctx,Config{URL:s.URL,Body:"{}",Field:"accepted",Requests:2,Rounds:1}); err == nil {
		t.Fatal("expected cancellation")
	}
}

func TestSummaryAndOutput(t *testing.T) {
	s:=httptest.NewServer(safeFixture())
	defer s.Close()
	r,err:=scan(context.Background(),Config{URL:s.URL,Body:"{}",Field:"accepted",Requests:2,Rounds:2})
	if err!=nil || r.Summary.CleanTrials!=2 || r.Summary.RequestsAttempted!=8 || r.Summary.CandidateTrials!=0 || r.Summary.InconclusiveTrials!=0 {
		t.Fatalf("%+v %v",r,err)
	}
	var out bytes.Buffer
	show(&out,r,false)
	if !strings.Contains(out.String(),"8 requests") || !strings.Contains(out.String(),"not proof of safety") {t.Fatal(out.String())}
}

func BenchmarkParseSuccess(b *testing.B) {
	body:=[]byte("{\"accepted\":true,\"metadata\":{\"status\":\"ok\"}}")
	b.ReportAllocs()
	for i:=0;i<b.N;i++ {
		ok,err:=parseSuccess(body,"accepted")
		if err!=nil || !ok {b.Fatal("unexpected result")}
	}
}

func safeFixture() http.Handler {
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
		seen[id]=true
		mu.Unlock()
		w.Header().Set("Content-Type","application/json")
		if !accepted {w.WriteHeader(http.StatusConflict)}
		_ = json.NewEncoder(w).Encode(map[string]bool{"accepted":accepted})
	})
}
