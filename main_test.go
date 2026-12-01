package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestScope(t *testing.T) {
	for _,u:=range []string{"https://example.com","http://localhost:80","http://127.0.0.1.evil.test","http://user@127.0.0.1","file:///tmp/test"} {
		if validate(Config{URL:u,Body:"{}",Field:"accepted",Requests:4,Rounds:3})==nil {
			t.Errorf("accepted out-of-scope target %s",u)
		}
	}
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

func TestSafeFixture(t *testing.T) {
	s:=httptest.NewServer(fixture(false))
	defer s.Close()
	r,err:=scan(context.Background(),Config{URL:s.URL,Body:"{}",Field:"accepted",Requests:4,Rounds:2})
	if err!=nil || r.Verdict!="not_observed" {t.Fatalf("%+v %v",r,err)}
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

func TestBannerAndJSON(t *testing.T) {
	var out,errOut bytes.Buffer
	if run(context.Background(),[]string{"help"},&out,&errOut,false)!=0 ||
		!strings.Contains(out.String(),"//  OVERTAKE") || strings.Contains(out.String(),"\x1b") {
		t.Fatal(out.String())
	}
	out.Reset()
	if run(context.Background(),[]string{"demo","--json","--rounds","1"},&out,&errOut,true)!=0 {
		t.Fatal(errOut.String())
	}
	var reports []Report
	if err:=json.Unmarshal(out.Bytes(),&reports);err!=nil || len(reports)!=2 {
		t.Fatalf("invalid JSON output: %v",err)
	}
	if reports[1].Verdict!="not_observed" {t.Fatalf("%+v",reports[1])}
}
