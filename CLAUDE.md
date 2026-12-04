# UnitTest

## Purpose and scope
- When implementing complex logic under domain or lib, write tests that can be verified in memory as pure functions.
- Integration with external services and storage is covered by E2E tests. Unit tests create no mocks and assume a design without such dependencies.
- When adding or changing the `domain` package, always create or update unit tests to pin down the behavior.

## Files and naming
- Name test files `*_test.go` and place them in the same package as the code under test
- Name test functions `Test<Target>`, and have each function handle one concern
- Put the tests for one function in one test function. Do not create several test functions for the same function; add test cases to the table-driven test instead (e.g. put the tests of the `NewDraftOrderNumber` function in a single `TestNewDraftOrderNumber` function, and do not create a separate test function such as `TestDraftOrderNumber_ValueIncrement`).
- To make the tests describe the public API well, write the use case or expected result in English in test names and subtest names.
- Do not create a separate package such as `domain_test`; define tests in the same package as the code under test.

## Table-driven tests
- List cases in a table and run them with `for _, tt := range tests { t.Run(tt.name, ...) }`. Use `args` and `fields` structs to make the inputs explicit, and a `want` struct to make the expected values explicit.
- Fields of the want struct must not have abstract names such as `result`. Name them after the concrete expected values (e.g. `user`, `orders`).
- Use the word `want` for expected values; do not use `expected`.
- Copying the loop variable each time, as in `tt := tt`, is unnecessary.
- Create pointer values with an existing helper such as `tp.Pt`; even when using Go built-ins directly, wrap the value in an anonymous function to make it explicit
- In the `domain` package, combine table-driven tests with subtests, and keep subtests to one level in each test function.
- Create initial values shared between cases with closures or helpers, to remove side effects between tests.
- When specifying IDs, use expressions that go through the ID creation logic, such as `organizationID: OrganizationID("1_Organization")`.

## Assertions and comparison
- Compare structs and slices with `cmp.Diff`, and print the diff in the `(-want +got)` format
- Always pass `want` as the left side of `cmp.Diff` and `got` as the right side, so the diff keeps the `-want +got` order.
- When a function returns an object, make the field type of the `type want` struct the object's type. Treat the whole object as the expected value instead of defining separate fields of primitive types.
- Adjust fields that change dynamically with `cmpopts.IgnoreFields`, `cmpopts.SortSlices` and the like.
- For New functions and the like, exclude values that change per test, such as IDs and times, from the diff with `cmpopts.IgnoreFields` or similar, or use test constants.
- In tests where IDs and times do not change, such as Filter functions, do not exclude IDs or times with `cmpopts.IgnoreFields`.
- When a method updates an object, do not use `cmpopts.IgnoreFields`; check that the whole object is identical to confirm the invariants.
- When comparing errors, always pass the `cmpopts.EquateErrors()` option to `cmp.Diff`. The current tests do not use it enough, so introduce it actively as the code allows.
- When the expected value is any error, set `cmpopts.AnyError` as the expected value. The current tests do not use it enough, so introduce it actively as the code allows.
- Base comparison logic, including simple comparisons, on `github.com/google/go-cmp`, and do not use external assertion libraries such as `stretchr/testify` or hand-written comparisons.
- Report comparison results with `t.Errorf` so the test continues and several failures are detected at once.
- domain.Decimal has an Equal method, so it can be compared directly with `cmp.Diff`.
- When comparison with cmp.Diff is hard, consider adding an Equal method to the type to make it comparable.
- To compare error strings, use `cmp.Diff(tt.want, err, cmp.Comparer(cmputil.EqualErrorMessage))`.
 
## Readability and documentation
- Comment each case to record the expected behavior and the intent of the test data
- Use test data names that fit the actual business domain, so the scenario can be understood at a glance.
- When introducing a new pattern, first look at how existing tests solve the same problem, add it to these rules, and then adopt it.
 
### Boundary values and error cases
- Besides the normal cases, list boundary values such as nil, empty slices, 0 and negative numbers, and turn them into cases
- Unit tests for `domain` functions assume inputs that satisfy the preconditions, and cover the boundary values (nil, 0, negative numbers, length 0, etc.) that check the postconditions.
- Prevent inputs that violate the preconditions by design as far as possible; when a panic or error is defined in the specification, write a dedicated test and check it with `defer` and `recover`
 
### Parallel execution
- Use `t.Parallel()` for tests without dependencies. For table-driven tests, call `t.Parallel()` in both the outer test function and the subtests, and confirm there are no data races
- For cases that cannot run in parallel (such as those using global state), leave the reason in a comment.

### Context
- In tests that use a context, do not use `context.Background()`; use `t.Context()` as the initial value.
- Always write the reason when adding a `//nolint` comment

## Helpers
- Extract reused verification logic into private helper functions, and call `t.Helper()` so the caller's line number is reported
- Limit helpers to test-only behavior and keep business logic out of them.

## Sample code
An example of a typical table-driven + subtest structure.
As far as possible, do not add elements other than those in this sample code.

The following command generates a test skeleton from a Go function.
```shell
$ go tool gotests -w -template_dir=cmd/tool/gotests/templates/ -only <function name> <Go file>
```

```go
package domain

import (
    "errors"
    "testing"

    "github.com/google/go-cmp/cmp"
    "github.com/google/go-cmp/cmp/cmpopts"
)

func TestOrderByIsDisabled(t *testing.T) {
    t.Parallel()

	type fields struct {
		orders          Orders
	}

	type args struct {
		isDisabled   bool
    }
	
    type want struct {
        orders Orders
        err  error
    }

    tests := []struct {
        name string
		fields fields
        args args
        want want
    }{
        {
            name: "gets only the orders whose IsDisabled is false",
			fields: fields{
				orders: Orders{
					{ ID: OrderID("1_Order"), OrderNumber: "1001", IsDisabled: false },
                    { ID: OrderID("2_Order"), OrderNumber: "1002", IsDisabled: true },  
				},
			},
			args: args{
				isDisabled: false,
			},
            want: want{
                orders: Orders{
					{ ID: OrderID("1_Order"), OrderNumber: "1001", IsDisabled: false },
                },
            },
        },
		{
			name: "an error when Orders is empty",
			fields: fields{
				orders: Orders{},
			},
			args: args{
				isDisabled: false,
			},
			want: want{
				err: cmpopts.AnyError,
			},
		},
    }

    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
            got, err := tt.fields.orders.FilterByIsDisabled(tt.args.isDisabled)

            if diff := cmp.Diff(tt.want.err, err, cmpopts.EquateErrors()); diff != "" {
				t.Errorf("error diff(-want +got): %s", diff)
            }

			// If needed, pass cmpopts.IgnoreFields(Order{}, "ID", "CreatedAt", "UpdatedAt") as an option.
            if diff := cmp.Diff(tt.want.orders, got); diff != "" {
				t.Errorf("diff(-want +got): %s", diff)
            }
        })
    }
}
```

An example of testing a panic

```go
package domain

import (
	"errors"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
)

func TestOrderByIsDisabled(t *testing.T) {
	t.Parallel()

	type fields struct {
		orders          Orders
	}

	type args struct {
		isDisabled   bool
	}

	type want struct {
		orders Orders
		err  error
		panic error
	}

	tests := []struct {
		name string
		fields fields
		args args
		want want
	}{
		{
			name: "gets only the orders whose IsDisabled is false",
			fields: fields{
				orders: Orders{
					{ ID: OrderID("1_Order"), OrderNumber: "1001", IsDisabled: false },
					{ ID: OrderID("2_Order"), OrderNumber: "1002", IsDisabled: true },
				},
			},
			args: args{
				isDisabled: false,
			},
			want: want{
				orders: Orders{
					{ ID: OrderID("1_Order"), OrderNumber: "1001", IsDisabled: false },
				},
			},
		},
		{
			name: "panics when Orders is empty",
			fields: fields{
				orders: Orders{},
			},
			args: args{
				isDisabled: false,
			},
			want: want{
				panic: cmpopts.AnyError,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			defer func() {
				err := recover()
				if diff := cmp.Diff(tt.want.panic, err, cmpopts.EquateErrors()); diff != "" {
					t.Errorf("panic diff(-want +got): %s", diff)
				}
			}()
			got, err := tt.fields.orders.FilterByIsDisabled(tt.args.isDisabled)

			if diff := cmp.Diff(tt.want.err, err, cmpopts.EquateErrors()); diff != "" {
				t.Errorf("error diff(-want +got): %s", diff)
			}

			// If needed, pass cmpopts.IgnoreFields(Order{}, "ID", "CreatedAt", "UpdatedAt") as an option.
			if diff := cmp.Diff(tt.want.orders, got); diff != "" {
				t.Errorf("diff(-want +got): %s", diff)
			}
		})
	}
}
```
