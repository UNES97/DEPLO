package api

import (
	"context"
	"log"
	"strconv"
	"strings"
	"time"
)

const (
	sampleEvery = 20 * time.Second
	// keptSamples covers the last hour.
	keptSamples = 180
)

type reading struct {
	Memory float64 `json:"memory"` // megabytes
	CPU    float64 `json:"cpu"`    // percent of one core
}

// sample is one measurement, keyed by "a<app id>" or "d<database id>".
type sample struct {
	At     int64              `json:"at"`
	Values map[string]reading `json:"values"`
}

var sizes = map[string]float64{"B": 1.0 / (1 << 20), "KiB": 1.0 / (1 << 10), "MiB": 1, "GiB": 1 << 10}

// megabytes reads a docker stats size such as "1.5GiB / 4GiB", taking the part before the slash.
func megabytes(text string) float64 {
	used, _, _ := strings.Cut(text, "/")
	used = strings.TrimSpace(used)
	unit := strings.TrimLeft(used, "0123456789.")
	n, _ := strconv.ParseFloat(strings.TrimSuffix(used, unit), 64)
	return n * sizes[unit]
}

// addSample appends a measurement, adding up the services of each application.
func addSample(history []sample, at time.Time, containers []usage) []sample {
	if n := len(history); n > 0 && at.Unix()-history[n-1].At < int64(sampleEvery/time.Second)-5 {
		return history
	}
	s := sample{At: at.Unix(), Values: map[string]reading{}}
	for _, c := range containers {
		key := "a" + strconv.FormatInt(c.AppID, 10)
		if c.DatabaseID != 0 {
			key = "d" + strconv.FormatInt(c.DatabaseID, 10)
		}
		cpu, _ := strconv.ParseFloat(strings.TrimSuffix(c.CPU, "%"), 64)
		sum := s.Values[key]
		s.Values[key] = reading{Memory: sum.Memory + megabytes(c.Memory), CPU: sum.CPU + cpu}
	}
	history = append(history, s)
	if len(history) > keptSamples {
		history = history[len(history)-keptSamples:]
	}
	return history
}

// Sample records resource use in the background, so that charts have a past when a page is opened.
func (s *Server) Sample(ctx context.Context) {
	ticker := time.NewTicker(sampleEvery)
	defer ticker.Stop()
	failing := false
	for {
		_, err := s.refresh(ctx, sampleEvery/2)
		if err != nil && !failing && ctx.Err() == nil {
			log.Printf("measuring resource use: %v", err)
		}
		failing = err != nil
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
