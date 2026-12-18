package valir

import (
	"fmt"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/easyp-tech/protoc-gen-easyvalidate/valir/bufvalidate"
	"github.com/easyp-tech/protoc-gen-easyvalidate/valir/pgv"
	"github.com/easyp-tech/protoc-gen-easyvalidate/valir/valv1"
)

// ExtractFiles extracts, merges, and semantically analyzes validation rules from
// all three supported dialects (val.v1, buf.validate, and optional legacy PGV)
// across the provided FileDescriptors.
//
// All descriptors in allFiles (including imports) are scanned to discover
// user-defined buf.validate PredefinedRules extensions; targetFiles selects which
// files are materialized into returned *File units. If targetFiles is nil, all
// files in allFiles are materialized.
func ExtractFiles(targetFiles []protoreflect.FileDescriptor, opts ExtractOptions, allFiles ...protoreflect.FileDescriptor) ([]*File, []Diagnostic) {
	if len(allFiles) == 0 {
		allFiles = targetFiles
	}
	extResolver := buildExtensionResolver(allFiles, opts.CompatPGV)

	var diags []Diagnostic
	out := make([]*File, 0, len(targetFiles))
	msgByFullName := make(map[string]*Message)

	for _, fd := range targetFiles {
		f, fDiags := extractFile(fd, opts, extResolver, msgByFullName)
		diags = append(diags, fDiags...)
		out = append(out, f)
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
	var registerFileExts func(fd protoreflect.FileDescriptor)
	registerFileExts = func(fd protoreflect.FileDescriptor) {
		if _, ok := seen[protoreflect.FullName(fd.Path())]; ok {
			return
		}
		seen[protoreflect.FullName(fd.Path())] = struct{}{}
		exts := fd.Extensions()
		for i := 0; i < exts.Len(); i++ {
			ed := exts.Get(i)
			if isBufValidateRulesTarget(ed.ContainingMessage().FullName()) {
				_ = types.RegisterExtension(dynamicpb.NewExtensionType(ed))
			}
		}
		msgs := fd.Messages()
		for i := 0; i < msgs.Len(); i++ {
			registerMsgExts(types, msgs.Get(i))
		}
		imps := fd.Imports()
		for i := 0; i < imps.Len(); i++ {
			registerFileExts(imps.Get(i).FileDescriptor)
		}
	}
	for _, fd := range files {
		registerFileExts(fd)
	}
	return types
}

func registerMsgExts(types *protoregistry.Types, md protoreflect.MessageDescriptor) {
	exts := md.Extensions()
	for i := 0; i < exts.Len(); i++ {
		ed := exts.Get(i)
		if isBufValidateRulesTarget(ed.ContainingMessage().FullName()) {
			_ = types.RegisterExtension(dynamicpb.NewExtensionType(ed))
		}
	}
	nested := md.Messages()
	for i := 0; i < nested.Len(); i++ {
		registerMsgExts(types, nested.Get(i))
	}
}

func isBufValidateRulesTarget(fullName protoreflect.FullName) bool {
	s := string(fullName)
	return len(s) > len("buf.validate.") && s[:len("buf.validate.")] == "buf.validate."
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
	if err := (proto.UnmarshalOptions{Resolver: resolver, AllowPartial: true}).Unmarshal(wire, dst); err != nil {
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

	f := &File{
		Path:       fd.Path(),
		Package:    string(fd.Package()),
		Syntax:     fd.Syntax(),
		CodePrefix: opts.CodePrefix,
		Descriptor: fd,
	}

	if fopts, err := decodeOptions(fd.Options(), &descriptorpb.FileOptions{}, resolver); err != nil {
		diags = append(diags, Diagnostic{Severity: SeverityError, File: fd.Path(), Detail: err.Error()})
	} else if proto.HasExtension(fopts, valv1.E_File) {
		if vr, ok := proto.GetExtension(fopts, valv1.E_File).(*valv1.FileRules); ok && vr != nil {
			if vr.CodePrefix != nil && *vr.CodePrefix != "" {
				f.CodePrefix = *vr.CodePrefix
			}
			f.DefaultContexts = append([]string(nil), vr.GetDefaultContexts()...)
		}
	}

	msgs := fd.Messages()
	for i := 0; i < msgs.Len(); i++ {
		md := msgs.Get(i)
		if md.IsMapEntry() {
			continue
		}
		m, mDiags := extractMessage(f, nil, md, opts, resolver, msgByFullName)
		diags = append(diags, mDiags...)
		f.Messages = append(f.Messages, m)
	}

	return f, diags
}

func extractMessage(
	f *File,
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

	m := &Message{
		Name:            name,
		FullName:        string(md.FullName()),
		ProtoName:       string(md.Name()),
		Parent:          parent,
		DefaultContexts: append([]string(nil), f.DefaultContexts...),
		Descriptor:      md,
	}
	msgByFullName[m.FullName] = m

	mopts, err := decodeOptions(md.Options(), &descriptorpb.MessageOptions{}, resolver)
	if err != nil {
		diags = append(diags, Diagnostic{Severity: SeverityError, File: f.Path, Message: m.Name, Detail: err.Error()})
	} else {
		var valMsg *valv1.MessageRules
		var bufMsg *bufvalidate.MessageRules
		if proto.HasExtension(mopts, valv1.E_Message) {
			valMsg, _ = proto.GetExtension(mopts, valv1.E_Message).(*valv1.MessageRules)
		}
		if proto.HasExtension(mopts, bufvalidate.E_Message) {
			bufMsg, _ = proto.GetExtension(mopts, bufvalidate.E_Message).(*bufvalidate.MessageRules)
		}
		if opts.CompatPGV {
			if proto.HasExtension(mopts, pgv.E_Disabled) {
				m.PGVDisabled, _ = proto.GetExtension(mopts, pgv.E_Disabled).(bool)
			}
			if proto.HasExtension(mopts, pgv.E_Ignored) {
				m.PGVIgnored, _ = proto.GetExtension(mopts, pgv.E_Ignored).(bool)
			}
		}
		if valMsg != nil {
			applyValMessageRules(m, valMsg)
		}
		if bufMsg != nil {
			applyBufMessageRules(m, bufMsg)
		}
	}

	// Build real oneofs map.
	oneofMap := make(map[string]*Oneof)
	oneofs := md.Oneofs()
	for i := 0; i < oneofs.Len(); i++ {
		od := oneofs.Get(i)
		if od.IsSynthetic() {
			continue
		}
		o := &Oneof{
			Name:       string(od.Name()),
			Descriptor: od,
		}
		oopts, err := decodeOptions(od.Options(), &descriptorpb.OneofOptions{}, resolver)
		if err != nil {
			diags = append(diags, Diagnostic{Severity: SeverityError, File: f.Path, Message: m.Name, Field: o.Name, Detail: err.Error()})
		} else {
			if proto.HasExtension(oopts, bufvalidate.E_Oneof) {
				if bo, ok := proto.GetExtension(oopts, bufvalidate.E_Oneof).(*bufvalidate.OneofRules); ok && bo != nil {
					if bo.GetRequired() {
						o.Required = true
						o.Dialect = DialectBufValidate
					}
				}
			}
			if opts.CompatPGV && proto.HasExtension(oopts, pgv.E_Required) {
				if req, _ := proto.GetExtension(oopts, pgv.E_Required).(bool); req {
					o.Required = true
					if o.Dialect == DialectNone {
						o.Dialect = DialectPGV
					}
				}
			}
			if proto.HasExtension(oopts, valv1.E_Oneof) {
				if vo, ok := proto.GetExtension(oopts, valv1.E_Oneof).(*valv1.OneofRules); ok && vo != nil {
					if vo.Required != nil {
						o.Required = *vo.Required
					}
					if vo.Code != nil {
						o.Code = *vo.Code
					}
					if vo.ErrorMessage != nil {
						o.ErrorMessage = *vo.ErrorMessage
					}
					o.Contexts = append(o.Contexts, vo.GetContexts()...)
					o.SkipContexts = append(o.SkipContexts, vo.GetSkipContexts()...)
					o.Dialect = DialectValV1
				}
			}
		}
		m.Oneofs = append(m.Oneofs, o)
		oneofMap[o.Name] = o
	}

	fields := md.Fields()
	for i := 0; i < fields.Len(); i++ {
		fdField := fields.Get(i)
		field := &Field{
			Name:        string(fdField.Name()),
			Number:      int32(fdField.Number()),
			Kind:        fdField.Kind(),
			Cardinality: fdField.Cardinality(),
			HasPresence: fdField.HasPresence(),
			IsMap:       fdField.IsMap(),
			Descriptor:  fdField,
		}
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
			if o, ok := oneofMap[field.OneofName]; ok {
				o.Fields = append(o.Fields, field)
			}
		}

		fopts, err := decodeOptions(fdField.Options(), &descriptorpb.FieldOptions{}, resolver)
		if err != nil {
			diags = append(diags, Diagnostic{Severity: SeverityError, File: f.Path, Message: m.Name, Field: field.Name, Detail: err.Error()})
		} else {
			var valFR, bufFR, pgvFR *FieldRules
			if proto.HasExtension(fopts, valv1.E_Field) {
				if vr, ok := proto.GetExtension(fopts, valv1.E_Field).(*valv1.FieldRules); ok && vr != nil {
					valFR = extractValFieldRules(vr)
				}
			}
			if proto.HasExtension(fopts, bufvalidate.E_Field) {
				if br, ok := proto.GetExtension(fopts, bufvalidate.E_Field).(*bufvalidate.FieldRules); ok && br != nil {
					bufFR = extractBufFieldRules(br, resolver)
				}
			}
			if opts.CompatPGV && proto.HasExtension(fopts, pgv.E_Rules) {
				if pr, ok := proto.GetExtension(fopts, pgv.E_Rules).(*pgv.FieldRules); ok && pr != nil {
					pgvFR = extractPGVFieldRules(pr)
				}
			}
			merged, mDiags := mergeFieldRules(f.Path, m.Name, field.Name, valFR, bufFR, pgvFR)
			diags = append(diags, mDiags...)
			field.Rules = merged
		}

		m.Fields = append(m.Fields, field)
	}

	nested := md.Messages()
	for i := 0; i < nested.Len(); i++ {
		nmd := nested.Get(i)
		if nmd.IsMapEntry() {
			continue
		}
		nm, nDiags := extractMessage(f, m, nmd, opts, resolver, msgByFullName)
		diags = append(diags, nDiags...)
		m.Nested = append(m.Nested, nm)
	}

	return m, diags
}

func wrapperKind(fullName string) (protoreflect.Kind, bool) {
	switch fullName {
	case "google.protobuf.DoubleValue":
		return protoreflect.DoubleKind, true
	case "google.protobuf.FloatValue":
		return protoreflect.FloatKind, true
	case "google.protobuf.Int64Value":
		return protoreflect.Int64Kind, true
	case "google.protobuf.UInt64Value":
		return protoreflect.Uint64Kind, true
	case "google.protobuf.Int32Value":
		return protoreflect.Int32Kind, true
	case "google.protobuf.UInt32Value":
		return protoreflect.Uint32Kind, true
	case "google.protobuf.BoolValue":
		return protoreflect.BoolKind, true
	case "google.protobuf.StringValue":
		return protoreflect.StringKind, true
	case "google.protobuf.BytesValue":
		return protoreflect.BytesKind, true
	default:
		return 0, false
	}
}
