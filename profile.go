package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"runtime/pprof"
	"runtime/trace"

	"github.com/Yamashou/gqlgenc/v3/internal/perf"
)

// Flags for measurement. They mean the same as the go test flags of the same names and do not change the generated output.
var (
	timingOption     = flag.Bool("timing", false, "write the time taken by each stage to standard error")
	cpuProfileOption = flag.String("cpuprofile", "", "write a CPU profile to `file` (read it with go tool pprof)")
	memProfileOption = flag.String("memprofile", "", "write a memory allocation profile to `file` (read it with go tool pprof)")
	traceOption      = flag.String("trace", "", "write an execution trace to `file` (read it with go tool trace; stages appear under User-defined regions)")
)

// profiling starts the measurements requested by the flags and returns a function to call when finishing.
// The returned function writes the measurement results to the files given by the flags and to stderr.
func profiling(stderr io.Writer) (func() error, error) {
	var stops []func() error
	stopAll := func() error {
		errs := make([]error, 0, len(stops))
		for _, stop := range stops {
			errs = append(errs, stop())
		}

		return errors.Join(errs...)
	}

	if *timingOption {
		perf.Enable()
		stops = append(stops, func() error {
			perf.Disable()

			return perf.WriteReport(stderr, perf.Records())
		})
	}

	if *cpuProfileOption != "" {
		f, err := os.Create(*cpuProfileOption)
		if err != nil {
			return nil, errors.Join(fmt.Errorf("create cpu profile: %w", err), stopAll())
		}
		if err := pprof.StartCPUProfile(f); err != nil {
			return nil, errors.Join(fmt.Errorf("start cpu profile: %w", err), f.Close(), stopAll())
		}
		stops = append(stops, func() error {
			pprof.StopCPUProfile()

			return f.Close()
		})
	}

	if *traceOption != "" {
		f, err := os.Create(*traceOption)
		if err != nil {
			return nil, errors.Join(fmt.Errorf("create trace: %w", err), stopAll())
		}
		if err := trace.Start(f); err != nil {
			return nil, errors.Join(fmt.Errorf("start trace: %w", err), f.Close(), stopAll())
		}
		stops = append(stops, func() error {
			trace.Stop()

			return f.Close()
		})
	}

	if *memProfileOption != "" {
		stops = append(stops, func() error {
			f, err := os.Create(*memProfileOption)
			if err != nil {
				return fmt.Errorf("create memory profile: %w", err)
			}
			// Settle the live objects before writing the heap.
			runtime.GC()
			if err := pprof.Lookup("allocs").WriteTo(f, 0); err != nil {
				return errors.Join(fmt.Errorf("write memory profile: %w", err), f.Close())
			}

			return f.Close()
		})
	}

	return stopAll, nil
}
