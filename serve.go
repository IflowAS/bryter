package main

import (
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"time"
)

// runServe implements `bryter serve <dir> <port>`: a plain static file
// server, used for the forms folder so nobody needs PHP or Python installed.
// It runs as an ordinary child process, so requests show up in the log pane.
func runServe(args []string) {
	if len(args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: bryter serve <dir> <port>")
		os.Exit(2)
	}
	dir := expandHome(args[0])
	port, err := strconv.Atoi(args[1])
	if err != nil || port <= 0 || port > 65535 {
		fmt.Fprintf(os.Stderr, "serve: invalid port %q\n", args[1])
		os.Exit(2)
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		fmt.Fprintf(os.Stderr, "serve: %s is not a directory\n", dir)
		os.Exit(1)
	}

	log.SetFlags(log.Ltime)
	files := http.FileServer(http.Dir(dir))
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		w.Header().Set("Cache-Control", "no-store") // always serve fresh edits
		files.ServeHTTP(rec, r)
		log.Printf("%d %s %s %s", rec.status, r.Method, r.URL.Path, time.Since(start).Round(time.Millisecond))
	})

	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatalf("serve: %v", err)
	}
	log.Printf("serving %s on http://localhost:%d", dir, port)
	log.Fatal(http.Serve(ln, handler))
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}
