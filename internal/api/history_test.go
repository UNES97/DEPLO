package api

import (
	"testing"
	"time"
)

func TestResourceHistory(t *testing.T) {
	containers := []usage{
		{AppID: 1, CPU: "1.5%", Memory: "100MiB / 512MiB"},
		{AppID: 1, CPU: "0.5%", Memory: "1.5GiB / 2GiB"},
		{DatabaseID: 1, CPU: "0%", Memory: "2048KiB / 4GiB"},
	}
	start := time.Unix(1000, 0)
	history := addSample(nil, start, containers)
	if history[0].Values["a1"] != (reading{Memory: 1636, CPU: 2}) || history[0].Values["d1"].Memory != 2 {
		t.Fatalf("%+v", history[0].Values)
	}
	// Page loads between two ticks must not crowd the chart.
	if got := addSample(history, start.Add(6*time.Second), containers); len(got) != 1 {
		t.Fatalf("kept %d samples", len(got))
	}
	for i := 1; i <= keptSamples+3; i++ {
		history = addSample(history, start.Add(time.Duration(i)*sampleEvery), containers)
	}
	if len(history) != keptSamples {
		t.Fatalf("kept %d samples", len(history))
	}
}
