package main

import (
	"bytes"
	json "encoding/json/v2"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/transport"

	"github.com/Yamashou/gqlgenc/v3/client"
	"github.com/Yamashou/gqlgenc/v3/internal/clientopt"
	"github.com/Yamashou/gqlgenc/v3/testdata/integration/basic/domain"
	"github.com/Yamashou/gqlgenc/v3/testdata/integration/basic/query"
	"github.com/Yamashou/gqlgenc/v3/testdata/integration/basic/schema"
	inlinefragmentsgen "github.com/Yamashou/gqlgenc/v3/testdata/integration/inline-fragments/gen"
	operationnamegen "github.com/Yamashou/gqlgenc/v3/testdata/integration/operation-name-not-go-style/gen"
	samepackagegen "github.com/Yamashou/gqlgenc/v3/testdata/integration/samepackage/gen"
	selfbindgen "github.com/Yamashou/gqlgenc/v3/testdata/integration/selfbind/gen"
)

func Test_IntegrationTest_NoModelGen(t *testing.T) {
	type want struct {
		file          string
		userOperation *domain.UserOperation
	}
	tests := []struct {
		name            string
		testDir         string
		wantErr         bool
		wantErrContains string
		want            want
	}{
		{
			name:    "basic test",
			testDir: "testdata/integration/basic/",
			wantErr: false,
			want: want{
				file: "./want/query_gen.go.txt",
				userOperation: &domain.UserOperation{
					OptionalUser: &domain.UserOperation_OptionalUser{
						// User.id has @goField(type: ...UserID) in the schema, so the response field is domain.UserID
						ID:    domain.UserID("2"),
						Name:  "Sam Smith",
						Email: "sam.smith@example.com",
					},
					Article: &domain.UserOperation_Article{
						ID:           "article-1",
						Title:        "Test Article",
						Tags:         []string{"tag1", "tag2", "tag3"},
						OptionalTags: &[]string{"optional1", "optional2"},
						Comments: []*domain.UserOperation_Article_Comments{
							{ID: "1", Text: "First comment"},
							{ID: "2", Text: "Second comment"},
						},
						OptionalComments: &[]*domain.UserOperation_Article_OptionalComments{
							{ID: "3", Text: "Optional comment"},
						},
						Rating:         4.5,
						OptionalRating: new(3.8),
						NullableElementsList: []*string{
							new("element1"),
							nil,
							new("element2"),
						},
						FullyNullableList: &[]*string{
							new("nullable1"),
							nil,
						},
						Statuses:         []domain.Status{domain.StatusActive, domain.StatusInactive},
						OptionalStatuses: &[]domain.Status{domain.StatusActive},
						Addresses: []*domain.UserOperation_Article_Addresses{
							{
								Street: "Public St",
								AddressView: domain.AddressView{
									ID:     "addr1",
									Street: "Public St",
									Public: true,
								},
								PrivateAddressFields: domain.PrivateAddressFields{
									ID:      "addr1",
									Street:  "Public St",
									Private: false,
								},
							},
							{
								Street: "Private St",
								PrivateAddressFields: domain.PrivateAddressFields{
									ID:      "addr2",
									Street:  "Private St",
									Private: true,
								},
								AddressView: domain.AddressView{
									ID:     "addr2",
									Street: "Private St",
									Public: false,
								},
							},
						},
						OptionalAddresses: &[]*domain.UserOperation_Article_OptionalAddresses{
							{
								Street:        "Optional St",
								PublicAddress: &domain.UserOperation_Article_OptionalAddresses_PublicAddress{Public: false},
								Typename:      "PublicAddress",
							},
						},
						Profiles: []*domain.UserOperation_Article_Profiles{
							{
								PublicProfileFields: domain.PublicProfileFields{
									ID:     "prof1",
									Status: domain.StatusActive,
								},
								PrivateProfileFields: domain.PrivateProfileFields{
									ID: "prof1",
								},
							},
							{
								PrivateProfileFields: domain.PrivateProfileFields{
									ID:  "prof2",
									Age: new(25),
								},
								PublicProfileFields: domain.PublicProfileFields{
									ID: "prof2",
								},
							},
						},
						OptionalProfiles: &[]*domain.UserOperation_Article_OptionalProfiles{
							{
								PublicProfile: &domain.UserOperation_Article_OptionalProfiles_PublicProfile{Status: domain.StatusInactive},
								Typename:      "PublicProfile",
							},
						},
						Matrix: [][]string{
							{"a", "b", "c"},
							{"d", "e", "f"},
						},
						OptionalMatrix: &[][]string{
							{"x", "y"},
						},
						// A union in a nested list ([[Profile!]!]!) is generated as [][]* with a single pointer and told apart by __typename
						ProfileGrid: [][]*domain.UserOperation_Article_ProfileGrid{
							{
								{
									PublicProfile: &domain.UserOperation_Article_ProfileGrid_PublicProfile{ID: "grid1", Status: domain.StatusActive},
									Typename:      "PublicProfile",
								},
								{
									PrivateProfile: &domain.UserOperation_Article_ProfileGrid_PrivateProfile{Age: new(7), ID: "grid2"},
									Typename:       "PrivateProfile",
								},
							},
						},
					},
					Metadata: &domain.UserOperation_Metadata{
						ID:   "metadata-1",
						Data: new(`{"key":"value","number":123}`),
						// Regression test for decoding scalar Map (map[string]any) (gqlgo/gqlgenc#76)
						Properties: &map[string]any{
							"propKey1": "123",
							"propKey2": "test",
						},
						// Regression test for decoding an int-based enum binding (@goModel/@goEnum) (gqlgo/gqlgenc#229)
						Level: domain.LevelHigh,
					},
					User: domain.UserOperation_User{
						Email: "john.doe@example.com",
						User: &domain.UserOperation_User_User{
							UserFragment2: domain.UserFragment2{Name: "John Doe"},
							Name:          "John Doe",
						},
						UserFragment1: domain.UserFragment1{
							User: &domain.UserFragment1_User{
								Name: "John Doe",
							},
							Typename: "User",
							Name:     "John Doe",
							Profile: domain.UserFragment1_Profile{
								PrivateProfile: &domain.UserFragment1_Profile_PrivateProfile{
									Age: func() *int { i := 30; return &i }(),
								},
								Typename: "PrivateProfile",
							},
						},
						UserFragment2: domain.UserFragment2{Name: "John Doe"},
						Typename:      "User",
						Name:          "John Doe",
						Name2:         "John Doe",
						SmallPic:      "https://example.com/pic_1_50.jpg",
						LargePic:      "https://example.com/pic_1_500.jpg",
						DefaultPic:    "https://example.com/pic_1_100.jpg",
						Address: domain.UserOperation_User_Address{
							Street: "123 Main St",
							PrivateAddressFields: domain.PrivateAddressFields{
								ID:     "addr1",
								Street: "123 Main St",
							},
							AddressView: domain.AddressView{
								ID:     "addr1",
								Street: "123 Main St",
							},
						},
						Profile: domain.UserOperation_User_Profile{
							PrivateProfileFields: domain.PrivateProfileFields{
								ID:  "profile1",
								Age: func() *int { i := 30; return &i }(),
							},
							PublicProfileFields: domain.PublicProfileFields{
								ID: "profile1",
							},
						},
						Profile2: domain.UserOperation_User_Profile2{
							PrivateProfile: &domain.UserOperation_User_Profile2_PrivateProfile{
								Age: func() *int { i := 30; return &i }(),
							},
							Typename: "PrivateProfile",
						},
						OptionalProfile: &domain.UserOperation_User_OptionalProfile{
							PublicProfileFields: domain.PublicProfileFields{
								ID:     "profile2",
								Status: domain.StatusActive,
							},
							PrivateProfileFields: domain.PrivateProfileFields{
								ID: "profile2",
							},
						},
						OptionalAddress: &domain.UserOperation_User_OptionalAddress{
							Street: "456 Elm St",
							PublicAddress: &domain.UserOperation_User_OptionalAddress_PublicAddress{
								Street: "456 Elm St",
							},
							Typename: "PublicAddress",
						},
					},
				},
			},
		},
		{
			name:    "circular fragments test - should fail due to fragment cycle",
			testDir: "testdata/integration/circular-fragments/",
			wantErr: true,
		},
		{
			// foo_bar and fooBar collide on the same Go field name FooBar (gqlgo/gqlgenc#108).
			// model is set, but Object types are removed from model_gen.go by the filter that generates only
			// inputs/enums (model_gen.go has no declarations), so the collision surfaces not in model_gen.go but when
			// generating the query response type GetObject_Object. Generation fails, so no model_gen.go is left.
			name:            "duplicate fields test - should fail with a Go field name collision in the query type",
			testDir:         "testdata/integration/duplicate-fields/",
			wantErr:         true,
			wantErrContains: `GetObject_Object map to the same Go field name "FooBar"`,
		},
		{
			// A field aliased Item and ... on Item both become the Go field Item.
			// Previously this was not an error, and the field aliased Item was silently dropped from the generated type
			name:            "field alias equal to an inline fragment type condition - should fail with a Go field name collision",
			testDir:         "testdata/integration/name-collision-field-inline-fragment/",
			wantErr:         true,
			wantErrContains: `field Item and inline fragment on Item in AliasEqualsTypeCondition_Node map to the same Go field name "Item"`,
		},
		{
			// ...Item and ... on Item both become the Go field Item.
			// Previously this was not an error, and the inline fragment branch was silently dropped from the generated type
			name:            "fragment name equal to an inline fragment type condition - should fail with a Go field name collision",
			testDir:         "testdata/integration/name-collision-fragment-inline-fragment/",
			wantErr:         true,
			wantErrContains: `fragment spread Item and inline fragment on Item in SpreadEqualsTypeCondition_Node map to the same Go field name "Item"`,
		},
		{
			// query Payload and fragment Payload both become the Go type Payload.
			// Previously the type Payload was declared twice, and the generated code did not compile
			name:            "operation and fragment with the same name - should fail with a Go type name collision",
			testDir:         "testdata/integration/type-name-collision-operation-fragment/",
			wantErr:         true,
			wantErrContains: `fragment Payload and operation Payload generate the same Go type name "Payload"`,
		},
		{
			// The type of fragment Q_Payload gets the same name as Q_Payload, the type of payload in query Q.
			// Previously the later type overwrote the earlier one, and message was silently dropped from Q's payload
			name:            "fragment name equal to a nested type name - should fail with a Go type name collision",
			testDir:         "testdata/integration/type-name-collision-fragment-nested-type/",
			wantErr:         true,
			wantErrContains: `field payload in Q and fragment Q_Payload generate the same Go type name "Q_Payload"`,
		},
		{
			// In UC1 (generate.model.file not set), selecting an enum bound by neither autobind nor @goModel as a
			// query leaf fails with an error containing the type name instead of panicking (#4 regression).
			// This is the path in CreateResponseTypes (GoTypeGenerator), which resolves leaf types.
			name:            "unbound enum test - should fail with a clean error, not panic",
			testDir:         "testdata/integration/unbound-enum/",
			wantErr:         true,
			wantErrContains: `no Go model is bound for GraphQL type "Status"`,
		},
		{
			// An unbound input type used as a variable in UC1. The leaf ok is bound as Boolean (built-in), so
			// CreateResponseTypes succeeds, and the unbound type is an error in CreateOperations (OperationGenerator),
			// which resolves the variable SearchFilter (the OperationGenerator path of #4).
			name:            "unbound input variable test - should fail in the operation generator",
			testDir:         "testdata/integration/unbound-input/",
			wantErr:         true,
			wantErrContains: `failed to create operations: no Go model is bound for GraphQL type "SearchFilter"`,
		},
		{
			// When a bound package cannot be loaded (here every file is excluded by build constraints), none of its
			// types are bound, and enum Status fails as unbound. The package load error is attached to the error so it
			// can be told apart from a configuration mistake where the bound package has no such type.
			name:            "bind unloadable package test - should report the package load error",
			testDir:         "testdata/integration/bind-unloadable-package/",
			wantErr:         true,
			wantErrContains: `no Go model is bound for GraphQL type "Status": generate it by setting generate.model.file, or bind it via bind.type.packages / @goModel (package github.com/Yamashou/gqlgenc/v3/testdata/integration/bind-unloadable-package/domain was loaded with errors: build constraints exclude all Go files in `,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("panic: %v", r)
				}
			}()

			////////////////////////////////////////////////////////////////////////////////////////////////////////////
			// Query and client generation
			t.Chdir(tt.testDir)
			err := run(t.Context())
			if tt.wantErr {
				switch {
				case err == nil:
					t.Errorf("run() expected error but got nil")
				case tt.wantErrContains != "" && !strings.Contains(err.Error(), tt.wantErrContains):
					t.Errorf("run() error = %q, want it to contain %q", err, tt.wantErrContains)
				}
				return // When an error is expected, the test ends here
			}
			if err != nil {
				t.Errorf("run() error = %v", err)
			}

			// Compare the content of the generated file with the want file
			actualFilePath := "domain/query_gen.go"
			wantFilePath := tt.want.file
			compareFiles(t, wantFilePath, actualFilePath)

			////////////////////////////////////////////////////////////////////////////////////////////////////////////
			// send request test
			ctx := t.Context()

			es := schema.NewExecutableSchema(schema.Config{Resolvers: &schema.Resolver{}})
			srv := handler.New(es)
			srv.AddTransport(transport.POST{})
			srv.AddTransport(transport.GET{})

			rawClient := client.NewClient(
				"http://local/graphql",
				client.HTTPOption(clientopt.WithRoundTripper(func(http.RoundTripper) http.RoundTripper {
					return handlerRoundTripper{handler: srv}
				})),
			)

			// Query
			{
				size := 100
				userID := "1"
				userStatus := domain.StatusActive
				userOperation, err := rawClient.Post(ctx, query.UserOperationOp, query.UserOperationVars{
					ArticleID:    "article-1",
					MetadataID:   "metadata-1",
					Size:         graphql.OmittableOf[*int](&size),
					UserID:       graphql.OmittableOf[*string](&userID),
					UserStatus:   graphql.OmittableOf[*domain.Status](&userStatus),
					IncludeEmail: false,
					SkipName:     true,
				})
				if err != nil {
					t.Errorf("request failed: %v", err)
				}
				if diff := cmp.Diff(tt.want.userOperation, userOperation); diff != "" {
					t.Errorf("integrationTest mismatch (-want +got):\n%s", diff)
				}
			}
			// Query with list-type variables (formerly listvars: checks that a scalar list [ID!]!, an input list
			// [FilterInput!]! and a nested list [[String!]] are encoded with their structure kept and accepted
			// by a real server)
			{
				matrixRow := []string{"x", "y"}
				filteredKeys, err := rawClient.Post(ctx, query.FilteredKeysOp, query.FilteredKeysVars{
					Filters: []domain.FilterInput{{Key: "k", Value: "v"}},
					Ids:     []string{"1", "2"},
					Matrix:  graphql.OmittableOf(&[]*[]string{&matrixRow}),
				})
				if err != nil {
					t.Errorf("request failed: %v", err)
				}
				// The resolver returns ids as is
				if diff := cmp.Diff(&domain.FilteredKeys{FilteredKeys: []string{"1", "2"}}, filteredKeys); diff != "" {
					t.Errorf("filteredKeys mismatch (-want +got):\n%s", diff)
				}
			}
			// Marshal / Unmarshal round-trip (JSON persistence of a response type with fragments)
			// Fragment fields are json:"-", so unless the generated MarshalJSONTo flattens the fragment contents
			// into the same object, the fragment parts are silently lost when persisting and
			// restoring.
			{
				data, err := json.Marshal(tt.want.userOperation)
				if err != nil {
					t.Errorf("marshal round-trip failed: %v", err)
				}
				var restored domain.UserOperation
				if err := json.Unmarshal(data, &restored); err != nil {
					t.Errorf("unmarshal round-trip failed: %v", err)
				}
				if diff := cmp.Diff(tt.want.userOperation, &restored); diff != "" {
					t.Errorf("round-trip mismatch (-want +got):\n%s", diff)
				}
			}
			// Query via GET
			{
				size := 100
				userID := "1"
				userStatus := domain.StatusActive
				userOperation, err := rawClient.Get(ctx, query.UserOperationOp, query.UserOperationVars{
					ArticleID:    "article-1",
					MetadataID:   "metadata-1",
					Size:         graphql.OmittableOf[*int](&size),
					UserID:       graphql.OmittableOf[*string](&userID),
					UserStatus:   graphql.OmittableOf[*domain.Status](&userStatus),
					IncludeEmail: false,
					SkipName:     true,
				})
				if err != nil {
					t.Errorf("request failed: %v", err)
				}
				if diff := cmp.Diff(tt.want.userOperation, userOperation); diff != "" {
					t.Errorf("integrationTest mismatch (-want +got):\n%s", diff)
				}
			}
			// Test field argument default values (schema-level defaults)
			{
				size := 100
				userOperation, err := rawClient.Post(ctx, query.UserOperationOp, query.UserOperationVars{
					ArticleID:    "article-1",
					MetadataID:   "metadata-1",
					Size:         graphql.OmittableOf[*int](&size),
					IncludeEmail: false,
					SkipName:     true,
				})
				if err != nil {
					t.Errorf("request failed: %v", err)
				}
				// Omitting UserID / UserStatus leaves the Omittable zero value = undefined, which omitzero
				// excludes from variables. GraphQL schema defaults apply only when a variable is omitted,
				// so check that the resolver returns the default "John Doe".
				if userOperation.User.UserFragment2.Name != "John Doe" {
					t.Errorf("expected user name to be 'John Doe', got '%s'", userOperation.User.UserFragment2.Name)
				}
			}

			// Evaluate @skip / @include on a real server. With include=true, emailIfIncluded, and with skip=false,
			// nameIfNotSkipped are in the response and their pointers are set (distinguishable from nil when absent).
			{
				userOperation, err := rawClient.Post(ctx, query.UserOperationOp, query.UserOperationVars{
					ArticleID:    "article-1",
					MetadataID:   "metadata-1",
					IncludeEmail: true,
					SkipName:     false,
				})
				if err != nil {
					t.Errorf("request failed: %v", err)
				}
				if userOperation.User.EmailIfIncluded == nil {
					t.Error("emailIfIncluded should be non-nil when @include(if: true)")
				}
				if userOperation.User.NameIfNotSkipped == nil {
					t.Error("nameIfNotSkipped should be non-nil when @skip(if: false)")
				}
			}

			// Mutation
			{
				input := domain.UpdateUserInput{
					ID:   "1",
					Name: graphql.OmittableOf[*string](nil),
				}
				updateUser, err := rawClient.Post(ctx, query.UpdateUserOp, query.UpdateUserVars{Input: input})
				if err != nil {
					t.Errorf("request failed: %v", err)
				}
				if updateUser.GetUpdateUser().User.Name != "nil" {
					t.Errorf("expected name to be 'nil', got '%s'", updateUser.GetUpdateUser().User.Name)
				}
			}
			{
				input := domain.UpdateUserInput{
					ID:   "1",
					Name: graphql.Omittable[*string]{},
				}
				updateUser, err := rawClient.Post(ctx, query.UpdateUserOp, query.UpdateUserVars{Input: input})
				if err != nil {
					t.Errorf("request failed: %v", err)
				}
				if updateUser.GetUpdateUser().User.Name != "undefined" {
					t.Errorf("expected name to be 'undefined', got '%s'", updateUser.GetUpdateUser().User.Name)
				}
			}
			{
				input := domain.UpdateUserInput{
					ID:   "1",
					Name: graphql.OmittableOf[*string](new("Sam Smith")),
				}
				updateUser, err := rawClient.Post(ctx, query.UpdateUserOp, query.UpdateUserVars{Input: input})
				if err != nil {
					t.Errorf("request failed: %v", err)
				}
				if updateUser.GetUpdateUser().User.Name != "Sam Smith" {
					t.Errorf("expected name to be 'Sam Smith', got '%s'", updateUser.GetUpdateUser().User.Name)
				}
			}
			// Test nested input object type (UserSettingsInput)
			{
				input := domain.UpdateUserInput{
					ID:   "1",
					Name: graphql.OmittableOf[*string](new("Test User")),
					Settings: graphql.OmittableOf[*domain.UserSettingsInput](&domain.UserSettingsInput{
						Theme:         "dark",
						Notifications: true,
					}),
				}
				updateUser, err := rawClient.Post(ctx, query.UpdateUserOp, query.UpdateUserVars{Input: input})
				if err != nil {
					t.Errorf("request failed: %v", err)
				}
				if updateUser.GetUpdateUser().User.Settings == nil {
					t.Errorf("expected settings to be set, got nil")
				}
				if updateUser.GetUpdateUser().User.Settings.Theme != "dark" {
					t.Errorf("expected theme to be 'dark', got '%s'", updateUser.GetUpdateUser().User.Settings.Theme)
				}
				if updateUser.GetUpdateUser().User.Settings.Notifications != true {
					t.Errorf("expected notifications to be true, got %v", updateUser.GetUpdateUser().User.Settings.Notifications)
				}
			}
			{
				input := domain.UpdateUserInput{
					ID:       "1",
					Name:     graphql.OmittableOf[*string](new("Test User")),
					Settings: graphql.OmittableOf[*domain.UserSettingsInput](nil),
				}
				updateUser, err := rawClient.Post(ctx, query.UpdateUserOp, query.UpdateUserVars{Input: input})
				if err != nil {
					t.Errorf("request failed: %v", err)
				}
				if updateUser.GetUpdateUser().User.Settings != nil {
					t.Errorf("expected settings to be nil, got %+v", updateUser.GetUpdateUser().User.Settings)
				}
			}
			{
				input := domain.UpdateUserInput{
					ID:       "1",
					Name:     graphql.OmittableOf[*string](new("Test User")),
					Settings: graphql.Omittable[*domain.UserSettingsInput]{},
				}
				updateUser, err := rawClient.Post(ctx, query.UpdateUserOp, query.UpdateUserVars{Input: input})
				if err != nil {
					t.Errorf("request failed: %v", err)
				}
				if updateUser.GetUpdateUser().User.Settings != nil {
					t.Errorf("expected settings to be nil (omitted), got %+v", updateUser.GetUpdateUser().User.Settings)
				}
			}
		})
	}
}

// When query and client are output to the same directory (= the same Go package), client_gen.go refers to
// the response types and Document constants without qualifying them with its own package name. A regression
// test, because qualifying them would self-import the package and fail to compile (breaking the v0-compatible
// single-directory layout).
func Test_IntegrationTest_SamePackage(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("panic: %v", r)
		}
	}()

	t.Chdir("testdata/integration/samepackage/")
	if err := run(t.Context()); err != nil {
		t.Fatalf("run() error = %v", err)
	}

	// Check from the file content that it is generated without qualification
	compareFiles(t, "./want/client_gen.go.txt", "gen/client_gen.go")

	// Importing and referring to the committed gen package also ensures that the generated code
	// compiles
	if samepackagegen.GetUserOp.Name != "GetUser" {
		t.Errorf("GetUserOp.Name = %q, want %q", samepackagegen.GetUserOp.Name, "GetUser")
	}
}

// Checks that when operation names are not in the form of exported Go names (getUser, GetUserId,
// get_user_name), the types in query_gen.go are declared with the same Go names as in client_gen.go (GetUser,
// GetUserID, GetUserName). Declaring the types with the original names would leave client_gen.go's references
// undefined and fail to compile.
func Test_IntegrationTest_OperationNameNotGoStyle(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("panic: %v", r)
		}
	}()

	t.Chdir("testdata/integration/operation-name-not-go-style/")
	if err := run(t.Context()); err != nil {
		t.Fatalf("run() error = %v", err)
	}

	// Importing and referring to the committed gen package also ensures that the generated code
	// compiles. Name is sent to the server, so it keeps the original name.
	got := []string{
		operationnamegen.GetUserOp.Name,
		operationnamegen.GetUserIDOp.Name,
		operationnamegen.GetUserNameOp.Name,
	}
	want := []string{"getUser", "GetUserId", "get_user_name"}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("operation names diff(-want +got): %s", diff)
	}
}

// Regression test for the self-referencing layout where the model output package is also listed in
// bind.type.packages and handwritten code (gen/helper.go) refers to generated types. model_gen.go is moved out
// of the output path at the start of regeneration, so autobind loads "a broken package whose handwritten code
// refers to undefined types". Unless the binder (internal/typebind) cache is evicted after modelgen writes
// model_gen.go, codegen's type resolution sees the state before generation and fails with unable to find type.
func Test_IntegrationTest_SelfBind(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("panic: %v", r)
		}
	}()

	t.Chdir("testdata/integration/selfbind/")
	if err := run(t.Context()); err != nil {
		t.Fatalf("run() error = %v", err)
	}

	// Importing and referring to the committed gen package also ensures that the generated code
	// compiles
	if got := selfbindgen.DefaultCode(); got != selfbindgen.DiscountErrorCodeActive {
		t.Errorf("DefaultCode() = %q, want %q", got, selfbindgen.DiscountErrorCodeActive)
	}
}

// Checks that with generate.model.onlyUsed: false, every Input / Enum type in the schema is generated,
// including Input / Enum types not used by queries (UnusedFilter / UnusedKind). The default (true) usage
// filter is covered by the modelgen fixture.
func Test_IntegrationTest_ModelOnlyUsedFalse(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("panic: %v", r)
		}
	}()

	t.Chdir("testdata/integration/onlyused/")
	if err := run(t.Context()); err != nil {
		t.Fatalf("run() error = %v", err)
	}

	compareFiles(t, "./want/model_gen.go.txt", "gen/model_gen.go")
}

// Checks that several configuration files can be processed in order in one run. gqlgen's package cache
// (go list + type-checking results) is shared between configs, so the outputs are compared with the want files
// to confirm they are identical to those of separate runs.
func Test_IntegrationTest_MultipleConfigs(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("panic: %v", r)
		}
	}()

	// run chdirs to the configuration file's directory, so restore it at the end of the test
	t.Chdir(".")

	basicDir, err := filepath.Abs("testdata/integration/basic")
	if err != nil {
		t.Fatalf("failed to resolve basic dir: %v", err)
	}
	samePackageDir, err := filepath.Abs("testdata/integration/samepackage")
	if err != nil {
		t.Fatalf("failed to resolve samepackage dir: %v", err)
	}

	if err := run(t.Context(),
		filepath.Join(basicDir, ".gqlgenc.yml"),
		filepath.Join(samePackageDir, ".gqlgenc.yml"),
	); err != nil {
		t.Fatalf("run() error = %v", err)
	}

	compareFiles(t, filepath.Join(basicDir, "want/query_gen.go.txt"), filepath.Join(basicDir, "domain/query_gen.go"))
	compareFiles(t, filepath.Join(samePackageDir, "want/client_gen.go.txt"), filepath.Join(samePackageDir, "gen/client_gen.go"))
}

// Regression test for the handling of output files.
//   - When the usage filter removes every type, no model_gen.go with only a package clause is left (gqlgo/gqlgenc#327)
//   - Outputs whose generated content is unchanged are not rewritten (keeping the modification time so downstream builds do not rerun)
//   - When generation fails, the previous outputs are restored instead of deleted (gqlgo/gqlgenc#322)
func Test_IntegrationTest_KeepOutputs(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("panic: %v", r)
		}
	}()

	t.Chdir("testdata/integration/keep-outputs/")

	if err := run(t.Context()); err != nil {
		t.Fatalf("run() error = %v", err)
	}

	// The queries do not use the schema's Enum (Unused), so no model_gen.go is output.
	// No backup files (.gqlgenc.bak) are left either
	generated := readOutputFiles(t, "gen")
	if diff := cmp.Diff([]string{"client_gen.go", "query_gen.go"}, slices.Sorted(maps.Keys(generated))); diff != "" {
		t.Errorf("generated files diff(-want +got): %s", diff)
	}
	generatedModTimes := outputModTimes(t, "gen")

	// Generating again from the same input does not rewrite outputs with the same content
	if err := run(t.Context()); err != nil {
		t.Fatalf("second run() error = %v", err)
	}
	if diff := cmp.Diff(generated, readOutputFiles(t, "gen")); diff != "" {
		t.Errorf("files after second run diff(-want +got): %s", diff)
	}
	if diff := cmp.Diff(generatedModTimes, outputModTimes(t, "gen")); diff != "" {
		t.Errorf("mod times after second run diff(-want +got): %s", diff)
	}

	// The query of broken.gqlgenc.yml selects a field not in the schema, so generation fails.
	// Even on failure the previous outputs are not deleted, and neither their content nor modification times change
	if err := run(t.Context(), "broken.gqlgenc.yml"); err == nil {
		t.Fatal("run() with a query selecting an unknown field should return an error, got nil")
	}
	if diff := cmp.Diff(generated, readOutputFiles(t, "gen")); diff != "" {
		t.Errorf("files after failed run diff(-want +got): %s", diff)
	}
	if diff := cmp.Diff(generatedModTimes, outputModTimes(t, "gen")); diff != "" {
		t.Errorf("mod times after failed run diff(-want +got): %s", diff)
	}
}

// Regression test for inline fragments and selection merging. It compares the generated code with want, decodes
// responses into the generated types, and checks that the branch matching __typename is filled.
func Test_IntegrationTest_InlineFragments(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("panic: %v", r)
		}
	}()

	t.Chdir("testdata/integration/inline-fragments/")
	if err := run(t.Context()); err != nil {
		t.Fatalf("run() error = %v", err)
	}

	compareFiles(t, "./want/query_gen.go.txt", "gen/query_gen.go")
	compareFiles(t, "./want/client_gen.go.txt", "gen/client_gen.go")

	type args struct {
		response string
		out      any
	}

	type want struct {
		data any
	}

	tests := []struct {
		name string
		args args
		want want
	}{
		{
			// Image implements Node and File, and Document satisfies the three type conditions Node, File and Document.
			// The type condition names (Node, File) do not match __typename (Image, Document) (gqlgo/gqlgenc#325)
			name: "a type condition on an interface is filled by the __typename of an implementing concrete type",
			args: args{
				response: `{"files":[{"__typename":"Image","id":"1","filename":"a.png"},{"__typename":"Document","id":"2","filename":"b.pdf","title":"B"}]}`,
				out:      &inlinefragmentsgen.Files{},
			},
			want: want{
				data: &inlinefragmentsgen.Files{
					Files: []*inlinefragmentsgen.Files_Files{
						{
							File:     &inlinefragmentsgen.Files_Files_File{Filename: "a.png"},
							Node:     &inlinefragmentsgen.Files_Files_Node{ID: "1"},
							Typename: "Image",
						},
						{
							Document: &inlinefragmentsgen.Files_Files_Document{Title: "B"},
							File:     &inlinefragmentsgen.Files_Files_File{Filename: "b.pdf"},
							Node:     &inlinefragmentsgen.Files_Files_Node{ID: "2"},
							Typename: "Document",
						},
					},
				},
			},
		},
		{
			name: "a type condition on a concrete type inside a type condition on an interface is also filled",
			args: args{
				response: `{"node":{"__typename":"Image","filename":"a.png","width":640}}`,
				out:      &inlinefragmentsgen.NodeFile{},
			},
			want: want{
				data: &inlinefragmentsgen.NodeFile{
					Node: &inlinefragmentsgen.NodeFile_Node{
						File: &inlinefragmentsgen.NodeFile_Node_File{
							Image:    &inlinefragmentsgen.NodeFile_Node_File_Image{Width: 640},
							Typename: "Image",
							Filename: "a.png",
						},
						Typename: "Image",
					},
				},
			},
		},
		{
			// Item implements Node but not File, so the ... on File branch stays nil
			name: "branches are not filled for a concrete type that does not satisfy the type condition",
			args: args{
				response: `{"node":{"__typename":"Item"}}`,
				out:      &inlinefragmentsgen.NodeFile{},
			},
			want: want{
				data: &inlinefragmentsgen.NodeFile{
					Node: &inlinefragmentsgen.NodeFile_Node{
						Typename: "Item",
					},
				},
			},
		},
		{
			// HttpError is spelled differently from its Go name (HTTPError). __typename is returned as the GraphQL type name
			name: "tells union members apart by __typename with the GraphQL type name",
			args: args{
				response: `{"search":[{"__typename":"HttpError","message":"not found"},{"__typename":"Item","name":"pen"},{"__typename":"Image","width":640}]}`,
				out:      &inlinefragmentsgen.Search{},
			},
			want: want{
				data: &inlinefragmentsgen.Search{
					Search: []*inlinefragmentsgen.Search_Search{
						{
							HTTPError: &inlinefragmentsgen.Search_Search_HTTPError{Message: "not found"},
							Typename:  "HttpError",
						},
						{
							Item:     &inlinefragmentsgen.Search_Search_Item{Name: "pen"},
							Typename: "Item",
						},
						{
							Image:    &inlinefragmentsgen.Search_Search_Image{Width: 640},
							Typename: "Image",
						},
					},
				},
			},
		},
		{
			// The subfields of both detail { code } and detail { note } remain in the type (gqlgo/gqlgenc#282)
			name: "all subfields are decoded even when the same field is selected several times",
			args: args{
				response: `{"payload":{"success":true,"message":"ok","detail":{"code":7,"note":"memo"}}}`,
				out:      &inlinefragmentsgen.PayloadTwice{},
			},
			want: want{
				data: &inlinefragmentsgen.PayloadTwice{
					Payload: &inlinefragmentsgen.PayloadTwice_Payload{
						Detail: &inlinefragmentsgen.PayloadTwice_Payload_Detail{
							Code: 7,
							Note: func() *string { note := "memo"; return &note }(),
						},
						Message: func() *string { message := "ok"; return &message }(),
						Success: true,
					},
				},
			},
		},
		{
			// ... on Item { id } and ... on Item { name parent { id } } become one branch Item.
			// ... { id } without a type condition becomes the branch for a type condition on the outer type Node
			name: "inline fragments on the same type merge into one branch, and ones without a type condition become the outer type's branch",
			args: args{
				response: `{"node":{"__typename":"Item","id":"1","name":"pen","parent":{"id":"0"}}}`,
				out:      &inlinefragmentsgen.NodeRepeated{},
			},
			want: want{
				data: &inlinefragmentsgen.NodeRepeated{
					Node: &inlinefragmentsgen.NodeRepeated_Node{
						Item: &inlinefragmentsgen.NodeRepeated_Node_Item{
							ID:     "1",
							Name:   "pen",
							Parent: &inlinefragmentsgen.NodeRepeated_Node_Item_Parent{ID: "0"},
						},
						Node:     &inlinefragmentsgen.NodeRepeated_Node_Node{ID: "1"},
						Typename: "Item",
					},
				},
			},
		},
		{
			// When $withDetail is false, payload is returned by the unconditional selection, but success and detail,
			// which are only in the conditional selection, are not. success is *bool even though it is a non-null
			// Boolean!, and nil means it was not returned
			name: "merging conditional and unconditional selections makes subfields only in the conditional selection nil",
			args: args{
				response: `{"payload":{"message":"ok"}}`,
				out:      &inlinefragmentsgen.PayloadConditional{},
			},
			want: want{
				data: &inlinefragmentsgen.PayloadConditional{
					Payload: &inlinefragmentsgen.PayloadConditional_Payload{
						Detail:  nil,
						Message: func() *string { message := "ok"; return &message }(),
						Success: nil,
					},
				},
			},
		},
		{
			// When $withName is true, __typename and name of the conditional selection are returned and the Item branch is filled.
			// __typename is generated as string even when injected into a conditional selection, so a switch can tell types apart
			name: "an inline fragment only in a conditional selection fills its branch by __typename",
			args: args{
				response: `{"node":{"__typename":"Item","id":"1","name":"pen"}}`,
				out:      &inlinefragmentsgen.NodeConditionalFragment{},
			},
			want: want{
				data: &inlinefragmentsgen.NodeConditionalFragment{
					Node: &inlinefragmentsgen.NodeConditionalFragment_Node{
						Item:     &inlinefragmentsgen.NodeConditionalFragment_Node_Item{Name: func() *string { name := "pen"; return &name }()},
						Typename: "Item",
						ID:       "1",
					},
				},
			},
		},
		{
			// When $withName is false, __typename is not returned and is an empty string, and no branch is filled
			name: "when the conditional selection is not returned, __typename is an empty string and the branches are nil",
			args: args{
				response: `{"node":{"id":"1"}}`,
				out:      &inlinefragmentsgen.NodeConditionalFragment{},
			},
			want: want{
				data: &inlinefragmentsgen.NodeConditionalFragment{
					Node: &inlinefragmentsgen.NodeConditionalFragment_Node{
						Item:     nil,
						Typename: "",
						ID:       "1",
					},
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := json.Unmarshal([]byte(tt.args.response), tt.args.out); err != nil {
				t.Fatalf("json.Unmarshal() error = %v", err)
			}

			if diff := cmp.Diff(tt.want.data, tt.args.out); diff != "" {
				t.Errorf("diff(-want +got): %s", diff)
			}
		})
	}

	// The generated MarshalJSONTo merges regular fields (__typename) and the inline fragment branches
	// (title of Document, filename of File, id of Node) into one object and sorts the members by key in ascending
	// order. By default json/v2 outputs map members in iteration order, so unless the generated code fixes the
	// order, the output changes between runs even for the same value
	marshaled, err := json.Marshal(&inlinefragmentsgen.Files{
		Files: []*inlinefragmentsgen.Files_Files{
			{
				Document: &inlinefragmentsgen.Files_Files_Document{Title: "B"},
				File:     &inlinefragmentsgen.Files_Files_File{Filename: "b.pdf"},
				Node:     &inlinefragmentsgen.Files_Files_Node{ID: "2"},
				Typename: "Document",
			},
		},
	})
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}
	if diff := cmp.Diff(`{"files":[{"__typename":"Document","filename":"b.pdf","id":"2","title":"B"}]}`, string(marshaled)); diff != "" {
		t.Errorf("marshaled response diff(-want +got): %s", diff)
	}

	// A variable with a default value ($first: Int! = 5) can be omitted even though its type is non-null. When
	// omitted, it is not in variables and the server uses the default value
	omitted, err := json.Marshal(inlinefragmentsgen.ItemsVars{})
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}
	if diff := cmp.Diff(`{}`, string(omitted)); diff != "" {
		t.Errorf("omitted variables diff(-want +got): %s", diff)
	}

	specified, err := json.Marshal(inlinefragmentsgen.ItemsVars{First: graphql.OmittableOf(10)})
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}
	if diff := cmp.Diff(`{"first":10}`, string(specified)); diff != "" {
		t.Errorf("specified variables diff(-want +got): %s", diff)
	}
}

// outputModTimes returns the names and modification times of the files in dir.
func outputModTimes(t *testing.T, dir string) map[string]time.Time {
	t.Helper()

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("failed to read directory: %v", err)
	}

	modTimes := make(map[string]time.Time, len(entries))
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil {
			t.Fatalf("failed to stat %s: %v", entry.Name(), err)
		}
		modTimes[entry.Name()] = info.ModTime()
	}

	return modTimes
}

func compareFiles(t *testing.T, wantFile, generatedFile string) {
	t.Helper()

	// Compare file contents
	want, err := os.ReadFile(wantFile)
	if err != nil {
		t.Errorf("error reading file (expected file): %v", err)
		return
	}

	generated, err := os.ReadFile(generatedFile)
	if err != nil {
		t.Errorf("error reading file (actual file): %v", err)
		return
	}

	if diff := cmp.Diff(string(want), string(generated)); diff != "" {
		t.Errorf("file contents differ:\n%s", diff)
	}
}

type handlerRoundTripper struct {
	handler http.Handler
}

func (rt handlerRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	reqClone := req.Clone(req.Context())
	if req.Body != nil {
		bodyBytes, err := io.ReadAll(req.Body)
		if err != nil {
			return nil, fmt.Errorf("failed to read request body: %w", err)
		}
		_ = req.Body.Close()
		req.Body = io.NopCloser(bytes.NewReader(bodyBytes))
		reqClone.Body = io.NopCloser(bytes.NewReader(bodyBytes))
	}
	recorder := httptest.NewRecorder()
	rt.handler.ServeHTTP(recorder, reqClone)
	resp := recorder.Result()
	return resp, nil
}

func Test_Subscription(t *testing.T) {
	t.Parallel()

	type args struct {
		target int
	}

	type want struct {
		counts []int
	}

	tests := []struct {
		name string
		args args
		want want
	}{
		{
			// The server pushes 1..target in order, and complete ends the stream
			name: "the count subscription receives values in order",
			args: args{
				target: 3,
			},
			want: want{
				counts: []int{1, 2, 3},
			},
		},
		{
			// When target is 1, it receives just one value and ends
			name: "a subscription with only one value",
			args: args{
				target: 1,
			},
			want: want{
				counts: []int{1},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			// The in-memory network of httptest.NewTestServer and synctest's fake clock make this a deterministic
			// subscription test that depends on no real port or real time
			synctest.Test(t, func(t *testing.T) {
				es := schema.NewExecutableSchema(schema.Config{Resolvers: &schema.Resolver{}})
				srv := handler.New(es)
				srv.AddTransport(transport.Websocket{
					KeepAlivePingInterval: 10 * time.Second,
					InitTimeout:           5 * time.Second,
				})

				httpServer := httptest.NewTestServer(t, srv)
				// Client() starts the in-memory server and sets httpServer.URL, so
				// call it before reading the URL
				httpClient := httpServer.Client()

				subClient := client.NewSubscriptionClient(httpServer.URL, client.HTTPOption(clientopt.WithRoundTripper(func(http.RoundTripper) http.RoundTripper {
					return httpClient.Transport
				})))

				ctx := t.Context()

				var got []int
				for res, err := range subClient.Subscribe(ctx, query.CountOp, query.CountVars{Target: tt.args.target}) {
					if err != nil {
						t.Fatalf("subscription error: %v", err)
					}
					got = append(got, res.Count)
				}

				if diff := cmp.Diff(tt.want.counts, got); diff != "" {
					t.Errorf("diff(-want +got): %s", diff)
				}
			})
		})
	}
}
