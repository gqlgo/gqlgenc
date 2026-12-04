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

// benchFixture is the size of the synthetic schema and queries generated for the benchmark.
type benchFixture struct {
	// objects is the number of object types. objects/10 enums, objects/5 inputs and objects/3 unions are created
	objects int
	// queries is the number of query operations. queries/4 mutations are created
	queries int
	// onlyUsed is the value of generate.model.onlyUsed
	onlyUsed bool
}

// BenchmarkRun measures the time of the whole gqlgenc command (run) with a synthetic schema and queries.
//
// The schema has object types implementing a Node interface, enums, inputs and unions, and the queries use
// fragment spreads, inline fragments, nested selections and arguments. It generates model, query and client,
// and from the second iteration on it regenerates with the previous outputs present (the same as when a user
// fixes the schema or queries and runs again).
//
// It reports the time of each stage (internal/perf Regions) as "<stage>-ms/op" metrics. Take profiles with
// go test's -cpuprofile, -memprofile and -trace.
//
//	go test -run '^$' -bench BenchmarkRun -benchtime 3x .
//	go test -run '^$' -bench 'BenchmarkRun/large' -benchtime 1x -cpuprofile cpu.out -trace trace.out .
//
// run changes the working directory, so it does not run in parallel.
func BenchmarkRun(b *testing.B) {
	fixtures := []struct {
		name    string
		fixture benchFixture
	}{
		{name: "small", fixture: benchFixture{objects: 100, queries: 20, onlyUsed: true}},
		{name: "medium", fixture: benchFixture{objects: 1000, queries: 200, onlyUsed: true}},
		{name: "large", fixture: benchFixture{objects: 3000, queries: 1000, onlyUsed: true}},
		// Generates models for every input and enum in the schema
		{name: "large-all-models", fixture: benchFixture{objects: 3000, queries: 1000, onlyUsed: false}},
	}

	for _, ff := range fixtures {
		b.Run(ff.name, func(b *testing.B) {
			// Restore the working directory changed by run after the benchmark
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
			b.Logf("time of each stage in the last iteration:\n%s", report.String())
		})
	}
}

// writeBenchFixture writes the schema, queries and configuration of fixture to testdata/bench/<name> and
// returns the absolute path of the configuration file. The output packages are loaded as bound packages, so the
// directory is placed inside this module (t.TempDir would be outside the module).
//
// So that the size and content of the generated code can be inspected, the directory is kept after the
// benchmark and recreated at the start of the next run. testdata/bench is excluded from git by .gitignore.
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
