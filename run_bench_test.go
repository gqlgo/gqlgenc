package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Yamashou/gqlgenc/v3/internal/perf"
)

// benchFixture は、ベンチマークで生成する合成のスキーマとクエリの大きさ。
type benchFixture struct {
	// objects はオブジェクト型の数。enum は objects/10、input は objects/5、union は objects/3 個作る
	objects int
	// queries はクエリのオペレーションの数。mutation は queries/4 個作る
	queries int
	// onlyUsed は generate.model.onlyUsed の値
	onlyUsed bool
}

// BenchmarkRun は、gqlgenc コマンド全体 (run) の所要時間を、合成のスキーマとクエリで測る。
//
// スキーマは Node interface を実装するオブジェクト型・enum・input・union を持ち、クエリは
// フラグメントスプレッド・インラインフラグメント・入れ子の選択・引数を使う。model・query・client を
// すべて生成し、2 回目以降の反復は、前回の出力がある状態からの再生成になる (利用者がスキーマや
// クエリを直して再実行するときと同じ)。
//
// 段階ごとの所要時間 (internal/perf の Region) を "<段階>-ms/op" の指標として出す。プロファイルは
// go test の -cpuprofile・-memprofile・-trace で取る。
//
//	go test -run '^$' -bench BenchmarkRun -benchtime 3x .
//	go test -run '^$' -bench 'BenchmarkRun/large' -benchtime 1x -cpuprofile cpu.out -trace trace.out .
//
// run は作業ディレクトリを変えるため、並行に実行しない。
func BenchmarkRun(b *testing.B) {
	fixtures := []struct {
		name    string
		fixture benchFixture
	}{
		{name: "small", fixture: benchFixture{objects: 100, queries: 20, onlyUsed: true}},
		{name: "medium", fixture: benchFixture{objects: 1000, queries: 200, onlyUsed: true}},
		{name: "large", fixture: benchFixture{objects: 3000, queries: 1000, onlyUsed: true}},
		// スキーマのすべての input と enum の model を生成する
		{name: "large-all-models", fixture: benchFixture{objects: 3000, queries: 1000, onlyUsed: false}},
	}

	for _, ff := range fixtures {
		b.Run(ff.name, func(b *testing.B) {
			// run が変える作業ディレクトリを、ベンチマークの後に戻す
			b.Chdir(".")

			configFile := writeBenchFixture(b, ff.name, ff.fixture)

			perf.Enable()
			defer perf.Disable()

			phaseTotals := map[string]time.Duration{}
			for b.Loop() {
				perf.Enable()
				if err := run(b.Context(), configFile); err != nil {
					b.Fatalf("run() error = %v", err)
				}
				for _, record := range perf.Records() {
					phaseTotals[record.Name] += record.Duration
				}
			}

			for name, total := range phaseTotals {
				b.ReportMetric(float64(total)/float64(time.Millisecond)/float64(b.N), name+"-ms/op")
			}

			var report strings.Builder
			if err := perf.WriteReport(&report, perf.Records()); err != nil {
				b.Fatalf("WriteReport() error = %v", err)
			}
			b.Logf("最後の反復の段階ごとの所要時間:\n%s", report.String())
		})
	}
}

// writeBenchFixture は、fixture のスキーマ・クエリ・設定を testdata/bench/<name> に書き、設定ファイルの
// 絶対パスを返す。出力するパッケージを束縛先として読み込むため、ディレクトリはこのモジュールの中に置く
// (t.TempDir はモジュールの外になる)。
//
// 生成したコードの大きさや中身を確かめられるよう、ディレクトリはベンチマークの後も残し、次の実行の
// 始めに作り直す。testdata/bench は .gitignore で git の管理から外してある。
func writeBenchFixture(b *testing.B, name string, fixture benchFixture) string {
	b.Helper()

	dir, err := filepath.Abs(filepath.Join("testdata", "bench", name))
	if err != nil {
		b.Fatalf("resolve fixture dir: %v", err)
	}
	if err := os.RemoveAll(dir); err != nil {
		b.Fatalf("remove fixture dir: %v", err)
	}

	files := map[string]string{
		"schema/schema.graphql": benchSchema(fixture),
		"query/query.graphql":   benchQuery(fixture),
		".gqlgenc.yml":          benchConfig(fixture),
	}
	for filename, content := range files {
		path := filepath.Join(dir, filename)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			b.Fatalf("create fixture dir: %v", err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			b.Fatalf("write fixture file: %v", err)
		}
	}

	return filepath.Join(dir, ".gqlgenc.yml")
}

func benchConfig(fixture benchFixture) string {
	return fmt.Sprintf(`schema:
  files:
    - ./schema/*.graphql
query:
  files:
    - ./query/*.graphql
bind:
  type:
    named:
      Time:
        model: github.com/99designs/gqlgen/graphql.Time
generate:
  model:
    file: ./gen/model_gen.go
    onlyUsed: %t
  query:
    file: ./gen/query_gen.go
    getters: true
  client:
    file: ./gen/client_gen.go
`, fixture.onlyUsed)
}

func (f benchFixture) enums() int  { return max(f.objects/10, 1) }
func (f benchFixture) inputs() int { return max(f.objects/5, 1) }
func (f benchFixture) unions() int { return max(f.objects/3, 1) }

func benchSchema(f benchFixture) string {
	var s strings.Builder

	s.WriteString("scalar Time\n\ninterface Node {\n  id: ID!\n}\n\n")

	for e := range f.enums() {
		fmt.Fprintf(&s, "enum Status%d {\n  ACTIVE\n  INACTIVE\n  PENDING\n  ARCHIVED\n  DELETED\n}\n\n", e)
	}

	for k := range f.inputs() {
		fmt.Fprintf(&s, "input Filter%d {\n  name: String\n  status: Status%d\n  limit: Int\n  ids: [ID!]\n  since: Time\n", k, k%f.enums())
		if k+1 < f.inputs() {
			fmt.Fprintf(&s, "  next: Filter%d\n", k+1)
		}
		s.WriteString("}\n\n")
	}

	for i := range f.objects {
		fmt.Fprintf(&s, `type Obj%[1]d implements Node {
  id: ID!
  name: String!
  description: String
  count: Int!
  score: Float
  active: Boolean!
  createdAt: Time!
  status: Status%[2]d!
  tags: [String!]!
  parent: Obj%[3]d
  children(first: Int): [Obj%[4]d!]!
  related: Union%[5]d
}

`, i, i%f.enums(), (i+1)%f.objects, (i+2)%f.objects, i%f.unions())
	}

	for u := range f.unions() {
		fmt.Fprintf(&s, "union Union%d = Obj%d | Obj%d | Obj%d\n\n", u, (u*3)%f.objects, (u*3+1)%f.objects, (u*3+2)%f.objects)
	}

	s.WriteString("type Query {\n  node(id: ID!): Node\n")
	for i := range f.objects {
		fmt.Fprintf(&s, "  obj%d(id: ID!): Obj%d\n", i, i)
	}
	for u := range f.unions() {
		fmt.Fprintf(&s, "  search%d(filter: Filter%d): [Union%d!]!\n", u, u%f.inputs(), u)
	}
	s.WriteString("}\n\ntype Mutation {\n")
	for k := range f.inputs() {
		fmt.Fprintf(&s, "  update%d(input: Filter%d!): Obj%d\n", k, k, k%f.objects)
	}
	s.WriteString("}\n")

	return s.String()
}

func benchQuery(f benchFixture) string {
	var s strings.Builder

	for j := range f.queries {
		i := j % f.objects
		u := i % f.unions()
		fmt.Fprintf(&s, `fragment ObjFields%[1]d on Obj%[2]d {
  id
  name
  status
  createdAt
  tags
}

query Get%[1]d($id: ID!, $first: Int) {
  obj%[2]d(id: $id) {
    ...ObjFields%[1]d
    description
    count
    score
    parent {
      id
      name
      parent {
        id
        name
      }
    }
    children(first: $first) {
      id
      name
      status
    }
    related {
      __typename
      ... on Obj%[4]d {
        id
        name
      }
      ... on Obj%[5]d {
        id
        count
      }
    }
  }
  node(id: $id) {
    id
    ... on Obj%[2]d {
      name
    }
  }
  search%[3]d(filter: {limit: 10}) {
    __typename
    ... on Obj%[4]d {
      id
      active
    }
  }
}

`, j, i, u, (u*3)%f.objects, (u*3+1)%f.objects)
	}

	for j := range f.queries / 4 {
		k := j % f.inputs()
		fmt.Fprintf(&s, "mutation Update%d($input: Filter%d!) {\n  update%d(input: $input) {\n    id\n    name\n    status\n  }\n}\n\n", j, k, k)
	}

	return s.String()
}
