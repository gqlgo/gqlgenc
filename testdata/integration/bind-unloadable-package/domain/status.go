//go:build gqlgenc_never_built

// This file is included in no build. It reproduces the load error where the bound package has "every file
// excluded by build constraints", without placing code that does not compile.

package domain

type Status string
