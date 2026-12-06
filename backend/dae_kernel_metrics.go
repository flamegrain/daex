package main

import (
	"context"
	"net/http"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// KernelNodeMetric stores actual dae kernel health-check measurements parsed from runtime logs.
type KernelNodeMetric struct {
	Node      string `json:"node"`
	LatencyMs int    `json:"latencyMs"`
	Alive     bool   `json:"alive"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

var (
	reDaeCheckNode    = regexp.MustCompile(`(?i)(?:node|name|tag)=["']?([^"'\s,]+)["']?`)
	reDaeCheckLatency = regexp.MustCompile(`(?i)(?:latency|delay|rtt|moving_avg|avg)=([0-9]+(?:\.[0-9]+)?)\s*(ms|µs|us|s)`)
)

func parseKernelMetricsFromLines(lines []string) map[string]KernelNodeMetric {
	out := make(map[string]KernelNodeMetric)
	for _, line := range lines {
		mNode := reDaeCheckNode.FindStringSubmatch(line)
		mLat := reDaeCheckLatency.FindStringSubmatch(line)
		if len(mNode) < 2 || len(mLat) < 3 {
			continue
		}
		val, err := strconv.ParseFloat(mLat[1], 64)
		if err != nil {
			continue
		}
		unit := strings.ToLower(mLat[2])
		ms := int(val)
		switch unit {
		case "s":
			ms = int(val * 1000)
		case "us", "µs":
			ms = int(val / 1000)
			if ms < 1 {
				ms = 1
			}
		}
		nodeName := strings.TrimSpace(mNode[1])
		out[nodeName] = KernelNodeMetric{
			Node:      nodeName,
			LatencyMs: ms,
			Alive:     !strings.Contains(strings.ToLower(line), "dead") && !strings.Contains(strings.ToLower(line), "fail"),
		}
	}
	return out
}

func handleGetKernelNodeMetrics(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()

		var lines []string
		if out, err := exec.CommandContext(ctx, "journalctl", "-u", o.DaeService, "-n", "400", "--no-pager").Output(); err == nil {
			lines = strings.Split(string(out), "\n")
		}
		metrics := parseKernelMetricsFromLines(lines)
		_, hasSingBox := exec.LookPath("sing-box")
		_, hasXray := exec.LookPath("xray")

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"metrics": metrics,
			"helpers": map[string]bool{
				"singBox": hasSingBox == nil,
				"xray":    hasXray == nil,
			},
		})
	}
}
