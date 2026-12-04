// Package cmputil provides comparison helpers for tests.
package cmputil

// EqualErrorMessage reports whether two errors are equal by their Error() strings. Two nil errors are equal.
//
// For comparing bare errors at the top level, use it as a boolean helper
// (if !cmputil.EqualErrorMessage(want, got) { ... }). When the concrete types of the expected and actual values
// differ, cmp collapses the root node type to interface{}, and since interface{} is not assignable to error, the
// cmp.Comparer form (cmp.Diff(want, got, cmp.Comparer(...))) is skipped (this is also why cmpopts.EquateErrors is
// implemented with FilterValues rather than Comparer). To use it in Comparer form, wrap it with cmp.FilterValues
// as EquateErrors does. When comparing struct fields whose static type is error, the Comparer form also fires.
func EqualErrorMessage(x, y error) bool {
	if x == nil || y == nil {
		return x == nil && y == nil
	}

	return x.Error() == y.Error()
}
