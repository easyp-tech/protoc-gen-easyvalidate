package codegen

import (
	"path"
	"strings"

	"google.golang.org/protobuf/types/descriptorpb"
	pluginpb "google.golang.org/protobuf/types/pluginpb"
)

// PrepareRequestForProtogen synthesizes a fallback go_package for non-Go targets
// and for non-generated dependency files (such as minimal annotation protos) that
// omit option go_package, so protogen never rejects valid schemas.
func PrepareRequestForProtogen(req *pluginpb.CodeGeneratorRequest, opts Options) {
	if req == nil {
		return
	}
	targets := make(map[string]bool, len(req.GetFileToGenerate()))
	for _, f := range req.GetFileToGenerate() {
		targets[f] = true
	}
	for _, file := range req.GetProtoFile() {
		if file.GetOptions().GetGoPackage() != "" {
			continue
		}
		if opts.Lang == "go" && targets[file.GetName()] {
			continue
		}
		if file.GetOptions() == nil {
			file.Options = &descriptorpb.FileOptions{}
		}
		pkg := strings.ReplaceAll(file.GetPackage(), ".", "/")
		if pkg == "" {
			pkg = strings.TrimSuffix(path.Base(file.GetName()), ".proto")
		}
		file.Options.GoPackage = new("protoc-gen-easyvalidate.local/" + opts.Lang + "/" + pkg + ";valgen")
	}
}
