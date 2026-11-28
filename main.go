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
		fmt.Fprintln(os.Stderr, "gqlgenc は GraphQL スキーマとクエリから型安全な Go クライアントを生成します。")
		fmt.Fprintln(os.Stderr, "カレントディレクトリ（見つからなければ親を順に遡って）見つかる .gqlgenc.yml を読み、設定どおりにコードを生成します。")
		fmt.Fprintln(os.Stderr, "設定ファイルを引数で指定した場合、設定内の相対パスは各設定ファイルのディレクトリを基準に解決します。")
		fmt.Fprintln(os.Stderr)
		fmt.Fprintln(os.Stderr, "Usage:")
		fmt.Fprintln(os.Stderr, "  gqlgenc                     設定ファイルのあるディレクトリで実行し、コードを生成する")
		fmt.Fprintln(os.Stderr, "  gqlgenc <設定ファイル>...    指定した設定ファイルを順に処理する (パッケージ情報のロードを共有するため複数プロセスより高速)")
		fmt.Fprintln(os.Stderr, "  gqlgenc -version            バージョンを表示する")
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
