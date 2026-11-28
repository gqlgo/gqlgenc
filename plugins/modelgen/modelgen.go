package modelgen

import (
	"fmt"
	"maps"

	gqlgenconfig "github.com/99designs/gqlgen/codegen/config"
	"github.com/99designs/gqlgen/plugin/modelgen"

	"github.com/Yamashou/gqlgenc/v3/queryparser"

	"github.com/vektah/gqlparser/v2/ast"
)

// Generate は、Input 型と Enum 型の model のファイルを生成し、生成した型を gqlgenCfg.Models へ
// 束縛する。onlyUsed と operationQueryDocuments の意味は New と同じ。
//
// gqlgen の modelgen は、スキーマのすべてのオブジェクト型・interface・union についても model を
// 組み立て、MutateHook で捨てる前に束縛の表へ足す。組み立てはオブジェクト型ごとに束縛先の
// パッケージの定義の索引を作り直すため、大きなスキーマでは modelgen の時間の大半を占める。gqlgenc が
// 生成するのは Input 型と Enum 型だけなので、modelgen には Input 型・Enum 型・scalar だけを持つ
// スキーマを渡す (Input 型のフィールドが参照できるのは、この 3 つだけである)。
func Generate(gqlgenCfg *gqlgenconfig.Config, onlyUsed bool, operationQueryDocuments []*ast.QueryDocument) error {
	schema := gqlgenCfg.Schema
	plugin := New(schema, onlyUsed, operationQueryDocuments)

	gqlgenCfg.Schema = schemaForModels(schema)
	defer func() {
		gqlgenCfg.Schema = schema
	}()

	if err := plugin.MutateConfig(gqlgenCfg); err != nil {
		return fmt.Errorf("%s failed: %w", plugin.Name(), err)
	}

	return nil
}

// schemaForModels は、schema の型を Input 型・Enum 型・scalar に絞った写しを返す。schema は変えない。
func schemaForModels(schema *ast.Schema) *ast.Schema {
	filtered := *schema
	filtered.Types = maps.Collect(func(yield func(string, *ast.Definition) bool) {
		for name, def := range schema.Types {
			switch def.Kind {
			case ast.InputObject, ast.Enum, ast.Scalar:
				if !yield(name, def) {
					return
				}
			case ast.Object, ast.Interface, ast.Union:
			}
		}
	})

	return &filtered
}

// New は、Input 型と Enum 型だけを生成する gqlgen の modelgen を返す。onlyUsed が true なら、
// operationQueryDocuments のクエリが使っている型に絞る。
func New(schema *ast.Schema, onlyUsed bool, operationQueryDocuments []*ast.QueryDocument) *modelgen.Plugin {
	// generate.model.onlyUsed: false のときは使用フィルタを無効化し、スキーマの
	// 全 Input / Enum 型を生成する (usedTypes が nil = フィルタなし)。
	var usedTypes map[string]bool
	if onlyUsed {
		usedTypes = queryparser.TypesFromQueryDocuments(schema, operationQueryDocuments)
	}

	return &modelgen.Plugin{
		MutateHook: mutateHook(schema, usedTypes),
		FieldHook:  modelgen.DefaultFieldMutateHook,
	}
}

// mutateHook は、Input 型と Enum 型だけを生成するよう ModelBuild をフィルタする。
// usedTypes が非 nil の場合はクエリで使われている型にさらに絞る。
// レスポンスの形は querygen の専用型が表現するため、スキーマの Object / Interface / Union の
// モデルはクライアントから参照されない。クライアントが参照するスキーマ由来の型は Input と Enum だけ。
func mutateHook(schema *ast.Schema, usedTypes map[string]bool) func(b *modelgen.ModelBuild) *modelgen.ModelBuild {
	used := func(name string) bool {
		return usedTypes == nil || usedTypes[name]
	}

	return func(build *modelgen.ModelBuild) *modelgen.ModelBuild {
		// Input
		inputObjects := make([]*modelgen.Object, 0, len(build.Models))
		for _, model := range build.Models {
			typeDef := schema.Types[model.Name]
			if typeDef != nil && typeDef.Kind == ast.InputObject && used(model.Name) {
				inputObjects = append(inputObjects, model)
			}
		}
		build.Models = inputObjects

		// enum
		enums := make([]*modelgen.Enum, 0, len(build.Enums))
		for _, enum := range build.Enums {
			if used(enum.Name) {
				enums = append(enums, enum)
			}
		}
		build.Enums = enums

		// Interface / Union
		// Interface と Union のモデルは build.Models ではなく build.Interfaces に入るため、
		// ここで nil にして生成対象から外す。
		build.Interfaces = nil

		return build
	}
}
