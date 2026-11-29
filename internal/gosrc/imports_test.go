package gosrc

import (
	"go/token"
	"go/types"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
)

// reservation is a pair of an import path and a package name passed to Imports.Reserve.
type reservation struct {
	path string
	name string
}

// newTestImports returns Imports with reserved passed to Reserve and qualified passed to Qualifier in order.
func newTestImports(t *testing.T, destPkgPath string, reserved []reservation, qualified []*types.Package) *Imports {
	t.Helper()

	imports := NewImports(destPkgPath)
	for _, r := range reserved {
		if err := imports.Reserve(r.path, r.name); err != nil {
			t.Fatalf("failed to reserve %s: %v", r.path, err)
		}
	}
	for _, pkg := range qualified {
		imports.Qualifier(pkg)
	}

	return imports
}

// newNamedType returns a named type in package pkg whose underlying type is string.
func newNamedType(pkg *types.Package, name string) *types.Named {
	return types.NewNamed(types.NewTypeName(token.NoPos, pkg, name, nil), types.Typ[types.String], nil)
}

func TestImports_Reserve(t *testing.T) {
	t.Parallel()

	type fields struct {
		destPkgPath string
		// reserved are the imports reserved beforehand
		reserved []reservation
	}

	type args struct {
		path string
		name string
	}

	type want struct {
		specs []*importSpec
		err   error
	}

	tests := []struct {
		name   string
		fields fields
		args   args
		want   want
	}{
		{
			name:   "adds a package as an import with its name",
			fields: fields{destPkgPath: "example.com/shop/gen"},
			args:   args{path: "encoding/json/v2", name: "json"},
			want: want{
				specs: []*importSpec{{path: "encoding/json/v2", name: "json", alias: "json"}},
			},
		},
		{
			name: "adding the same package with the same name keeps one import",
			fields: fields{
				destPkgPath: "example.com/shop/gen",
				reserved:    []reservation{{path: "example.com/shop/client", name: "client"}},
			},
			args: args{path: "example.com/shop/client", name: "client"},
			want: want{
				specs: []*importSpec{{path: "example.com/shop/client", name: "client", alias: "client"}},
			},
		},
		{
			// Boundary: when client and query are generated into the same package
			name:   "does not add the package of the generated file",
			fields: fields{destPkgPath: "example.com/shop/gen"},
			args:   args{path: "example.com/shop/gen", name: "gen"},
			want:   want{specs: nil},
		},
		{
			name: "adding the same package with a different name is an error",
			fields: fields{
				destPkgPath: "example.com/shop/gen",
				reserved:    []reservation{{path: "example.com/shop/client", name: "client"}},
			},
			args: args{path: "example.com/shop/client", name: "shopclient"},
			want: want{
				specs: []*importSpec{{path: "example.com/shop/client", name: "client", alias: "client"}},
				err:   cmpopts.AnyError,
			},
		},
		{
			// For example, when the package name of the query output is client
			name: "adding a different package with the same name is an error",
			fields: fields{
				destPkgPath: "example.com/shop/gen",
				reserved:    []reservation{{path: "example.com/shop/client", name: "client"}},
			},
			args: args{path: "example.com/billing/client", name: "client"},
			want: want{
				specs: []*importSpec{{path: "example.com/shop/client", name: "client", alias: "client"}},
				err:   cmpopts.AnyError,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			imports := newTestImports(t, tt.fields.destPkgPath, tt.fields.reserved, nil)

			err := imports.Reserve(tt.args.path, tt.args.name)

			if diff := cmp.Diff(tt.want.err, err, cmpopts.EquateErrors()); diff != "" {
				t.Errorf("error diff(-want +got): %s", diff)
			}

			if diff := cmp.Diff(tt.want.specs, imports.specs, cmp.AllowUnexported(importSpec{}), cmpopts.EquateEmpty()); diff != "" {
				t.Errorf("specs diff(-want +got): %s", diff)
			}
		})
	}
}

func TestImports_Qualifier(t *testing.T) {
	t.Parallel()

	type fields struct {
		destPkgPath string
		// reserved are the imports reserved beforehand
		reserved []reservation
		// qualified are the packages passed to Qualifier beforehand
		qualified []*types.Package
	}

	type args struct {
		pkg *types.Package
	}

	type want struct {
		qualifier string
		specs     []*importSpec
	}

	tests := []struct {
		name   string
		fields fields
		args   args
		want   want
	}{
		{
			name:   "adds a new package to the imports and returns the package name",
			fields: fields{destPkgPath: "example.com/shop/gen"},
			args:   args{pkg: types.NewPackage("example.com/shop/domain", "domain")},
			want: want{
				qualifier: "domain",
				specs:     []*importSpec{{path: "example.com/shop/domain", name: "domain", alias: "domain"}},
			},
		},
		{
			name: "returns the same name for a package already added",
			fields: fields{
				destPkgPath: "example.com/shop/gen",
				qualified:   []*types.Package{types.NewPackage("example.com/shop/domain", "domain")},
			},
			args: args{pkg: types.NewPackage("example.com/shop/domain", "domain")},
			want: want{
				qualifier: "domain",
				specs:     []*importSpec{{path: "example.com/shop/domain", name: "domain", alias: "domain"}},
			},
		},
		{
			name: "returns a numbered alias for a different package with the same name",
			fields: fields{
				destPkgPath: "example.com/shop/gen",
				qualified:   []*types.Package{types.NewPackage("example.com/shop/domain", "domain")},
			},
			args: args{pkg: types.NewPackage("example.com/billing/domain", "domain")},
			want: want{
				qualifier: "domain1",
				specs: []*importSpec{
					{path: "example.com/shop/domain", name: "domain", alias: "domain"},
					{path: "example.com/billing/domain", name: "domain", alias: "domain1"},
				},
			},
		},
		{
			name: "uses the next number when two packages already have the same name",
			fields: fields{
				destPkgPath: "example.com/shop/gen",
				qualified: []*types.Package{
					types.NewPackage("example.com/shop/domain", "domain"),
					types.NewPackage("example.com/billing/domain", "domain"),
				},
			},
			args: args{pkg: types.NewPackage("example.com/stock/domain", "domain")},
			want: want{
				qualifier: "domain2",
				specs: []*importSpec{
					{path: "example.com/shop/domain", name: "domain", alias: "domain"},
					{path: "example.com/billing/domain", name: "domain", alias: "domain1"},
					{path: "example.com/stock/domain", name: "domain", alias: "domain2"},
				},
			},
		},
		{
			// The names of packages the generated code writes directly (such as client) do not change
			name: "returns an alias for a package whose name collides with a reserved name",
			fields: fields{
				destPkgPath: "example.com/shop/gen",
				reserved:    []reservation{{path: "github.com/Yamashou/gqlgenc/v3/client", name: "client"}},
			},
			args: args{pkg: types.NewPackage("example.com/shop/client", "client")},
			want: want{
				qualifier: "client1",
				specs: []*importSpec{
					{path: "github.com/Yamashou/gqlgenc/v3/client", name: "client", alias: "client"},
					{path: "example.com/shop/client", name: "client", alias: "client1"},
				},
			},
		},
		{
			name: "returns the reserved name for a reserved package",
			fields: fields{
				destPkgPath: "example.com/shop/gen",
				reserved:    []reservation{{path: "encoding/json/v2", name: "json"}},
			},
			args: args{pkg: types.NewPackage("encoding/json/v2", "json")},
			want: want{
				qualifier: "json",
				specs:     []*importSpec{{path: "encoding/json/v2", name: "json", alias: "json"}},
			},
		},
		{
			// Boundary: types in the package of the generated file are written unqualified
			name:   "returns an empty string for the package of the generated file",
			fields: fields{destPkgPath: "example.com/shop/gen"},
			args:   args{pkg: types.NewPackage("example.com/shop/gen", "gen")},
			want:   want{qualifier: "", specs: nil},
		},
		{
			name:   "imports a package under vendor by the path after vendor",
			fields: fields{destPkgPath: "example.com/shop/gen"},
			args:   args{pkg: types.NewPackage("example.com/shop/vendor/github.com/google/uuid", "uuid")},
			want: want{
				qualifier: "uuid",
				specs:     []*importSpec{{path: "github.com/google/uuid", name: "uuid", alias: "uuid"}},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			imports := newTestImports(t, tt.fields.destPkgPath, tt.fields.reserved, tt.fields.qualified)

			got := imports.Qualifier(tt.args.pkg)

			if diff := cmp.Diff(tt.want.qualifier, got); diff != "" {
				t.Errorf("qualifier diff(-want +got): %s", diff)
			}

			if diff := cmp.Diff(tt.want.specs, imports.specs, cmp.AllowUnexported(importSpec{}), cmpopts.EquateEmpty()); diff != "" {
				t.Errorf("specs diff(-want +got): %s", diff)
			}
		})
	}
}

func TestImports_TypeString(t *testing.T) {
	t.Parallel()

	shopDomain := types.NewPackage("example.com/shop/domain", "domain")
	billingDomain := types.NewPackage("example.com/billing/domain", "domain")
	gen := types.NewPackage("example.com/shop/gen", "gen")

	// An interface with one method
	validator := types.NewInterfaceType([]*types.Func{
		types.NewFunc(token.NoPos, nil, "Validate", types.NewSignatureType(nil, nil, nil, nil, nil, false)),
	}, nil).Complete()

	type fields struct {
		destPkgPath string
		// qualified are the packages passed to Qualifier beforehand
		qualified []*types.Package
	}

	type args struct {
		typ types.Type
	}

	type want struct {
		typeString string
		specs      []*importSpec
	}

	tests := []struct {
		name   string
		fields fields
		args   args
		want   want
	}{
		{
			name:   "writes a built-in type as is",
			fields: fields{destPkgPath: "example.com/shop/gen"},
			args:   args{typ: types.NewPointer(types.Typ[types.String])},
			want:   want{typeString: "*string", specs: nil},
		},
		{
			name:   "qualifies a type in another package with the package name and adds the import",
			fields: fields{destPkgPath: "example.com/shop/gen"},
			args:   args{typ: types.NewSlice(types.NewPointer(newNamedType(shopDomain, "Status")))},
			want: want{
				typeString: "[]*domain.Status",
				specs:      []*importSpec{{path: "example.com/shop/domain", name: "domain", alias: "domain"}},
			},
		},
		{
			name: "qualifies a type in a package with a colliding name with the alias",
			fields: fields{
				destPkgPath: "example.com/shop/gen",
				qualified:   []*types.Package{shopDomain},
			},
			args: args{typ: types.NewMap(newNamedType(shopDomain, "Status"), newNamedType(billingDomain, "Invoice"))},
			want: want{
				typeString: "map[domain.Status]domain1.Invoice",
				specs: []*importSpec{
					{path: "example.com/shop/domain", name: "domain", alias: "domain"},
					{path: "example.com/billing/domain", name: "domain", alias: "domain1"},
				},
			},
		},
		{
			// Boundary: a type in the package of the generated file
			name:   "does not qualify a type in the package of the generated file",
			fields: fields{destPkgPath: "example.com/shop/gen"},
			args:   args{typ: types.NewPointer(newNamedType(gen, "GetUser_User"))},
			want:   want{typeString: "*GetUser_User", specs: nil},
		},
		{
			name:   "writes an empty interface as any",
			fields: fields{destPkgPath: "example.com/shop/gen"},
			args:   args{typ: types.NewMap(types.Typ[types.String], types.NewInterfaceType(nil, nil).Complete())},
			want:   want{typeString: "map[string]any", specs: nil},
		},
		{
			name:   "writes an interface with methods as is",
			fields: fields{destPkgPath: "example.com/shop/gen"},
			args:   args{typ: validator},
			want:   want{typeString: "interface{Validate()}", specs: nil},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			imports := newTestImports(t, tt.fields.destPkgPath, nil, tt.fields.qualified)

			got := imports.TypeString(tt.args.typ)

			if diff := cmp.Diff(tt.want.typeString, got); diff != "" {
				t.Errorf("typeString diff(-want +got): %s", diff)
			}

			if diff := cmp.Diff(tt.want.specs, imports.specs, cmp.AllowUnexported(importSpec{}), cmpopts.EquateEmpty()); diff != "" {
				t.Errorf("specs diff(-want +got): %s", diff)
			}
		})
	}
}
