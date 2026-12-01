package main

import (
	"encoding/json"
	"net/http"
	"sync"
	"time"
)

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

