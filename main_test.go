package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestVerdictOutput(t *testing.T) {
	for _, tc := range []struct {
		verdict string
		label string
		next string
	}{
		{"candidate", "CANDIDATE", "Verify the result"},
		{"repeated_candidate", "REPEATED CANDIDATE", "Verify the result"},
		{"not_observed", "NOT OBSERVED", "not proof of safety"},
		{"inconclusive", "INCONCLUSIVE", "Review the baseline"},
	} {
		var out bytes.Buffer
		show(&out, Report{Version:version, Verdict:tc.verdict}, false)
		for _, want := range []string{tc.label,tc.next,version} {
			if !strings.Contains(out.String(),want) {t.Errorf("%s: missing %q in %s",tc.verdict,want,out.String())}
		}
		if strings.Contains(out.String(),"\x1b") {t.Fatal("unexpected color in plain output")}
	}
}

func TestInvalidBaselineExplained(t *testing.T) {
	s:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		_,_=w.Write([]byte("{\"accepted\":false}"))
	}))
	defer s.Close()
	r,err:=scan(context.Background(),Config{URL:s.URL,Body:"{}",Field:"accepted",Requests:2,Rounds:1})
	if err!=nil {t.Fatal(err)}
	var out bytes.Buffer
	show(&out,r,false)
	if !strings.Contains(out.String(),"baseline accepted 0/2; expected exactly 1") || r.Verdict!="inconclusive" {
		t.Fatalf("%s %+v",out.String(),r)
	}
}

func TestStrictInconclusive(t *testing.T) {
	s:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		_,_=w.Write([]byte("{\"accepted\":false}"))
	}))
	defer s.Close()
	var out,errOut bytes.Buffer
	code:=run(context.Background(),[]string{"scan","--url",s.URL,"--rounds","1","--strict"},&out,&errOut,false)
	if code!=3 {t.Fatalf("expected 3, got %d: %s",code,errOut.String())}
}

func TestBannerAndJSON(t *testing.T) {
	var out,errOut bytes.Buffer
	if run(context.Background(),[]string{"help"},&out,&errOut,false)!=0 ||
		!strings.Contains(out.String(),"//  OVERTAKE") || strings.Contains(out.String(),"\x1b") {
		t.Fatal(out.String())
	}
	out.Reset()
	s:=httptest.NewServer(safeFixture())
	defer s.Close()
	if run(context.Background(),[]string{"scan","--url",s.URL,"--json","--rounds","1"},&out,&errOut,true)!=0 {
		t.Fatal(errOut.String())
	}
	var report Report
	if err:=json.Unmarshal(out.Bytes(),&report);err!=nil || report.Verdict!="not_observed" {
		t.Fatalf("invalid JSON report: %+v %v",report,err)
	}
}

func TestUnknownCommand(t *testing.T) {
	var out,errOut bytes.Buffer
	if code:=run(context.Background(),[]string{"unknown"},&out,&errOut,false);code!=2 {
		t.Fatalf("expected exit 2, got %d",code)
	}
}

func TestDryRunDoesNotSendRequests(t *testing.T) {
	var calls atomic.Int32
	s:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){calls.Add(1)}))
	defer s.Close()
	var out, errOut bytes.Buffer
	code:=run(context.Background(),[]string{"scan","--url",s.URL,"--dry-run","--json"},&out,&errOut,false)
	var result struct {DryRun bool `json:"dry_run"`; MaxRequests int `json:"max_requests"`}
	if code!=0 || json.Unmarshal(out.Bytes(),&result)!=nil || !result.DryRun || result.MaxRequests!=24 || calls.Load()!=0 {
		t.Fatalf("code=%d output=%s errors=%s requests=%d",code,out.String(),errOut.String(),calls.Load())
	}
}
