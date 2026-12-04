package gosrc

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/99designs/gqlgen/codegen/templates"
)

func TestToGo(t *testing.T) {
	t.Parallel()

	type args struct {
		name string
	}

	type want struct {
		goName string
	}

	tests := []struct {
		name string
		args args
		want want
	}{
		// Splitting into words
		{name: "upper snake case capitalizes only the first letter of each word", args: args{name: "TO_CAMEL"}, want: want{goName: "ToCamel"}},
		{name: "lower snake case capitalizes the first letter of each word", args: args{name: "to_camel"}, want: want{goName: "ToCamel"}},
		{name: "camel case capitalizes the first letter", args: args{name: "toCamel"}, want: want{goName: "ToCamel"}},
		{name: "Pascal case stays as is", args: args{name: "ToCamel"}, want: want{goName: "ToCamel"}},
		{name: "a hyphen is treated as a separator", args: args{name: "to-camel"}, want: want{goName: "ToCamel"}},
		{name: "a leading hyphen is dropped", args: args{name: "-to-camel"}, want: want{goName: "ToCamel"}},
		{name: "a leading underscore is dropped", args: args{name: "_to-camel"}, want: want{goName: "ToCamel"}},
		{name: "a space is treated as a separator", args: args{name: "to camel"}, want: want{goName: "ToCamel"}},
		{name: "consecutive separators are treated as one separator", args: args{name: "to__camel"}, want: want{goName: "ToCamel"}},
		{name: "a one-letter name is capitalized", args: args{name: "a"}, want: want{goName: "A"}},
		{name: "a one-letter uppercase name stays as is", args: args{name: "A"}, want: want{goName: "A"}},
		{name: "a word starting with uppercase letters is not split in the middle", args: args{name: "ITicket"}, want: want{goName: "ITicket"}},
		{name: "splits at a change from lowercase to uppercase", args: args{name: "fooTicket"}, want: want{goName: "FooTicket"}},
		{name: "snake case with several words", args: args{name: "USER_IDENTITY"}, want: want{goName: "UserIdentity"}},
		{name: "camel case with several words", args: args{name: "userIdentity"}, want: want{goName: "UserIdentity"}},

		// Initialisms
		{name: "a lowercase initialism is uppercased", args: args{name: "id"}, want: want{goName: "ID"}},
		{name: "an uppercase initialism stays as is", args: args{name: "ID"}, want: want{goName: "ID"}},
		{name: "an initialism in the middle is uppercased", args: args{name: "user_id"}, want: want{goName: "UserID"}},
		{name: "a name ending with an initialism stays as is", args: args{name: "FooID"}, want: want{goName: "FooID"}},
		{name: "a name starting with an initialism is split after the initialism", args: args{name: "IDFoo"}, want: want{goName: "IDFoo"}},
		{name: "a name ending with a long initialism stays as is", args: args{name: "FooASCII"}, want: want{goName: "FooASCII"}},
		{name: "a name starting with a long initialism stays as is", args: args{name: "ASCIIFoo"}, want: want{goName: "ASCIIFoo"}},
		{name: "a name ending with an initialism containing a digit stays as is", args: args{name: "FooUTF8"}, want: want{goName: "FooUTF8"}},
		{name: "a name starting with an initialism containing a digit stays as is", args: args{name: "UTF8Foo"}, want: want{goName: "UTF8Foo"}},
		{name: "a name with a word after an initialism stays as is", args: args{name: "JSONEncoding"}, want: want{goName: "JSONEncoding"}},
		{name: "the plural of an initialism is treated as one word", args: args{name: "RelatedURLs"}, want: want{goName: "RelatedURLs"}},
		{name: "the plural of ID is treated as one word", args: args{name: "ImageIDs"}, want: want{goName: "ImageIDs"}},
		{name: "the spelling of an initialism mixed with lowercase is not an initialism", args: args{name: "RelatedUrls"}, want: want{goName: "RelatedUrls"}},
		{name: "camel case ending with Id becomes an initialism", args: args{name: "GetUserId"}, want: want{goName: "GetUserID"}},

		// Words starting with ID or IP are not split as initialisms
		{name: "an uppercase word starting with ID is not split", args: args{name: "IDLE"}, want: want{goName: "Idle"}},
		{name: "a word starting with Id is not split", args: args{name: "Idle"}, want: want{goName: "Idle"}},
		{name: "a lowercase word starting with id is not split", args: args{name: "idle"}, want: want{goName: "Idle"}},
		{name: "a long uppercase word starting with ID is not split", args: args{name: "IDENTITIES"}, want: want{goName: "Identities"}},
		{name: "an uppercase word starting with IP is not split", args: args{name: "IPHONE"}, want: want{goName: "Iphone"}},
		{name: "a word with one lowercase letter followed by uppercase letters", args: args{name: "iPHONE"}, want: want{goName: "IPhone"}},

		// Boundaries
		{name: "a name that is only an underscore is returned as is", args: args{name: "_"}, want: want{goName: "_"}},
		{name: "an empty string returns an empty string", args: args{name: ""}, want: want{goName: ""}},
		// Dropping the separators leaves no words, giving an empty string that is not a Go identifier
		// Checks: whether a name made only of separators becomes a name that is not a Go identifier
		// Reachable: yes (from the user's queries). gqlparser rejects schema names starting with "__", but not
		// aliases (`__: user { id }`) or operation names (`query __`). gqlgenc produces a query_gen.go with an
		// empty field name and operation type name, and stops with "generated file is not valid Go"
		{name: "[suspected bug] a name made only of separators returns an empty string", args: args{name: "__"}, want: want{goName: ""}},
		// Dropping the leading "_" makes the name start with a digit, which is not a Go identifier
		// Checks: whether a name with digits after "_" becomes a name starting with a digit
		// Reachable: yes (from the user's schema and queries). `_2: String` is a valid GraphQL name, and gqlgenc
		// produces a query_gen.go with a field `2 *string`, then stops with "generated file is not valid Go".
		// gqlgen's templates.ToGo returns the same name
		{name: "[suspected bug] a name with digits after the leading underscore returns a name starting with a digit", args: args{name: "_2"}, want: want{goName: "2"}},
		{name: "two leading underscores are dropped", args: args{name: "__typename"}, want: want{goName: "Typename"}},
		{name: "drops the leading underscore and makes an initialism", args: args{name: "_id"}, want: want{goName: "ID"}},
		{name: "a separator between digits is kept", args: args{name: "v1_2"}, want: want{goName: "V1_2"}},
		{name: "a separator between a digit and a letter is dropped", args: args{name: "v1_beta"}, want: want{goName: "V1Beta"}},
		{name: "a name with non-ASCII letters", args: args{name: "café_id"}, want: want{goName: "CaféID"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := ToGo(tt.args.name)

			if diff := cmp.Diff(tt.want.goName, got); diff != "" {
				t.Errorf("goName diff(-want +got): %s", diff)
			}

			// Models are generated by gqlgen's modelgen, so the name must be the same as gqlgen's
			if diff := cmp.Diff(templates.ToGo(tt.args.name), got); diff != "" {
				t.Errorf("diff with gqlgen's templates.ToGo (-want +got): %s", diff)
			}
		})
	}
}
