// Package perf measures the time spent in each phase of gqlgenc's processing (loading the configuration,
// loading the schema, binding types, generating code, and so on).
//
// Wrap a phase in Region. Region also creates a runtime/trace region, so opening an execution trace taken with
// -trace in go tool trace shows each phase's span (User-defined regions) and the goroutine activity within it.
// Durations are recorded only after Enable is called; otherwise the cost is just a time.Now call and creating a
// region (creating a region while no trace is being taken is nearly free).
package perf

import (
	"context"
	"fmt"
	"io"
	"runtime/trace"
	"slices"
	"strings"
	"sync"
	"text/tabwriter"
	"time"
)

// Record is the record of one phase.
type Record struct {
	// Name is the phase name. A nested phase is prefixed with its parent's name, as in "bindTypes/gqlgen.Init".
	Name string
	// Start is when the phase started.
	Start time.Time
	// Duration is how long the phase took.
	Duration time.Duration
}

// recorder collects records. Type binding loads packages concurrently, so it is guarded by a lock.
type recorder struct {
	mu      sync.Mutex
	enabled bool
	records []Record
}

var global = &recorder{mu: sync.Mutex{}, enabled: false, records: nil}

// Enable discards the records so far and starts recording durations.
func Enable() {
	global.mu.Lock()
	defer global.mu.Unlock()

	global.enabled = true
	global.records = nil
}

// Disable stops recording durations. It does not discard the records.
func Disable() {
	global.mu.Lock()
	defer global.mu.Unlock()

	global.enabled = false
}

// Region starts the phase name and returns a function to call when it ends. ctx is used to find the execution
// trace task.
//
//	defer perf.Region(ctx, "loadSchema")()
func Region(ctx context.Context, name string) func() {
	region := trace.StartRegion(ctx, name)
	start := time.Now()

	return func() {
		duration := time.Since(start)
		region.End()

		global.mu.Lock()
		defer global.mu.Unlock()

		if global.enabled {
			global.records = append(global.records, Record{Name: name, Start: start, Duration: duration})
		}
	}
}

// Records returns the recorded phases in order of their start time.
func Records() []Record {
	global.mu.Lock()
	records := slices.Clone(global.records)
	global.mu.Unlock()

	slices.SortStableFunc(records, func(a, b Record) int {
		return a.Start.Compare(b.Start)
	})

	return records
}

// WriteReport writes records to w as a table. Each row has the start time relative to the start of the first
// phase, the duration, the share of the total, and the phase name; nested phases have indented names. The total
// time spans from the earliest start to the latest end.
func WriteReport(w io.Writer, records []Record) error {
	if len(records) == 0 {
		return nil
	}

	first := records[0].Start
	var last time.Time
	for _, record := range records {
		if record.Start.Before(first) {
			first = record.Start
		}
		if end := record.Start.Add(record.Duration); end.After(last) {
			last = end
		}
	}
	total := last.Sub(first)

	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', tabwriter.AlignRight)
	fmt.Fprintln(tw, "start\tduration\tshare\t phase")
	for _, record := range records {
		depth := strings.Count(record.Name, "/")
		share := 0.0
		if total > 0 {
			share = float64(record.Duration) / float64(total) * 100
		}
		fmt.Fprintf(tw, "%s\t%s\t%.1f%%\t %s%s\n",
			formatDuration(record.Start.Sub(first)),
			formatDuration(record.Duration),
			share,
			strings.Repeat("  ", depth),
			record.Name,
		)
	}
	fmt.Fprintf(tw, "\t%s\t100.0%%\t total\n", formatDuration(total))

	if err := tw.Flush(); err != nil {
		return fmt.Errorf("write timing report: %w", err)
	}

	return nil
}

// formatDuration formats d in milliseconds with one decimal place.
func formatDuration(d time.Duration) string {
	return fmt.Sprintf("%.1fms", float64(d)/float64(time.Millisecond))
}
