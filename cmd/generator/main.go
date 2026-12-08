// Command generator runs the upjet code-generation pipeline for the groundcover
// Crossplane provider. It builds the provider configuration (which embeds the Terraform
// provider schema; see config/schema.go) and generates the CRD API types, controllers,
// and example manifests under the module root.
//
// It expects config/schema.json, produced by `make schema`
// (`terraform providers schema -json` against the groundcover provider).
//
// Invoke via `make generate`.
package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"

	"github.com/crossplane/upjet/pkg/pipeline"

	"github.com/groundcover-com/crossplane-provider-groundcover/config"
)

var (
	metricRecorderCall = []byte("metrics.NewMetricRecorder(")
	metricsImport      = []byte("\t\"github.com/crossplane/upjet/pkg/metrics\"\n")
	handlerImport      = []byte("\t\"github.com/crossplane/upjet/pkg/controller/handler\"\n")
)

func main() {
	root, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	pipeline.Run(config.GetProvider(), root)
	if err := preserveEmptyFeaturePermissions(root); err != nil {
		panic(err)
	}
	if err := injectMetricsImport(root); err != nil {
		panic(err)
	}
}

// Upjet generates optional maps by value. Use a pointer on spec.forProvider
// so a policy can distinguish omitted overrides from an explicit empty map.
func preserveEmptyFeaturePermissions(root string) error {
	path := filepath.Join(root, "apis", "rbac", "v1alpha1", "zz_policy_types.go")
	src, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
	if err != nil {
		return err
	}
	for node := range ast.Preorder(file) {
		spec, ok := node.(*ast.TypeSpec)
		if !ok || spec.Name.Name != "PolicyParameters" {
			continue
		}
		fields, ok := spec.Type.(*ast.StructType)
		if !ok {
			break
		}
		for _, field := range fields.Fields.List {
			if len(field.Names) == 1 && field.Names[0].Name == "FeaturePermissions" {
				if _, ok := field.Type.(*ast.MapType); !ok {
					return fmt.Errorf("%s: expected PolicyParameters.FeaturePermissions to be a map", path)
				}
				offset := fset.Position(field.Type.Pos()).Offset
				return os.WriteFile(path, slices.Insert(src, offset, '*'), 0o644)
			}
		}
	}
	return fmt.Errorf("%s: missing PolicyParameters.FeaturePermissions", path)
}

// injectMetricsImport works around an upjet v1.11.0 template issue: generated controllers
// call metrics.NewMetricRecorder but omit the corresponding import.
func injectMetricsImport(root string) error {
	return filepath.WalkDir(filepath.Join(root, "internal", "controller"), func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || filepath.Base(path) != "zz_controller.go" {
			return nil
		}

		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !bytes.Contains(b, metricRecorderCall) || bytes.Contains(b, metricsImport) {
			return nil
		}

		next := bytes.Replace(b, handlerImport, bytes.Join([][]byte{handlerImport, metricsImport}, nil), 1)
		return os.WriteFile(path, next, 0o644)
	})
}
