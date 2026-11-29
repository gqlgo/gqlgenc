package typebind

import (
	"errors"
	"testing"

	"golang.org/x/tools/go/packages"

	"github.com/Yamashou/gqlgenc/v3/internal/cmputil"
)

func TestBinder_LoadErrors(t *testing.T) {
	t.Parallel()

	type fields struct {
		binder *Binder
	}

	type want struct {
		err error
	}

	tests := []struct {
		name   string
		fields fields
		want   want
	}{
		{
			name: "returns nil when no package has load errors",
			fields: fields{
				binder: &Binder{pkgs: map[string]*packages.Package{
					"example.com/shop/domain": {PkgPath: "example.com/shop/domain"},
				}},
			},
			want: want{
				err: nil,
			},
		},
		{
			// Load records nil for import paths it could not find
			name: "excludes packages that could not be loaded and were recorded as nil",
			fields: fields{
				binder: &Binder{pkgs: map[string]*packages.Package{
					"example.com/shop/missing": nil,
				}},
			},
			want: want{
				err: nil,
			},
		},
		{
			// It can also be called from paths that do not use binding (callers without a binder)
			name: "returns nil when the binder is nil",
			fields: fields{
				binder: nil,
			},
			want: want{
				err: nil,
			},
		},
		{
			// Errors with a known position get the position, and errors without one show only the message.
			// product, which has no errors, is not included
			name: "lists packages with load errors in ascending order of import path",
			fields: fields{
				binder: &Binder{pkgs: map[string]*packages.Package{
					"example.com/shop/order": {
						PkgPath: "example.com/shop/order",
						Errors: []packages.Error{
							{Pos: "order.go:12:9", Msg: "undefined: OrderID", Kind: packages.TypeError},
						},
					},
					"example.com/shop/domain": {
						PkgPath: "example.com/shop/domain",
						Errors: []packages.Error{
							{Msg: "build constraints exclude all Go files in /src/shop/domain", Kind: packages.ListError},
						},
					},
					"example.com/shop/product": {PkgPath: "example.com/shop/product"},
				}},
			},
			want: want{
				err: errors.New("package example.com/shop/domain was loaded with errors: build constraints exclude all Go files in /src/shop/domain; package example.com/shop/order was loaded with errors: order.go:12:9: undefined: OrderID"),
			},
		},
		{
			// Boundary: 3 errors, equal to the limit, are all shown, without a count of the rest
			name: "shows all errors when one package has 3 errors",
			fields: fields{
				binder: &Binder{pkgs: map[string]*packages.Package{
					"example.com/shop/order": {
						PkgPath: "example.com/shop/order",
						Errors: []packages.Error{
							{Pos: "order.go:10:2", Msg: "undefined: OrderID", Kind: packages.TypeError},
							{Pos: "order.go:11:2", Msg: "undefined: OrderNumber", Kind: packages.TypeError},
							{Pos: "order.go:12:2", Msg: "undefined: OrderStatus", Kind: packages.TypeError},
						},
					},
				}},
			},
			want: want{
				err: errors.New("package example.com/shop/order was loaded with errors: order.go:10:2: undefined: OrderID, order.go:11:2: undefined: OrderNumber, order.go:12:2: undefined: OrderStatus"),
			},
		},
		{
			name: "shows the count of the rest when one package has more than 3 errors",
			fields: fields{
				binder: &Binder{pkgs: map[string]*packages.Package{
					"example.com/shop/order": {
						PkgPath: "example.com/shop/order",
						Errors: []packages.Error{
							{Pos: "order.go:10:2", Msg: "undefined: OrderID", Kind: packages.TypeError},
							{Pos: "order.go:11:2", Msg: "undefined: OrderNumber", Kind: packages.TypeError},
							{Pos: "order.go:12:2", Msg: "undefined: OrderStatus", Kind: packages.TypeError},
							{Pos: "order.go:13:2", Msg: "undefined: OrderedAt", Kind: packages.TypeError},
							{Pos: "order.go:14:2", Msg: "undefined: CanceledAt", Kind: packages.TypeError},
						},
					},
				}},
			},
			want: want{
				err: errors.New("package example.com/shop/order was loaded with errors: order.go:10:2: undefined: OrderID, order.go:11:2: undefined: OrderNumber, order.go:12:2: undefined: OrderStatus (and 2 more)"),
			},
		},
		{
			// Boundary: 3 packages, equal to the limit, are all shown, without a count of the rest
			name: "shows all packages when 3 packages have load errors",
			fields: fields{
				binder: &Binder{pkgs: map[string]*packages.Package{
					"example.com/shop/product": {
						PkgPath: "example.com/shop/product",
						Errors:  []packages.Error{{Pos: "product.go:8:2", Msg: "undefined: ProductID", Kind: packages.TypeError}},
					},
					"example.com/shop/order": {
						PkgPath: "example.com/shop/order",
						Errors:  []packages.Error{{Pos: "order.go:10:2", Msg: "undefined: OrderID", Kind: packages.TypeError}},
					},
					"example.com/shop/customer": {
						PkgPath: "example.com/shop/customer",
						Errors:  []packages.Error{{Pos: "customer.go:6:2", Msg: "undefined: CustomerID", Kind: packages.TypeError}},
					},
				}},
			},
			want: want{
				err: errors.New("package example.com/shop/customer was loaded with errors: customer.go:6:2: undefined: CustomerID; package example.com/shop/order was loaded with errors: order.go:10:2: undefined: OrderID; package example.com/shop/product was loaded with errors: product.go:8:2: undefined: ProductID"),
			},
		},
		{
			// Even a single cause can make every loaded package fail
			name: "shows the count of the rest when more than 3 packages have load errors",
			fields: fields{
				binder: &Binder{pkgs: map[string]*packages.Package{
					"example.com/shop/product": {
						PkgPath: "example.com/shop/product",
						Errors:  []packages.Error{{Pos: "product.go:8:2", Msg: "undefined: ProductID", Kind: packages.TypeError}},
					},
					"example.com/shop/order": {
						PkgPath: "example.com/shop/order",
						Errors:  []packages.Error{{Pos: "order.go:10:2", Msg: "undefined: OrderID", Kind: packages.TypeError}},
					},
					"example.com/shop/customer": {
						PkgPath: "example.com/shop/customer",
						Errors:  []packages.Error{{Pos: "customer.go:6:2", Msg: "undefined: CustomerID", Kind: packages.TypeError}},
					},
					"example.com/shop/shipment": {
						PkgPath: "example.com/shop/shipment",
						Errors:  []packages.Error{{Pos: "shipment.go:9:2", Msg: "undefined: ShipmentID", Kind: packages.TypeError}},
					},
					"example.com/shop/warehouse": {
						PkgPath: "example.com/shop/warehouse",
						Errors:  []packages.Error{{Pos: "warehouse.go:7:2", Msg: "undefined: WarehouseID", Kind: packages.TypeError}},
					},
				}},
			},
			want: want{
				err: errors.New("package example.com/shop/customer was loaded with errors: customer.go:6:2: undefined: CustomerID; package example.com/shop/order was loaded with errors: order.go:10:2: undefined: OrderID; package example.com/shop/product was loaded with errors: product.go:8:2: undefined: ProductID; and 2 more package(s)"),
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := tt.fields.binder.LoadErrors()

			if !cmputil.EqualErrorMessage(tt.want.err, err) {
				t.Errorf("error:\nwant: %v\n got: %v", tt.want.err, err)
			}
		})
	}
}
