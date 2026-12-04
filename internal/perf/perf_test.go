package perf

import (
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
)

func TestWriteReport(t *testing.T) {
	t.Parallel()

	// base is the time the first stage started
	base := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)

	type args struct {
		records []Record
	}

	type want struct {
		report string
		err    error
	}

	tests := []struct {
		name string
		args args
		want want
	}{
		{
			name: "writes the start time, duration and share of each stage, indenting nested stages",
			args: args{
				records: []Record{
					{Name: "loadSchema", Start: base, Duration: 100 * time.Millisecond},
					{Name: "bindTypes", Start: base.Add(100 * time.Millisecond), Duration: 300 * time.Millisecond},
					{Name: "bindTypes/gqlgen.Init", Start: base.Add(100 * time.Millisecond), Duration: 250 * time.Millisecond},
				},
			},
			want: want{
				report: strings.Join([]string{
					"    start  duration   share phase",
					"    0.0ms   100.0ms   25.0% loadSchema",
					"  100.0ms   300.0ms   75.0% bindTypes",
					"  100.0ms   250.0ms   62.5%   bindTypes/gqlgen.Init",
					"            400.0ms  100.0% total",
					"",
				}, "\n"),
			},
		},
		{
			// Stages that ran concurrently do not extend the total time
			name: "the total time runs from the earliest start to the latest end",
			args: args{
				records: []Record{
					{Name: "bindTypes/gqlgen.Init", Start: base, Duration: 200 * time.Millisecond},
					{Name: "bindTypes/binder.Load", Start: base, Duration: 50 * time.Millisecond},
				},
			},
			want: want{
				report: strings.Join([]string{
					"  start  duration   share phase",
					"  0.0ms   200.0ms  100.0%   bindTypes/gqlgen.Init",
					"  0.0ms    50.0ms   25.0%   bindTypes/binder.Load",
					"          200.0ms  100.0% total",
					"",
				}, "\n"),
			},
		},
		{
			// Boundary: no records (-timing was given, but it failed before reading the configuration file)
			name: "writes nothing when there are no records",
			args: args{
				records: nil,
			},
			want: want{
				report: "",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var got strings.Builder
			err := WriteReport(&got, tt.args.records)

			if diff := cmp.Diff(tt.want.err, err, cmpopts.EquateErrors()); diff != "" {
				t.Errorf("error diff(-want +got): %s", diff)
			}
			if diff := cmp.Diff(tt.want.report, got.String()); diff != "" {
				t.Errorf("report diff(-want +got): %s", diff)
			}
		})
	}
}
