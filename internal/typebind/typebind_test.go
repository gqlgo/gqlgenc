package typebind

import (
	"errors"
	"go/token"
	"go/types"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"golang.org/x/tools/go/packages"

	"github.com/Yamashou/gqlgenc/v3/internal/cmputil"
)

func TestBinder_FindType(t *testing.T) {
	t.Parallel()

	// domainPackage builds the type information of a bound package that has only the type Status
	domainPackage := func() *types.Package {
		pkg := types.NewPackage("example.com/shop/domain", "domain")
		status := types.NewTypeName(token.NoPos, pkg, "Status", nil)
		types.NewNamed(status, types.Typ[types.String], nil)
		pkg.Scope().Insert(status)

		return pkg
	}

	type fields struct {
		pkgs map[string]*packages.Package
	}

	type args struct {
		pkgPath  string
		typeName string
	}

	type want struct {
		goType string
		err    error
	}

	tests := []struct {
		name   string
		fields fields
		args   args
		want   want
	}{
		{
			name: "returns a type in the package scope",
			fields: fields{
				pkgs: map[string]*packages.Package{
					"example.com/shop/domain": {PkgPath: "example.com/shop/domain", Types: domainPackage()},
				},
			},
			args: args{
				pkgPath:  "example.com/shop/domain",
				typeName: "Status",
			},
			want: want{
				goType: "example.com/shop/domain.Status",
			},
		},
		{
			name: "returns an error for a type not in the package",
			fields: fields{
				pkgs: map[string]*packages.Package{
					"example.com/shop/domain": {PkgPath: "example.com/shop/domain", Types: domainPackage()},
				},
			},
			args: args{
				pkgPath:  "example.com/shop/domain",
				typeName: "OrderStatus",
			},
			want: want{
				err: errors.New("unable to find type: example.com/shop/domain.OrderStatus"),
			},
		},
		{
			// A package with load errors is loaded as an empty package with no types.
			// The load errors are attached so that the reason for the missing type is clear
			name: "attaches the load errors when a type is not found in a package with load errors",
			fields: fields{
				pkgs: map[string]*packages.Package{
					"example.com/shop/domain": {
						PkgPath: "example.com/shop/domain",
						Types:   types.NewPackage("example.com/shop/domain", ""),
						Errors: []packages.Error{
							{Msg: "build constraints exclude all Go files in /src/shop/domain", Kind: packages.ListError},
						},
					},
				},
			},
			args: args{
				pkgPath:  "example.com/shop/domain",
				typeName: "Status",
			},
			want: want{
				err: errors.New("unable to find type: example.com/shop/domain.Status: package example.com/shop/domain was loaded with errors: build constraints exclude all Go files in /src/shop/domain"),
			},
		},
		{
			// The load errors are also attached for a package loaded without type information
			name: "attaches the load errors when a package without type information has load errors",
			fields: fields{
				pkgs: map[string]*packages.Package{
					"example.com/shop/order": {
						PkgPath: "example.com/shop/order",
						Errors: []packages.Error{
							{Pos: "order.go:3:1", Msg: "expected declaration, found orders", Kind: packages.ParseError},
						},
					},
				},
			},
			args: args{
				pkgPath:  "example.com/shop/order",
				typeName: "Order",
			},
			want: want{
				err: errors.New("package could not be loaded: example.com/shop/order: package example.com/shop/order was loaded with errors: order.go:3:1: expected declaration, found orders"),
			},
		},
		{
			// Load records nil for import paths it could not find. There are no load errors to attach
			name: "returns a cannot-load error for a package that could not be loaded and was recorded as nil",
			fields: fields{
				pkgs: map[string]*packages.Package{
					"example.com/shop/missing": nil,
				},
			},
			args: args{
				pkgPath:  "example.com/shop/missing",
				typeName: "Status",
			},
			want: want{
				err: errors.New("package could not be loaded: example.com/shop/missing"),
			},
		},
		{
			// Boundary: a binding with an empty import path resolves only the built-in map / any
			name: "returns the built-in any for any with an empty import path",
			fields: fields{
				pkgs: map[string]*packages.Package{},
			},
			args: args{
				pkgPath:  "",
				typeName: "any",
			},
			want: want{
				goType: "any",
			},
		},
		{
			name: "returns an error for a non-built-in type with an empty import path",
			fields: fields{
				pkgs: map[string]*packages.Package{},
			},
			args: args{
				pkgPath:  "",
				typeName: "Status",
			},
			want: want{
				err: errors.New("package cannot be empty for type: Status"),
			},
		},
		{
			// Built-in gqlgen scalars resolve directly in memory without loading the graphql package
			name: "resolves built-in gqlgen scalars in memory without a loaded package",
			fields: fields{
				pkgs: map[string]*packages.Package{},
			},
			args: args{
				pkgPath:  "github.com/99designs/gqlgen/graphql",
				typeName: "Time",
			},
			want: want{
				goType: "time.Time",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			binder := &Binder{pkgs: tt.fields.pkgs, dirToPath: map[string]string{}}
			got, err := binder.FindType(tt.args.pkgPath, tt.args.typeName)

			if !cmputil.EqualErrorMessage(tt.want.err, err) {
				t.Errorf("error:\nwant: %v\n got: %v", tt.want.err, err)
			}

			goType := ""
			if got != nil {
				goType = got.String()
			}
			if diff := cmp.Diff(tt.want.goType, goType); diff != "" {
				t.Errorf("goType diff(-want +got): %s", diff)
			}
		})
	}
}

func TestBinder_RegisterGeneratedTypes(t *testing.T) {
	t.Parallel()

	type args struct {
		pkg      *types.Package
		enums    []string
		structs  []string
		pkgPath  string
		typeName string
	}

	type want struct {
		goType     string
		underlying string
		err        error
	}

	tests := []struct {
		name string
		args args
		want want
	}{
		{
			name: "resolves a registered generated enum as a string-backed named type",
			args: args{
				pkg:      types.NewPackage("example.com/shop/gen", "gen"),
				enums:    []string{"Status"},
				structs:  []string{"UserFilter"},
				pkgPath:  "example.com/shop/gen",
				typeName: "Status",
			},
			want: want{
				goType:     "example.com/shop/gen.Status",
				underlying: "string",
			},
		},
		{
			name: "resolves a registered generated input struct as a struct-backed named type",
			args: args{
				pkg:      types.NewPackage("example.com/shop/gen", "gen"),
				enums:    []string{"Status"},
				structs:  []string{"UserFilter"},
				pkgPath:  "example.com/shop/gen",
				typeName: "UserFilter",
			},
			want: want{
				goType:     "example.com/shop/gen.UserFilter",
				underlying: "struct{}",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			binder := New()
			binder.RegisterGeneratedTypes(tt.args.pkg, tt.args.enums, tt.args.structs)

			got, err := binder.FindType(tt.args.pkgPath, tt.args.typeName)
			if diff := cmp.Diff(tt.want.err, err, cmpopts.EquateErrors()); diff != "" {
				t.Errorf("error diff(-want +got): %s", diff)
			}

			var goType, underlying string
			if got != nil {
				goType = got.String()
				underlying = got.Underlying().String()
			}
			if diff := cmp.Diff(tt.want.goType, goType); diff != "" {
				t.Errorf("goType diff(-want +got): %s", diff)
			}
			if diff := cmp.Diff(tt.want.underlying, underlying); diff != "" {
				t.Errorf("underlying diff(-want +got): %s", diff)
			}
		})
	}
}

// newTestPackage builds a bound package with types named typeNames (each with string as the underlying type).
func newTestPackage(t *testing.T, pkgPath, pkgName string, typeNames ...string) *packages.Package {
	t.Helper()

	pkg := types.NewPackage(pkgPath, pkgName)
	for _, typeName := range typeNames {
		obj := types.NewTypeName(token.NoPos, pkg, typeName, nil)
		types.NewNamed(obj, types.Typ[types.String], nil)
		pkg.Scope().Insert(obj)
	}

	return &packages.Package{PkgPath: pkgPath, Name: pkgName, Types: pkg, Module: &packages.Module{Path: "example.com/shop"}}
}

func TestBinder_AutobindType(t *testing.T) {
	t.Parallel()

	type fields struct {
		pkgs map[string]*packages.Package
	}

	type args struct {
		schemaTypeName string
		autobindPkgs   []string
	}

	type want struct {
		goType string
		err    error
	}

	tests := []struct {
		name   string
		fields fields
		args   args
		want   want
	}{
		{
			name: "returns the type with the same name as the schema type",
			fields: fields{
				pkgs: map[string]*packages.Package{
					"example.com/shop/domain": newTestPackage(t, "example.com/shop/domain", "domain", "Status"),
				},
			},
			args: args{
				schemaTypeName: "Status",
				autobindPkgs:   []string{"example.com/shop/domain"},
			},
			want: want{
				goType: "example.com/shop/domain.Status",
			},
		},
		{
			// If there is no type with the schema type's exact name, it looks for the name converted to a Go name
			name: "returns the type with the name converted to a Go name",
			fields: fields{
				pkgs: map[string]*packages.Package{
					"example.com/shop/domain": newTestPackage(t, "example.com/shop/domain", "domain", "OrderID"),
				},
			},
			args: args{
				schemaTypeName: "order_id",
				autobindPkgs:   []string{"example.com/shop/domain"},
			},
			want: want{
				goType: "example.com/shop/domain.OrderID",
			},
		},
		{
			name: "returns the type in the package listed first when several packages have it",
			fields: fields{
				pkgs: map[string]*packages.Package{
					"example.com/shop/domain": newTestPackage(t, "example.com/shop/domain", "domain", "Status"),
					"example.com/shop/order":  newTestPackage(t, "example.com/shop/order", "order", "Status"),
				},
			},
			args: args{
				schemaTypeName: "Status",
				autobindPkgs:   []string{"example.com/shop/order", "example.com/shop/domain"},
			},
			want: want{
				goType: "example.com/shop/order.Status",
			},
		},
		{
			name: "returns an empty string when no package has it",
			fields: fields{
				pkgs: map[string]*packages.Package{
					"example.com/shop/domain": newTestPackage(t, "example.com/shop/domain", "domain", "Status"),
				},
			},
			args: args{
				schemaTypeName: "Order",
				autobindPkgs:   []string{"example.com/shop/domain"},
			},
			want: want{
				goType: "",
			},
		},
		{
			// Boundary: no autobind packages are given
			name: "returns an empty string when no packages are given",
			fields: fields{
				pkgs: map[string]*packages.Package{},
			},
			args: args{
				schemaTypeName: "Status",
				autobindPkgs:   nil,
			},
			want: want{
				goType: "",
			},
		},
		{
			// A package that does not type-check still has all its declarations, and a bound package may refer to
			// types that are generated later, so type errors do not stop binding
			name: "returns the type when the package has only type errors",
			fields: fields{
				pkgs: map[string]*packages.Package{
					"example.com/shop/domain": func() *packages.Package {
						pkg := newTestPackage(t, "example.com/shop/domain", "domain", "Status")
						pkg.Errors = []packages.Error{
							{Msg: "# example.com/shop/domain\ndomain/status.go:5:13: cannot use \"x\" (untyped string constant) as int value in variable declaration", Kind: packages.ListError},
							{Pos: "/src/domain/status.go:5:13", Msg: "cannot use \"x\" (untyped string constant) as int value in variable declaration", Kind: packages.TypeError},
						}

						return pkg
					}(),
				},
			},
			args: args{
				schemaTypeName: "Status",
				autobindPkgs:   []string{"example.com/shop/domain"},
			},
			want: want{
				goType: "example.com/shop/domain.Status",
			},
		},
		{
			// While another process rewrites a generated file, the file is empty and the types it declares are
			// missing. Generating them locally instead of binding them would go unnoticed, so it is an error
			name: "an error when a file of the package is empty and cannot be parsed",
			fields: fields{
				pkgs: map[string]*packages.Package{
					"example.com/shop/domain": func() *packages.Package {
						pkg := newTestPackage(t, "example.com/shop/domain", "domain", "Other")
						pkg.Errors = []packages.Error{
							{Pos: "domain/model_gen.go:1:1", Msg: "expected 'package', found 'EOF'", Kind: packages.ListError},
							{Pos: "/src/domain/model_gen.go:1:1", Msg: "expected 'package', found 'EOF'", Kind: packages.ParseError},
						}

						return pkg
					}(),
				},
			},
			args: args{
				schemaTypeName: "Status",
				autobindPkgs:   []string{"example.com/shop/domain"},
			},
			want: want{
				err: cmpopts.AnyError,
			},
		},
		{
			// A truncated file loses the declarations after the cut, so even a type that was found cannot show that
			// the others are complete
			name: "an error when a file of the package is truncated, even if the type is found",
			fields: fields{
				pkgs: map[string]*packages.Package{
					"example.com/shop/domain": func() *packages.Package {
						pkg := newTestPackage(t, "example.com/shop/domain", "domain", "Status")
						pkg.Errors = []packages.Error{
							{Pos: "/src/domain/model_gen.go:6:15", Msg: "expected '}', found 'EOF'", Kind: packages.ParseError},
						}

						return pkg
					}(),
				},
			},
			args: args{
				schemaTypeName: "Status",
				autobindPkgs:   []string{"example.com/shop/domain"},
			},
			want: want{
				err: cmpopts.AnyError,
			},
		},
		{
			// Types cannot be looked up in a package that failed to load (recorded as nil)
			name: "an error when the package could not be loaded",
			fields: fields{
				pkgs: map[string]*packages.Package{
					"example.com/shop/domain": nil,
				},
			},
			args: args{
				schemaTypeName: "Status",
				autobindPkgs:   []string{"example.com/shop/domain"},
			},
			want: want{
				err: cmpopts.AnyError,
			},
		},
		{
			// A nonexistent import path is loaded as an empty package belonging to no module
			name: "a package belonging to no module is an error",
			fields: fields{
				pkgs: map[string]*packages.Package{
					"example.com/shop/missing": {
						PkgPath: "example.com/shop/missing",
						Types:   types.NewPackage("example.com/shop/missing", ""),
						Errors:  []packages.Error{{Msg: "no required module provides package example.com/shop/missing", Kind: packages.ListError}},
					},
				},
			},
			args: args{
				schemaTypeName: "Status",
				autobindPkgs:   []string{"example.com/shop/missing"},
			},
			want: want{
				err: cmpopts.AnyError,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			binder := &Binder{pkgs: tt.fields.pkgs, dirToPath: map[string]string{}}
			got, err := binder.AutobindType(tt.args.schemaTypeName, tt.args.autobindPkgs)

			if diff := cmp.Diff(tt.want.err, err, cmpopts.EquateErrors()); diff != "" {
				t.Errorf("error diff(-want +got): %s", diff)
			}

			if diff := cmp.Diff(tt.want.goType, got); diff != "" {
				t.Errorf("autobind goType diff(-want +got): %s", diff)
			}
		})
	}
}

func TestBinder_QualifyShortBinding(t *testing.T) {
	t.Parallel()

	type fields struct {
		pkgs map[string]*packages.Package
	}

	type args struct {
		binding      string
		autobindPkgs []string
	}

	type want struct {
		goType string
		ok     bool
	}

	tests := []struct {
		name   string
		fields fields
		args   args
		want   want
	}{
		{
			name: "expands the package.Type short form to the form with the import path",
			fields: fields{
				pkgs: map[string]*packages.Package{
					"example.com/shop/domain": newTestPackage(t, "example.com/shop/domain", "domain", "Status"),
				},
			},
			args: args{
				binding:      "domain.Status",
				autobindPkgs: []string{"example.com/shop/domain"},
			},
			want: want{
				goType: "example.com/shop/domain.Status",
				ok:     true,
			},
		},
		{
			name: "a binding with an import path is not a short form",
			fields: fields{
				pkgs: map[string]*packages.Package{
					"example.com/shop/domain": newTestPackage(t, "example.com/shop/domain", "domain", "Status"),
				},
			},
			args: args{
				binding:      "example.com/shop/domain.Status",
				autobindPkgs: []string{"example.com/shop/domain"},
			},
			want: want{
				goType: "",
				ok:     false,
			},
		},
		{
			// Boundary: a binding without a package, such as any
			name: "a binding without a package name is not a short form",
			fields: fields{
				pkgs: map[string]*packages.Package{
					"example.com/shop/domain": newTestPackage(t, "example.com/shop/domain", "domain", "Status"),
				},
			},
			args: args{
				binding:      "any",
				autobindPkgs: []string{"example.com/shop/domain"},
			},
			want: want{
				goType: "",
				ok:     false,
			},
		},
		{
			name: "false when no autobind package has that name",
			fields: fields{
				pkgs: map[string]*packages.Package{
					"example.com/shop/domain": newTestPackage(t, "example.com/shop/domain", "domain", "Status"),
				},
			},
			args: args{
				binding:      "order.Status",
				autobindPkgs: []string{"example.com/shop/domain"},
			},
			want: want{
				goType: "",
				ok:     false,
			},
		},
		{
			name: "false when the package does not have the type",
			fields: fields{
				pkgs: map[string]*packages.Package{
					"example.com/shop/domain": newTestPackage(t, "example.com/shop/domain", "domain", "Status"),
				},
			},
			args: args{
				binding:      "domain.Order",
				autobindPkgs: []string{"example.com/shop/domain"},
			},
			want: want{
				goType: "",
				ok:     false,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			binder := &Binder{pkgs: tt.fields.pkgs, dirToPath: map[string]string{}}
			got, ok := binder.QualifyShortBinding(tt.args.binding, tt.args.autobindPkgs)

			if diff := cmp.Diff(tt.want.goType, got); diff != "" {
				t.Errorf("qualified goType diff(-want +got): %s", diff)
			}
			if diff := cmp.Diff(tt.want.ok, ok); diff != "" {
				t.Errorf("ok diff(-want +got): %s", diff)
			}
		})
	}
}
