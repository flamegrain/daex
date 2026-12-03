package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

func prepareSSEHeaders(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
}

func writeSSEEvent(w http.ResponseWriter, flusher http.Flusher, eventName string, payload any) error {
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", eventName, string(b)); err != nil {
		return err
	}
	flusher.Flush()
	return nil
}

// startJournalStream launches `journalctl -u <service> -n <lines> -f --no-pager` tied to ctx.
// When ctx is canceled, exec.CommandContext terminates the child process cleanly.
func startJournalStream(ctx context.Context, serviceName string, initialLines int) (<-chan string, func(), error) {
	if initialLines <= 0 || initialLines > 1000 {
		initialLines = 150
	}
	cmd := exec.CommandContext(ctx, "journalctl", "-u", serviceName, "-n", strconv.Itoa(initialLines), "-f", "--no-pager")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, nil, err
	}

	lineCh := make(chan string, 128)
	done := make(chan struct{})
	go func() {
		defer close(lineCh)
		defer close(done)
		scanner := bufio.NewScanner(stdout)
		scanner.Buffer(make([]byte, 0, 64*1024), 512*1024)
		for scanner.Scan() {
			text := strings.TrimSpace(scanner.Text())
			if text == "" {
				continue
			}
			select {
			case lineCh <- text:
			case <-ctx.Done():
				return
			}
		}
	}()

	cleanup := func() {
		_ = cmd.Wait()
		<-done
	}
	return lineCh, cleanup, nil
}

// handleStreamLogs streams real-time dae logs via Server-Sent Events (SSE).
func handleStreamLogs(opts Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "streaming unsupported"})
			return
		}

		serviceName := opts.DaeService
		if serviceName == "" {
			serviceName = "dae"
		}

		prepareSSEHeaders(w)
		w.WriteHeader(http.StatusOK)
		flusher.Flush()

		ctx := r.Context()
		lineCh, cleanup, err := startJournalStream(ctx, serviceName, 200)
		if err != nil {
			// Fallback to one-shot snapshot if journalctl is unavailable
			entries, source := getDaeLogs(serviceName, 200)
			_ = writeSSEEvent(w, flusher, "meta", map[string]any{
				"source": source,
				"mode":   "snapshot",
				"time":   time.Now().Format("15:04:05"),
			})
			for _, e := range entries {
				if wErr := writeSSEEvent(w, flusher, "log", e); wErr != nil {
					return
				}
			}
			return
		}
		defer cleanup()

		_ = writeSSEEvent(w, flusher, "meta", map[string]any{
			"source": "journalctl SSE (" + serviceName + ")",
			"mode":   "sse",
			"time":   time.Now().Format("15:04:05"),
		})

		keepalive := time.NewTicker(20 * time.Second)
		defer keepalive.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-keepalive.C:
				if _, wErr := fmt.Fprint(w, ": keepalive\n\n"); wErr != nil {
					return
				}
				flusher.Flush()
			case line, open := <-lineCh:
				if !open {
					return
				}
				entry := parseLogLine(line)
				if wErr := writeSSEEvent(w, flusher, "log", entry); wErr != nil {
					return
				}
			}
		}
	}
}

// handleStreamConnectionsAudit streams real-time parsed connection audit events via SSE.
func handleStreamConnectionsAudit(opts Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "streaming unsupported"})
			return
		}

		serviceName := opts.DaeService
		if serviceName == "" {
			serviceName = "dae"
		}

		prepareSSEHeaders(w)
		w.WriteHeader(http.StatusOK)
		flusher.Flush()

		ctx := r.Context()
		lineCh, cleanup, err := startJournalStream(ctx, serviceName, 400)
		if err != nil {
			items := parseConnectionEventsFromLogs(serviceName, 200)
			_ = writeSSEEvent(w, flusher, "meta", map[string]any{
				"mode": "snapshot",
				"time": time.Now().Format("15:04:05"),
			})
			for i := len(items) - 1; i >= 0; i-- {
				if wErr := writeSSEEvent(w, flusher, "connection", items[i]); wErr != nil {
					return
				}
			}
			return
		}
		defer cleanup()

		_ = writeSSEEvent(w, flusher, "meta", map[string]any{
			"mode": "sse",
			"time": time.Now().Format("15:04:05"),
		})

		keepalive := time.NewTicker(20 * time.Second)
		defer keepalive.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-keepalive.C:
				if _, wErr := fmt.Fprint(w, ": keepalive\n\n"); wErr != nil {
					return
				}
				flusher.Flush()
			case line, open := <-lineCh:
				if !open {
					return
				}
				entry := parseLogLine(line)
				if item, matched := parseLogEntryToConnection(entry); matched {
					if wErr := writeSSEEvent(w, flusher, "connection", item); wErr != nil {
						return
					}
				}
			}
		}
	}
}
