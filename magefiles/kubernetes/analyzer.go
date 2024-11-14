package kubernetes

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/samber/lo"
)

var targetMethods = []string{
	"CoreV1",   // for kubernetes.Interface and clients
	"Informer", // for, well, informers
}

type simplePosition struct {
	fileName string
	line     int
}

type finding struct {
	position string
	target   string
}

type verbFeatureFlag struct {
	Name  string
	Value string
}

func (v verbFeatureFlag) valid() bool {
	return v.Name != "" && v.Value != ""
}

func (v verbFeatureFlag) String() string {
	return fmt.Sprintf("%s=%s", v.Name, v.Value)
}

type verb struct {
	Verb         string
	FeatureFlags []verbFeatureFlag
}

func (p verb) String() string {
	if !lo.EveryBy(p.FeatureFlags, func(ff verbFeatureFlag) bool {
		return ff.valid()
	}) || len(p.FeatureFlags) == 0 {
		return p.Verb
	}

	featureFlagsStrings := lo.Map(p.FeatureFlags, func(ff verbFeatureFlag, _ int) string {
		return ff.String()
	})
	sort.Strings(featureFlagsStrings)

	return fmt.Sprintf("%s (`%s`)", p.Verb, strings.Join(featureFlagsStrings, ", "))
}

type permissionsGroup map[string][]verb

func parseDirRecursive(dir string, fset *token.FileSet) ([]*ast.File, error) {
	files := []*ast.File{}

	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("walking dir: %w", err)
		}

		if d.IsDir() || !filterFiles(d) {
			return nil
		}

		f, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if err != nil {
			return fmt.Errorf("parsing file: %w", err)
		}

		files = append(files, f)
		return nil
	})

	return files, err
}

func parsePermissions() (permissionsGroup, error) {
	fset := token.NewFileSet()
	files, err := parseDirRecursive("executors/kubernetes", fset)
	if err != nil {
		return nil, err
	}

	positions := map[simplePosition]finding{}
	permissions := permissionsGroup{}

	for _, f := range files {
		ast.Inspect(f, func(node ast.Node) bool {
			return inspectNode(fset, positions, node)
		})
		processPermissions(fset, f.Comments, positions, permissions)
	}

	var errs []string
	for _, finding := range positions {
		errs = append(errs, fmt.Sprintf("at %s on %q", finding.position, finding.target))
	}

	if len(errs) == 0 {
		return permissions, nil
	}

	return nil, fmt.Errorf(`missing kubeAPI annotations/comments:

%s

Annotations must be written as comments directly above the flagged calls and in the format of '// kubeAPI: <Resource>, <Verb>, <FF=VALUE>(optional)'`, strings.Join(errs, "\n"))
}

func filterFiles(fileInfo fs.DirEntry) bool {
	return true &&
		// filter out test files
		!strings.HasSuffix(fileInfo.Name(), "_test.go") &&
		// filter out mocks
		!strings.HasPrefix(fileInfo.Name(), "mock_")
}

func inspectNode(fset *token.FileSet, positions map[simplePosition]finding, node ast.Node) bool {
	expr, ok := node.(*ast.CallExpr)
	if !ok {
		return true
	}

	sel, ok := expr.Fun.(*ast.SelectorExpr)
	if !ok {
		return true
	}

	if !slices.Contains(targetMethods, sel.Sel.Name) {
		return true
	}

	callPosition := fset.Position(node.Pos())
	sp := simplePosition{
		fileName: callPosition.Filename,
		line:     callPosition.Line - 1,
	}
	positions[sp] = finding{
		position: fset.Position(node.Pos()).String(),
		target:   types.ExprString(sel) + "()",
	}

	return true
}

func processPermissions(fset *token.FileSet, comments []*ast.CommentGroup, positions map[simplePosition]finding, permissions permissionsGroup) {
	for _, commentGroup := range comments {
		for _, comment := range commentGroup.List {
			position := fset.Position(comment.Pos())
			sp := simplePosition{
				fileName: position.Filename,
				line:     position.Line,
			}
			if _, ok := positions[sp]; !ok {
				continue
			}
			if !strings.HasPrefix(comment.Text, "// kubeAPI:") && !strings.HasPrefix(comment.Text, "//kubeAPI:") {
				continue
			}

			groupPermissions(comment, permissions)

			// TODO: make these checks more robust based on the called methods instead of the comment
			delete(positions, sp)
		}
	}
}

func groupPermissions(comment *ast.Comment, permissions permissionsGroup) {
	resource, verbs, featureFlags := parseComment(comment)
	if resource == "ignore" {
		return
	}

	if _, ok := permissions[resource]; !ok {
		permissions[resource] = []verb{}
	}

	// Iterate through all verbs. If a verb is already in
	// the resource list, append the feature flags to the existing
	// list. Otherwise add a new entry.
	for _, v := range verbs {
		_, verbIndex, _ := lo.FindIndexOf(permissions[resource], func(p verb) bool {
			return p.Verb == v
		})

		if verbIndex != -1 {
			permissions[resource][verbIndex].FeatureFlags = append(permissions[resource][verbIndex].FeatureFlags, featureFlags...)
		} else {
			permissions[resource] = append(permissions[resource], verb{
				Verb:         v,
				FeatureFlags: featureFlags,
			})
		}
	}
}

func parseComment(comment *ast.Comment) (string, []string, []verbFeatureFlag) {
	components := lo.Map(strings.Split(comment.Text, ","), func(c string, _ int) string {
		return strings.TrimSpace(c)
	})

	i := strings.Index(comment.Text, "kubeAPI:") + len("kubeAPI:")
	resource := strings.TrimSpace(components[0][i:])
	var verbs []string
	var ffs []string
	for _, c := range components[1:] {
		if strings.Contains(c, "=") {
			ffs = append(ffs, c)
			continue
		}

		verbs = append(verbs, c)
	}

	featureFlags := lo.Map(ffs, func(ff string, _ int) verbFeatureFlag {
		split := strings.Split(ff, "=")
		return verbFeatureFlag{
			Name:  strings.TrimSpace(split[0]),
			Value: strings.TrimSpace(split[1]),
		}
	})

	return resource, verbs, featureFlags
}
