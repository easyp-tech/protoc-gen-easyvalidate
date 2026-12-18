package main

import (
	"fmt"
	"io"
	"os"

	"google.golang.org/protobuf/proto"
	pluginpb "google.golang.org/protobuf/types/pluginpb"

	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/pipeline"
)

var version = "dev"

func main() {
	if len(os.Args) > 1 && (os.Args[1] == "--version" || os.Args[1] == "-v") {
		_, _ = fmt.Fprintln(os.Stdout, "protoc-gen-easyvalidate", version)

		return
	}

	reqBytes, err := io.ReadAll(os.Stdin)
	if err != nil {
		writeResponse(&pluginpb.CodeGeneratorResponse{
			Error: new(fmt.Sprintf("read CodeGeneratorRequest: %v", err)),
		})

		return
	}

	var req pluginpb.CodeGeneratorRequest
	err = proto.Unmarshal(reqBytes, &req)
	if err != nil {
		writeResponse(&pluginpb.CodeGeneratorResponse{
			Error: new(fmt.Sprintf("unmarshal CodeGeneratorRequest: %v", err)),
		})

		return
	}

	resp := pipeline.Run(&req)
	writeResponse(resp)
}

func writeResponse(resp *pluginpb.CodeGeneratorResponse) {
	out, err := (proto.MarshalOptions{Deterministic: true}).Marshal(resp)
	if err != nil {
		fmt.Fprintf(os.Stderr, "marshal CodeGeneratorResponse: %v\n", err)
		os.Exit(1)
	}
	_, err = os.Stdout.Write(out)
	if err != nil {
		fmt.Fprintf(os.Stderr, "write CodeGeneratorResponse: %v\n", err)
		os.Exit(1)
	}
}
