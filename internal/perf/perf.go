// Package perf は、gqlgenc の処理の段階 (設定の読み込み・スキーマの読み込み・型の束縛・コード生成など)
// ごとの所要時間を測る。
//
// 段階は Region で囲む。Region は runtime/trace の region も作るため、-trace で取った実行トレースを
// go tool trace で開くと、段階ごとの区間 (User-defined regions) とその間の goroutine の動きを見られる。
// 所要時間の記録は Enable を呼んだときだけ行い、呼ばなければ time.Now の呼び出しと region の
// 作成だけで済む (トレースを取っていないときの region の作成は、ほぼ無償である)。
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

// Record は、1 つの段階の記録。
type Record struct {
	// Name は段階の名前。入れ子の段階は "bindTypes/gqlgen.Init" のように親の名前を前に付ける
	Name string
	// Start は段階を始めた時刻
	Start time.Time
	// Duration は段階の所要時間
	Duration time.Duration
}

// recorder は記録を集める。型の束縛はパッケージの読み込みを並行に行うため、ロックで守る。
type recorder struct {
	mu      sync.Mutex
	enabled bool
	records []Record
}

var global = &recorder{mu: sync.Mutex{}, enabled: false, records: nil}

// Enable は、これまでの記録を捨てて、所要時間の記録を始める。
func Enable() {
	global.mu.Lock()
	defer global.mu.Unlock()

	global.enabled = true
	global.records = nil
}

// Disable は、所要時間の記録をやめる。記録は捨てない。
func Disable() {
	global.mu.Lock()
	defer global.mu.Unlock()

	global.enabled = false
}

// Region は、段階 name を始め、終えるときに呼ぶ関数を返す。ctx は実行トレースの task を探すために使う。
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

// Records は、記録した段階を、始めた時刻の順に返す。
func Records() []Record {
	global.mu.Lock()
	records := slices.Clone(global.records)
	global.mu.Unlock()

	slices.SortStableFunc(records, func(a, b Record) int {
		return a.Start.Compare(b.Start)
	})

	return records
}

// WriteReport は、records を表にして w へ書く。各行は、最初の段階を始めてからの開始時刻・所要時間・
// 全体に占める割合・段階の名前で、入れ子の段階は名前を字下げする。全体の時間は、最も早い開始から
// 最も遅い終了までとする。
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

// formatDuration は、d をミリ秒の小数 1 桁で表す。
func formatDuration(d time.Duration) string {
	return fmt.Sprintf("%.1fms", float64(d)/float64(time.Millisecond))
}
