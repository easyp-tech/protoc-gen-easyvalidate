package valir

import (
	"fmt"
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/easyp-tech/protoc-gen-easyvalidate/valir/bufvalidate"
	"github.com/easyp-tech/protoc-gen-easyvalidate/valir/pgv"
	"github.com/easyp-tech/protoc-gen-easyvalidate/valir/valv1"
)

const (
	rulePrefixFloat  = "float"
	rulePrefixDouble = "double"
)

// ExtractFiles extracts, merges, and semantically analyzes validation rules from
// all three supported dialects (val.v1, buf.validate, and optional legacy PGV)
// across the provided FileDescriptors.
//
// All descriptors in allFiles (including imports) are scanned to discover
// user-defined buf.validate PredefinedRules extensions; targetFiles selects which
// files are materialized into returned *File units. If targetFiles is nil, all
// files in allFiles are materialized.
func ExtractFiles(
	targetFiles []protoreflect.FileDescriptor,
	opts ExtractOptions,
	allFiles ...protoreflect.FileDescriptor,
) ([]*File, []Diagnostic) {
	if len(allFiles) == 0 {
		allFiles = targetFiles
	}
	extResolver := buildExtensionResolver(allFiles, opts.CompatPGV)

	var diags []Diagnostic
	out := make([]*File, 0, len(targetFiles))
	msgByFullName := make(map[string]*Message)

	for _, fd := range targetFiles {
		fileIR, fDiags := extractFile(fd, opts, extResolver, msgByFullName)
		diags = append(diags, fDiags...)
		out = append(out, fileIR)
	}

	analyzeDiags := analyzeFiles(out, msgByFullName, opts)
	diags = append(diags, analyzeDiags...)

	return out, diags
}

func buildExtensionResolver(files []protoreflect.FileDescriptor, compatPGV bool) *protoregistry.Types {
	types := new(protoregistry.Types)
	for _, xt := range []protoreflect.ExtensionType{
		valv1.E_File,
		valv1.E_Message,
		valv1.E_Field,
		valv1.E_Oneof,
		bufvalidate.E_Message,
		bufvalidate.E_Oneof,
		bufvalidate.E_Field,
		bufvalidate.E_Predefined,
	} {
		_ = types.RegisterExtension(xt)
	}
	if compatPGV {
		for _, xt := range []protoreflect.ExtensionType{
			pgv.E_Disabled,
			pgv.E_Ignored,
			pgv.E_Required,
			pgv.E_Rules,
		} {
			_ = types.RegisterExtension(xt)
		}
	}

	// Register dynamic extensions targeting buf.validate.*Rules (for PredefinedRules).
	seen := make(map[protoreflect.FullName]struct{})
	for _, fd := range files {
		registerFileExts(types, seen, fd)
	}

	return types
}

func registerFileExts(types *protoregistry.Types, seen map[protoreflect.FullName]struct{}, fd protoreflect.FileDescriptor) {
	if _, ok := seen[protoreflect.FullName(fd.Path())]; ok {
		return
	}
	seen[protoreflect.FullName(fd.Path())] = struct{}{}
	exts := fd.Extensions()
	for idx := range exts.Len() {
		ed := exts.Get(idx)
		if isBufValidateRulesTarget(ed.ContainingMessage().FullName()) {
			_ = types.RegisterExtension(dynamicpb.NewExtensionType(ed))
		}
	}
	msgs := fd.Messages()
	for idx := range msgs.Len() {
		registerMsgExts(types, msgs.Get(idx))
	}
	imps := fd.Imports()
	for idx := range imps.Len() {
		registerFileExts(types, seen, imps.Get(idx).FileDescriptor)
	}
}

func registerMsgExts(types *protoregistry.Types, md protoreflect.MessageDescriptor) {
	exts := md.Extensions()
	for idx := range exts.Len() {
		ed := exts.Get(idx)
		if isBufValidateRulesTarget(ed.ContainingMessage().FullName()) {
			_ = types.RegisterExtension(dynamicpb.NewExtensionType(ed))
		}
	}
	nested := md.Messages()
	for idx := range nested.Len() {
		registerMsgExts(types, nested.Get(idx))
	}
}

func isBufValidateRulesTarget(fullName protoreflect.FullName) bool {
	return strings.HasPrefix(string(fullName), "buf.validate.") && len(fullName) > len("buf.validate.")
}

// decodeOptions re-unmarshals a descriptor's options message using our local
// extension resolver so extensions remain readable even when the upstream compiler
// (e.g. easyp with ResolveExtensions=false) left them in raw unknown fields.
func decodeOptions[T proto.Message](raw proto.Message, dst T, resolver *protoregistry.Types) (T, error) {
	if raw == nil || !raw.ProtoReflect().IsValid() {
		return dst, nil
	}
	wire, err := proto.Marshal(raw)
	if err != nil {
		return dst, fmt.Errorf("marshal options: %w", err)
	}
	if len(wire) == 0 {
		return dst, nil
	}
	err = (proto.UnmarshalOptions{Resolver: resolver, AllowPartial: true}).Unmarshal(wire, dst)
	if err != nil {
		return dst, fmt.Errorf("unmarshal options: %w", err)
	}

	return dst, nil
}

func extractFile(
	fd protoreflect.FileDescriptor,
	opts ExtractOptions,
	resolver *protoregistry.Types,
	msgByFullName map[string]*Message,
) (*File, []Diagnostic) {
	var diags []Diagnostic

	fileIR := &File{
		Path:       fd.Path(),
		Package:    string(fd.Package()),
		Syntax:     fd.Syntax(),
		CodePrefix: opts.CodePrefix,
		Descriptor: fd,
	}

	fopts, err := decodeOptions(fd.Options(), &descriptorpb.FileOptions{}, resolver)
	if err != nil {
		diags = append(diags, Diagnostic{Severity: SeverityError, File: fd.Path(), Detail: err.Error()})
	} else if proto.HasExtension(fopts, valv1.E_File) {
		if vr, ok := proto.GetExtension(fopts, valv1.E_File).(*valv1.FileRules); ok && vr != nil {
			if vr.CodePrefix != nil && vr.GetCodePrefix() != "" {
				fileIR.CodePrefix = vr.GetCodePrefix()
			}
			fileIR.DefaultContexts = append([]string(nil), vr.GetDefaultContexts()...)
		}
	}

	msgs := fd.Messages()
	for idx := range msgs.Len() {
		md := msgs.Get(idx)
		if md.IsMapEntry() {
			continue
		}
		msgIR, mDiags := extractMessage(fileIR, nil, md, opts, resolver, msgByFullName)
		diags = append(diags, mDiags...)
		fileIR.Messages = append(fileIR.Messages, msgIR)
	}

	return fileIR, diags
}

func extractMessage(
	fileIR *File,
	parent *Message,
	md protoreflect.MessageDescriptor,
	opts ExtractOptions,
	resolver *protoregistry.Types,
	msgByFullName map[string]*Message,
) (*Message, []Diagnostic) {
	var diags []Diagnostic

	name := string(md.Name())
	if parent != nil {
		name = parent.Name + "_" + name
	}

	msgIR := &Message{
		Name:            name,
		FullName:        string(md.FullName()),
		ProtoName:       string(md.Name()),
		Parent:          parent,
		DefaultContexts: append([]string(nil), fileIR.DefaultContexts...),
		Descriptor:      md,
	}
	msgByFullName[msgIR.FullName] = msgIR

	diags = append(diags, extractMessageOptions(fileIR.Path, msgIR, md, opts, resolver)...)

	oneofMap, oneofDiags := extractMessageOneofs(fileIR.Path, msgIR, md, opts, resolver)
	diags = append(diags, oneofDiags...)

	fields := md.Fields()
	for idx := range fields.Len() {
		field, fDiags := extractField(fileIR.Path, msgIR.Name, fields.Get(idx), oneofMap, opts, resolver)
		diags = append(diags, fDiags...)
		msgIR.Fields = append(msgIR.Fields, field)
	}

	nested := md.Messages()
	for idx := range nested.Len() {
		nmd := nested.Get(idx)
		if nmd.IsMapEntry() {
			continue
		}
		nestedMsg, nDiags := extractMessage(fileIR, msgIR, nmd, opts, resolver, msgByFullName)
		diags = append(diags, nDiags...)
		msgIR.Nested = append(msgIR.Nested, nestedMsg)
	}

	return msgIR, diags
}

func extractMessageOptions(
	filePath string,
	msgIR *Message,
	md protoreflect.MessageDescriptor,
	opts ExtractOptions,
	resolver *protoregistry.Types,
) []Diagnostic {
	mopts, err := decodeOptions(md.Options(), &descriptorpb.MessageOptions{}, resolver)
	if err != nil {
		return []Diagnostic{{Severity: SeverityError, File: filePath, Message: msgIR.Name, Detail: err.Error()}}
	}
	if proto.HasExtension(mopts, valv1.E_Message) {
		valMsg, _ := proto.GetExtension(mopts, valv1.E_Message).(*valv1.MessageRules)
		applyValMessageRules(msgIR, valMsg)
	}
	if proto.HasExtension(mopts, bufvalidate.E_Message) {
		bufMsg, _ := proto.GetExtension(mopts, bufvalidate.E_Message).(*bufvalidate.MessageRules)
		applyBufMessageRules(msgIR, bufMsg)
	}
	if opts.CompatPGV {
		applyPGVMessageOptions(msgIR, mopts)
	}

	return nil
}

func applyPGVMessageOptions(msgIR *Message, mopts *descriptorpb.MessageOptions) {
	if proto.HasExtension(mopts, pgv.E_Disabled) {
		msgIR.PGVDisabled, _ = proto.GetExtension(mopts, pgv.E_Disabled).(bool)
	}
	if proto.HasExtension(mopts, pgv.E_Ignored) {
		msgIR.PGVIgnored, _ = proto.GetExtension(mopts, pgv.E_Ignored).(bool)
	}
}

func extractMessageOneofs(
	filePath string,
	msgIR *Message,
	md protoreflect.MessageDescriptor,
	opts ExtractOptions,
	resolver *protoregistry.Types,
) (map[string]*Oneof, []Diagnostic) {
	var diags []Diagnostic
	oneofMap := make(map[string]*Oneof)
	oneofs := md.Oneofs()
	for idx := range oneofs.Len() {
		od := oneofs.Get(idx)
		if od.IsSynthetic() {
			continue
		}
		oneof := &Oneof{
			Name:       string(od.Name()),
			Descriptor: od,
		}
		oDiag := applyOneofOptions(filePath, msgIR.Name, oneof, od, opts, resolver)
		if oDiag != nil {
			diags = append(diags, *oDiag)
		}
		msgIR.Oneofs = append(msgIR.Oneofs, oneof)
		oneofMap[oneof.Name] = oneof
	}

	return oneofMap, diags
}

func applyOneofOptions(
	filePath, msgName string,
	oneof *Oneof,
	od protoreflect.OneofDescriptor,
	opts ExtractOptions,
	resolver *protoregistry.Types,
) *Diagnostic {
	oopts, err := decodeOptions(od.Options(), &descriptorpb.OneofOptions{}, resolver)
	if err != nil {
		return &Diagnostic{Severity: SeverityError, File: filePath, Message: msgName, Field: oneof.Name, Detail: err.Error()}
	}
	if proto.HasExtension(oopts, bufvalidate.E_Oneof) {
		bo, _ := proto.GetExtension(oopts, bufvalidate.E_Oneof).(*bufvalidate.OneofRules)
		if bo.GetRequired() {
			oneof.Required = true
			oneof.Dialect = DialectBufValidate
		}
	}
	if opts.CompatPGV && proto.HasExtension(oopts, pgv.E_Required) {
		if req, _ := proto.GetExtension(oopts, pgv.E_Required).(bool); req {
			oneof.Required = true
			if oneof.Dialect == DialectNone {
				oneof.Dialect = DialectPGV
			}
		}
	}
	if proto.HasExtension(oopts, valv1.E_Oneof) {
		applyValOneofOptions(oneof, oopts)
	}

	return nil
}

func applyValOneofOptions(oneof *Oneof, oopts *descriptorpb.OneofOptions) {
	vo, ok := proto.GetExtension(oopts, valv1.E_Oneof).(*valv1.OneofRules)
	if !ok || vo == nil {
		return
	}
	if vo.Required != nil {
		oneof.Required = vo.GetRequired()
	}
	if vo.Code != nil {
		oneof.Code = vo.GetCode()
	}
	if vo.ErrorMessage != nil {
		oneof.ErrorMessage = vo.GetErrorMessage()
	}
	oneof.Contexts = append(oneof.Contexts, vo.GetContexts()...)
	oneof.SkipContexts = append(oneof.SkipContexts, vo.GetSkipContexts()...)
	oneof.Dialect = DialectValV1
}

func extractField(
	filePath, msgName string,
	fdField protoreflect.FieldDescriptor,
	oneofMap map[string]*Oneof,
	opts ExtractOptions,
	resolver *protoregistry.Types,
) (*Field, []Diagnostic) {
	field := &Field{
		Name:        string(fdField.Name()),
		Number:      int32(fdField.Number()),
		Kind:        fdField.Kind(),
		Cardinality: fdField.Cardinality(),
		HasPresence: fdField.HasPresence(),
		IsMap:       fdField.IsMap(),
		Descriptor:  fdField,
	}
	populateFieldTarget(field, fdField, oneofMap)

	fopts, err := decodeOptions(fdField.Options(), &descriptorpb.FieldOptions{}, resolver)
	if err != nil {
		return field, []Diagnostic{{Severity: SeverityError, File: filePath, Message: msgName, Field: field.Name, Detail: err.Error()}}
	}
	valFR, bufFR, pgvFR := extractFieldDialects(fopts, opts.CompatPGV, resolver)
	merged, diags := mergeFieldRules(filePath, msgName, field.Name, valFR, bufFR, pgvFR)
	field.Rules = merged

	return field, diags
}

func populateFieldTarget(field *Field, fdField protoreflect.FieldDescriptor, oneofMap map[string]*Oneof) {
	if fdField.IsMap() {
		if fdField.MapValue().Kind() == protoreflect.MessageKind || fdField.MapValue().Kind() == protoreflect.GroupKind {
			field.MessageName = string(fdField.MapValue().Message().FullName())
		}
	} else if fdField.Kind() == protoreflect.MessageKind || fdField.Kind() == protoreflect.GroupKind {
		field.MessageName = string(fdField.Message().FullName())
		if wk, ok := wrapperKind(field.MessageName); ok {
			field.IsWrapper = true
			field.WrapperKind = wk
		}
	}
	if od := fdField.ContainingOneof(); od != nil && !od.IsSynthetic() {
		field.OneofName = string(od.Name())
		if oneof, ok := oneofMap[field.OneofName]; ok {
			oneof.Fields = append(oneof.Fields, field)
		}
	}
}

func extractFieldDialects(
	fopts *descriptorpb.FieldOptions,
	compatPGV bool,
	resolver *protoregistry.Types,
) (*FieldRules, *FieldRules, *FieldRules) {
	var valFR, bufFR, pgvFR *FieldRules
	if proto.HasExtension(fopts, valv1.E_Field) {
		vr, _ := proto.GetExtension(fopts, valv1.E_Field).(*valv1.FieldRules)
		valFR = extractValFieldRules(vr)
	}
	if proto.HasExtension(fopts, bufvalidate.E_Field) {
		br, _ := proto.GetExtension(fopts, bufvalidate.E_Field).(*bufvalidate.FieldRules)
		bufFR = extractBufFieldRules(br, resolver)
	}
	if compatPGV && proto.HasExtension(fopts, pgv.E_Rules) {
		pr, _ := proto.GetExtension(fopts, pgv.E_Rules).(*pgv.FieldRules)
		pgvFR = extractPGVFieldRules(pr)
	}

	return valFR, bufFR, pgvFR
}

func wrapperKind(fullName string) (protoreflect.Kind, bool) {
	wrapperKinds := map[string]protoreflect.Kind{
		"google.protobuf.DoubleValue": protoreflect.DoubleKind,
		"google.protobuf.FloatValue":  protoreflect.FloatKind,
		"google.protobuf.Int64Value":  protoreflect.Int64Kind,
		"google.protobuf.UInt64Value": protoreflect.Uint64Kind,
		"google.protobuf.Int32Value":  protoreflect.Int32Kind,
		"google.protobuf.UInt32Value": protoreflect.Uint32Kind,
		"google.protobuf.BoolValue":   protoreflect.BoolKind,
		"google.protobuf.StringValue": protoreflect.StringKind,
		"google.protobuf.BytesValue":  protoreflect.BytesKind,
	}
	kind, ok := wrapperKinds[fullName]

	return kind, ok
}
