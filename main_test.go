package main

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestResolveVersion(t *testing.T) {
	t.Parallel()

	type args struct {
		override string
	}

	type want struct {
		version string
	}

	tests := []struct {
		name string
		args args
		want want
	}{
		{
			// A value embedded with -ldflags "-X main.version=..." takes precedence over the build info
			name: "returns the version given at build time if there is one",
			args: args{
				override: "v3.1.0",
			},
			want: want{
				version: "v3.1.0",
			},
		},
		{
			// Test binaries record no module version, so the result is (devel).
			// Checks that it neither returns an old constant written in the source nor an empty string
			name: "returns devel when nothing is given and the build info has no version",
			args: args{
				override: "",
			},
			want: want{
				version: "(devel)",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := resolveVersion(tt.args.override)

			if diff := cmp.Diff(tt.want.version, got); diff != "" {
				t.Errorf("diff(-want +got): %s", diff)
			}
		})
	}
}
