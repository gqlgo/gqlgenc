package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"runtime/debug"
)

// version can be set at build time with -ldflags "-X main.version=v3.0.0". When empty, the module
// version recorded in the build info (the version requested by go install or go tool) is used.
// Holding it as a constant would let it drift from the actual version whenever a release forgets to update it.
var version = ""

var versionOption = flag.Bool("version", false, "gqlgenc version")

// resolveVersion returns the version printed by -version. It returns override if it is not empty;
// otherwise it returns the version of the main module from the build info. If there is no build info or
// no version is recorded, it returns "(devel)". It never returns an empty string.
func resolveVersion(override string) string {
	if override != "" {
		return override
	}

	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}

	return "(devel)"
}

func main() {
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "gqlgenc generates a type-safe Go client from a GraphQL schema and queries.")
		fmt.Fprintln(os.Stderr, "It reads the .gqlgenc.yml found in the current directory (or, if not found, in its parents in order) and generates code as configured.")
		fmt.Fprintln(os.Stderr, "When configuration files are given as arguments, relative paths in each configuration are resolved against that file's directory.")
		fmt.Fprintln(os.Stderr)
		fmt.Fprintln(os.Stderr, "Usage:")
		fmt.Fprintln(os.Stderr, "  gqlgenc                     run in the directory of the configuration file and generate code")
		fmt.Fprintln(os.Stderr, "  gqlgenc <config file>...    process the given configuration files in order (faster than multiple processes because package loading is shared)")
		fmt.Fprintln(os.Stderr, "  gqlgenc -version            print the version")
		fmt.Fprintln(os.Stderr)
		fmt.Fprintln(os.Stderr, "Flags:")
		flag.PrintDefaults()
	}

	flag.Parse()

	if *versionOption {
		fmt.Println("gqlgenc " + resolveVersion(version))

		return
	}

	stopProfiling, err := profiling(os.Stderr)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	ctx := context.Background()
	runErr := run(ctx, flag.Args()...)
	// Write the measurements collected so far, even when the run failed.
	if err := stopProfiling(); err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
	if runErr != nil {
		fmt.Fprintln(os.Stderr, runErr)
		os.Exit(1)
	}
}
