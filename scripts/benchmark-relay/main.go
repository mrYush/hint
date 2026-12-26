// Command benchmark-relay connects an isolated client to the controller over stdio.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"sync"
	"time"
)

type relay struct {
	mu     sync.Mutex
	frames *bufio.Scanner
	out    *json.Encoder
}

type frame struct {
	Kind    string
	Status  int
	Headers map[string]string
	Body    []byte
}

func (s *relay) send(v any) {
	if err := s.out.Encode(v); err != nil {
		os.Exit(1)
	}
}

func (s *relay) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" || r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer trial-local" {
		http.Error(w, "unsupported route", http.StatusForbidden)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 24<<20))
	if err != nil || !json.Valid(body) {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}
	if r.Context().Err() != nil {
		return
	}
	start := time.Now()
	timings := map[string]int64{}
	s.send(json.RawMessage(body))
	// Drain cancelled requests through their terminal frame before admitting a retry.
	var cancel sync.Once
	notify := func() { cancel.Do(func() { s.send("cancel") }) }
	stop := context.AfterFunc(r.Context(), notify)
	defer func() {
		if !stop() {
			notify()
		}
		s.send(timings)
	}()
	rc := http.NewResponseController(w)
	started, failed := false, false
	for s.frames.Scan() {
		var f frame
		if json.Unmarshal(s.frames.Bytes(), &f) != nil {
			os.Exit(1)
		}
		if f.Kind == "abort" {
			panic(http.ErrAbortHandler)
		}
		if f.Kind == "end" {
			if !started || failed {
				panic(http.ErrAbortHandler)
			}
			return
		}
		if failed || r.Context().Err() != nil {
			continue
		}
		if err := rc.SetWriteDeadline(time.Now().Add(15 * time.Second)); err != nil {
			os.Exit(1)
		}
		switch f.Kind {
		case "headers":
			if started || f.Status < 200 || f.Status > 599 {
				os.Exit(1)
			}
			for _, name := range []string{"Content-Type", "Retry-After", "Cache-Control"} {
				if value := f.Headers[name]; value != "" {
					w.Header().Set(name, value)
				}
			}
			w.WriteHeader(f.Status)
			started = true
		case "chunk":
			if !started {
				os.Exit(1)
			}
			_, err = w.Write(f.Body)
		default:
			os.Exit(1)
		}
		if err != nil || rc.Flush() != nil {
			failed = true
			notify()
		} else {
			if _, ok := timings[f.Kind]; !ok {
				timings[f.Kind] = time.Since(start).Milliseconds()
			}
			timings["flushed_bytes"] += int64(len(f.Body))
		}
		if err := rc.SetWriteDeadline(time.Time{}); err != nil {
			failed = true
			notify()
		}
	}
	os.Exit(1)
}

func main() {
	port := flag.Uint("port", 8167, "loopback port (zero selects a fixture port)")
	flag.Parse()
	l, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		panic(err)
	}
	scan := bufio.NewScanner(os.Stdin)
	scan.Buffer(nil, 128<<10)
	srv := http.Server{ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 60 * time.Second, Handler: &relay{frames: scan, out: json.NewEncoder(os.Stdout)}}
	fmt.Println("stream-v1", l.Addr())
	if err = srv.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
		panic(err)
	}
}
