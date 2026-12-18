// Package pipeline orchestrates the 6-phase deterministic compilation pipeline
// from pluginpb.CodeGeneratorRequest to pluginpb.CodeGeneratorResponse.
package pipeline

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
	pluginpb "google.golang.org/protobuf/types/pluginpb"

	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/celcompiler"
	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen"
	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

var (
	// ErrNilRequest indicates Run was called with a nil CodeGeneratorRequest.
	ErrNilRequest = errors.New("nil CodeGeneratorRequest")
	// ErrGenerationFailed indicates one or more semantic/CEL validation errors occurred.
	ErrGenerationFailed = errors.New("protoc-gen-easyvalidate failed")
	// ErrUnsupportedLanguage indicates no renderer is registered for the requested lang.
	ErrUnsupportedLanguage = errors.New("unsupported target language")
)

// Run executes all 6 compilation phases and returns a deterministic CodeGeneratorResponse.
func Run(req *pluginpb.CodeGeneratorRequest) *pluginpb.CodeGeneratorResponse {
	if req == nil {
		return errorResponse(ErrNilRequest)
	}

	plugin, parsedOpts, err := initPlugin(req)
	if err != nil {
		if plugin != nil {
			plugin.Error(err)

			return plugin.Response()
		}

		return errorResponse(err)
	}

	irFiles, err := extractAndCompile(plugin, parsedOpts)
	if err != nil {
		plugin.Error(err)

		return plugin.Response()
	}

	filesByPath := make(map[string]protoreflect.FileDescriptor, len(plugin.Files))
	for _, pf := range plugin.Files {
		filesByPath[pf.Desc.Path()] = pf.Desc
	}

	err = renderFiles(parsedOpts.Lang, codegen.RenderContext{
		Plugin:      plugin,
		Options:     parsedOpts,
		FilesByPath: filesByPath,
	}, irFiles)
	if err != nil {
		plugin.Error(err)

		return plugin.Response()
	}

	// Phase 6: Deterministic response assembly.
	resp := plugin.Response()
	sort.Slice(resp.GetFile(), func(i, j int) bool {
		return resp.GetFile()[i].GetName() < resp.GetFile()[j].GetName()
	})

	return resp
}

func initPlugin(req *pluginpb.CodeGeneratorRequest) (*protogen.Plugin, codegen.Options, error) {
	opts, err := codegen.ParseOptions(req.GetParameter())
	if err != nil {
		return nil, codegen.Options{}, fmt.Errorf("parse options: %w", err)
	}
	codegen.PrepareRequestForProtogen(req, opts)

	optParser := codegen.NewOptionsParser()
	plugin, err := (protogen.Options{
		ParamFunc: optParser.Set,
	}).New(req)
	if err != nil {
		return nil, codegen.Options{}, fmt.Errorf("init protogen plugin: %w", err)
	}

	plugin.SupportedFeatures = uint64(
		pluginpb.CodeGeneratorResponse_FEATURE_PROTO3_OPTIONAL |
			pluginpb.CodeGeneratorResponse_FEATURE_SUPPORTS_EDITIONS,
	)
	plugin.SupportedEditionsMinimum = descriptorpb.Edition_EDITION_PROTO2
	plugin.SupportedEditionsMaximum = descriptorpb.Edition_EDITION_2024

	parsedOpts, err := optParser.Options()
	if err != nil {
		return plugin, codegen.Options{}, fmt.Errorf("finalize options: %w", err)
	}

	return plugin, parsedOpts, nil
}

func extractAndCompile(plugin *protogen.Plugin, parsedOpts codegen.Options) ([]*valir.File, error) {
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
		return nil, fmt.Errorf("init cel compiler: %w", err)
	}
	for _, fileIR := range irFiles {
		diags = append(diags, celComp.CompileFile(fileIR)...)
	}

	err = formatDiagnosticErrors(diags)
	if err != nil {
		return nil, err
	}

	return irFiles, nil
}

func formatDiagnosticErrors(diags []valir.Diagnostic) error {
	var errMsgs []string
	for _, diag := range diags {
		if diag.Severity == valir.SeverityError {
			errMsgs = append(errMsgs, diag.Error())
		}
	}
	if len(errMsgs) == 0 {
		return nil
	}
	sort.Strings(errMsgs)

	return fmt.Errorf("%w with %d error(s):\n  - %s", ErrGenerationFailed, len(errMsgs), strings.Join(errMsgs, "\n  - "))
}

func renderFiles(lang string, ctx codegen.RenderContext, files []*valir.File) error {
	factory, ok := lookupRenderer(lang)
	if !ok {
		return fmt.Errorf("%w %q", ErrUnsupportedLanguage, lang)
	}
	renderer := factory()
	err := renderer.Render(ctx, files)
	if err != nil {
		return fmt.Errorf("render %s validators: %w", renderer.Language(), err)
	}

	return nil
}

func errorResponse(err error) *pluginpb.CodeGeneratorResponse {
	return &pluginpb.CodeGeneratorResponse{
		Error: new(err.Error()),
	}
}
