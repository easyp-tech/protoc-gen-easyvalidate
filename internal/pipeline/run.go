// Package pipeline orchestrates the 6-phase deterministic compilation pipeline
// from pluginpb.CodeGeneratorRequest to pluginpb.CodeGeneratorResponse.
package pipeline

import (
	"fmt"
	"sort"
	"strings"

	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
	pluginpb "google.golang.org/protobuf/types/pluginpb"

	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/celcompiler"
	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen"
	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen/golang"
	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

// Run executes all 6 compilation phases and returns a deterministic CodeGeneratorResponse.
func Run(req *pluginpb.CodeGeneratorRequest) *pluginpb.CodeGeneratorResponse {
	if req == nil {
		return errorResponse(fmt.Errorf("nil CodeGeneratorRequest"))
	}

	// Phase 1: Ingress, option parsing & protogen request prep.
	opts, err := codegen.ParseOptions(req.GetParameter())
	if err != nil {
		return errorResponse(err)
	}
	codegen.PrepareRequestForProtogen(req, opts)

	optParser := codegen.NewOptionsParser()
	plugin, err := (protogen.Options{
		ParamFunc: optParser.Set,
	}).New(req)
	if err != nil {
		return errorResponse(err)
	}

	plugin.SupportedFeatures = uint64(
		pluginpb.CodeGeneratorResponse_FEATURE_PROTO3_OPTIONAL |
			pluginpb.CodeGeneratorResponse_FEATURE_SUPPORTS_EDITIONS,
	)
	plugin.SupportedEditionsMinimum = descriptorpb.Edition_EDITION_PROTO2
	plugin.SupportedEditionsMaximum = descriptorpb.Edition_EDITION_2024

	parsedOpts, err := optParser.Options()
	if err != nil {
		plugin.Error(err)
		return plugin.Response()
	}

	// Collect all descriptors and target descriptors.
	allFDs := make([]protoreflect.FileDescriptor, 0, len(plugin.Files))
	targetFDs := make([]protoreflect.FileDescriptor, 0, len(plugin.Files))
	for _, pf := range plugin.Files {
		allFDs = append(allFDs, pf.Desc)
		if pf.Generate {
			targetFDs = append(targetFDs, pf.Desc)
		}
	}

	// Phase 2 & 3: Multi-dialect extraction, merge, semantic checks, SCC cycle pass, unique codes.
	irFiles, diags := valir.ExtractFiles(targetFDs, valir.ExtractOptions{
		CompatPGV:   parsedOpts.CompatPGV,
		UniqueCodes: parsedOpts.UniqueCodes,
		CodePrefix:  parsedOpts.CodePrefix,
	}, allFDs...)

	// Phase 4: Strict AOT CEL compilation and regex hoisting.
	celComp, err := celcompiler.NewFromDescriptors(allFDs)
	if err != nil {
		plugin.Error(err)
		return plugin.Response()
	}
	for _, f := range irFiles {
		diags = append(diags, celComp.CompileFile(f)...)
	}

	// Aggregate all error diagnostics so callers fix every issue in a single run.
	var errMsgs []string
	for _, d := range diags {
		if d.Severity == valir.SeverityError {
			errMsgs = append(errMsgs, d.Error())
		}
	}
	if len(errMsgs) > 0 {
		sort.Strings(errMsgs)
		plugin.Error(fmt.Errorf("protoc-gen-easyvalidate failed with %d error(s):\n  - %s", len(errMsgs), strings.Join(errMsgs, "\n  - ")))
		return plugin.Response()
	}

	// Phase 5: Language Renderer dispatch.
	renderer, err := selectRenderer(parsedOpts.Lang)
	if err != nil {
		plugin.Error(err)
		return plugin.Response()
	}
	if err := renderer.Render(codegen.RenderContext{
		Plugin:  plugin,
		Options: parsedOpts,
	}, irFiles); err != nil {
		plugin.Error(err)
		return plugin.Response()
	}

	// Phase 6: Deterministic response assembly.
	resp := plugin.Response()
	sort.Slice(resp.File, func(i, j int) bool {
		return resp.File[i].GetName() < resp.File[j].GetName()
	})
	return resp
}

func selectRenderer(lang string) (codegen.Renderer, error) {
	switch lang {
	case "", "go":
		return golang.NewRenderer(), nil
	default:
		return nil, fmt.Errorf("unsupported target language %q", lang)
	}
}

func errorResponse(err error) *pluginpb.CodeGeneratorResponse {
	return &pluginpb.CodeGeneratorResponse{
		Error: proto.String(err.Error()),
	}
}
