package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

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
	s := httptest.NewServer(fixture(false))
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
