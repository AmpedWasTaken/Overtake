package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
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

func BenchmarkParseSuccess(b *testing.B) {
	body:=[]byte("{\"accepted\":true,\"metadata\":{\"status\":\"ok\"}}")
	b.ReportAllocs()
	for i:=0;i<b.N;i++ {
		ok,err:=parseSuccess(body,"accepted")
		if err!=nil || !ok {b.Fatal("unexpected result")}
	}
}
