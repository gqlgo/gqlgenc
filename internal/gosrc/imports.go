package gosrc

import (
	"fmt"
	"go/types"
	"slices"
	"strconv"
	"strings"
)

// Imports collects the packages imported by one generated Go file.
type Imports struct {
	// destPkgPath is the import path of the generated file's package. This package is not imported.
	destPkgPath string
	// specs are the imports in the order they were added.
	specs []*importSpec
	// byPath and byAlias index specs by import path and local alias.
	byPath  map[string]*importSpec
	byAlias map[string]*importSpec
	// used records aliases referenced via Qualifier or MarkUsed.
	used map[string]bool
	// typeStrings caches TypeString results on this Imports instance.
	typeStrings map[types.Type]string
}

// importSpec is one import.
type importSpec struct {
	// path is the import path.
	path string
	// name is the package name.
	name string
	// alias is the name that refers to this package inside the generated file. It is usually the same as name,
	// and becomes name with a number appended when it collides with another import.
	alias string
}

// NewImports creates the Imports of a file generated into the package with import path destPkgPath.
func NewImports(destPkgPath string) *Imports {
	return &Imports{
		destPkgPath: destPkgPath,
		specs:       nil,
		byPath:      map[string]*importSpec{},
		byAlias:     map[string]*importSpec{},
		used:        map[string]bool{},
		typeStrings: map[types.Type]string{},
	}
}

// MarkUsed marks the import with local name alias as referenced by the generated body.
func (s *Imports) MarkUsed(alias string) {
	if alias != "" {
		s.used[alias] = true
	}
}

// Reserve adds the package path as an import referred to by the package name name. Use it for packages whose
// name the generated code writes directly, and call it before Qualifier.
//
// The package of the generated file itself is not added. It returns an error when the same package already exists
// under a different name, or a different package already exists under the same name.
func (s *Imports) Reserve(path, name string) error {
	if path == s.destPkgPath {
		return nil
	}

	if existing := s.findByPath(path); existing != nil {
		if existing.alias == name {
			return nil
		}

		return fmt.Errorf("import %q is already imported as %s", path, existing.alias)
	}
	if existing := s.findByAlias(name); existing != nil {
		return fmt.Errorf("import name %s of %q is already used by %q", name, path, existing.path)
	}

	spec := &importSpec{path: path, name: name, alias: name}
	s.specs = append(s.specs, spec)
	s.byPath[path] = spec
	s.byAlias[name] = spec

	return nil
}

// Qualifier returns the name to prefix when referring to names in package pkg, adding the import if it is not
// imported yet. When the package name collides with another import, it uses a numbered alias (such as domain1).
// It returns an empty string for the package of the generated file itself. It can be used as the qualifier of
// types.TypeString.
func (s *Imports) Qualifier(pkg *types.Package) string {
	path := trimVendor(pkg.Path())
	if path == "" || path == s.destPkgPath {
		return ""
	}

	if existing := s.findByPath(path); existing != nil {
		s.used[existing.alias] = true
		return existing.alias
	}

	alias := pkg.Name()
	for i := 1; s.findByAlias(alias) != nil; i++ {
		alias = pkg.Name() + strconv.Itoa(i)
	}
	spec := &importSpec{path: path, name: pkg.Name(), alias: alias}
	s.specs = append(s.specs, spec)
	s.byPath[path] = spec
	s.byAlias[alias] = spec
	s.used[alias] = true

	return alias
}

// TypeString returns how type t is written in the generated file. It adds the type's package to the imports and
// qualifies it with that import's name. go/types writes the empty interface as interface{}, so it is normalized to
// any (non-empty interfaces take the form interface{M()} and are not affected by the replacement).
func (s *Imports) TypeString(t types.Type) string {
	if cached, ok := s.typeStrings[t]; ok {
		return cached
	}

	str, ok := s.fastTypeString(t)
	if !ok {
		str = strings.ReplaceAll(types.TypeString(t, s.Qualifier), "interface{}", "any")
	}
	s.typeStrings[t] = str

	return str
}

// fastTypeString formats common uninstantiated types (basic, pointer, slice, named) without allocating a
// bytes.Buffer inside go/types.TypeString. It returns ok=false for composite or instantiated types.
func (s *Imports) fastTypeString(t types.Type) (string, bool) {
	switch typ := t.(type) {
	case *types.Basic:
		return typ.Name(), true
	case *types.Pointer:
		if elem, ok := s.typeStrings[typ.Elem()]; ok {
			return "*" + elem, true
		}
		elem, ok := s.fastTypeString(typ.Elem())
		if !ok {
			return "", false
		}
		s.typeStrings[typ.Elem()] = elem
		return "*" + elem, true
	case *types.Slice:
		if elem, ok := s.typeStrings[typ.Elem()]; ok {
			return "[]" + elem, true
		}
		elem, ok := s.fastTypeString(typ.Elem())
		if !ok {
			return "", false
		}
		s.typeStrings[typ.Elem()] = elem
		return "[]" + elem, true
	case *types.Named:
		if typ.TypeArgs().Len() > 0 || typ.Obj() == nil {
			return "", false
		}
		pkg := typ.Obj().Pkg()
		if pkg == nil {
			return typ.Obj().Name(), true
		}
		qual := s.Qualifier(pkg)
		if qual == "" {
			return typ.Obj().Name(), true
		}
		return qual + "." + typ.Obj().Name(), true
	default:
		return "", false
	}
}

// lines returns the lines written inside the import declaration. Imports whose names are not in used are not
// written. If used is nil, all imports are written. Each import spec is prefixed with indent.
//
// Like goimports, it separates standard packages (whose first import path element has no dot) from the others with
// a blank line, and sorts each group by import path.
func (s *Imports) lines(used map[string]bool, indent string) string {
	var std, others []*importSpec
	for _, spec := range s.specs {
		if used != nil && !used[spec.alias] {
			continue
		}

		if first, _, _ := strings.Cut(spec.path, "/"); strings.Contains(first, ".") {
			others = append(others, spec)
		} else {
			std = append(std, spec)
		}
	}

	var lines strings.Builder
	for i, group := range [][]*importSpec{std, others} {
		if len(group) == 0 {
			continue
		}
		if i > 0 && len(std) > 0 {
			lines.WriteString("\n")
		}

		slices.SortFunc(group, func(a, b *importSpec) int {
			return strings.Compare(a.path, b.path)
		})
		for _, spec := range group {
			lines.WriteString(indent)
			// Omit the name when the package is referred to by its package name and the import path ends with it.
			if spec.alias != spec.name || !strings.HasSuffix(spec.path, spec.alias) {
				lines.WriteString(spec.alias + " ")
			}
			lines.WriteString(strconv.Quote(spec.path) + "\n")
		}
	}

	return lines.String()
}

func (s *Imports) findByPath(path string) *importSpec {
	return s.byPath[path]
}

func (s *Imports) findByAlias(alias string) *importSpec {
	return s.byAlias[alias]
}

// trimVendor removes everything up to /vendor/ from the path of a package under a vendor directory.
func trimVendor(path string) string {
	if _, after, found := strings.CutLast(path, "/vendor/"); found {
		return after
	}

	return path
}
