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
	"time"
)

func TestRemoteURLValidation(t *testing.T) {
	for _, u := range []string{"https://staging.example.test/test", "http://192.0.2.5:8080/test", "https://[2001:db8::1]/test", "http://localhost:8000/test"} {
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

func TestSummaryAndOutput(t *testing.T) {
	s:=httptest.NewServer(fixture(false))
	defer s.Close()
	r,err:=scan(context.Background(),Config{URL:s.URL,Body:"{}",Field:"accepted",Requests:2,Rounds:2})
	if err!=nil || r.Summary.CleanTrials!=2 || r.Summary.RequestsAttempted!=8 || r.Summary.CandidateTrials!=0 || r.Summary.InconclusiveTrials!=0 {
		t.Fatalf("%+v %v",r,err)
	}
	var out bytes.Buffer
	show(&out,r,false)
	if !strings.Contains(out.String(),"8 requests") || !strings.Contains(out.String(),"not proof of safety") {t.Fatal(out.String())}
}

func TestTimeoutBound(t *testing.T) {
	c:=Config{URL:"http://127.0.0.1:8080",Body:"{}",Field:"accepted",Requests:2,Rounds:1,Timeout:31*time.Second}
	if validate(c)==nil {t.Fatal("oversized timeout accepted")}
}
