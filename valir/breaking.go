package valir

import (
	"fmt"
	"slices"
)

// BreakingFinding describes a backward-incompatible tightening or code change
// between two versions of validation rules on the same schema.
type BreakingFinding struct {
	File    string
	Message string
	Field   string
	RuleID  string
	Reason  string
}

func (b BreakingFinding) String() string {
	return fmt.Sprintf("%s:%s.%s [%s]: %s", b.File, b.Message, b.Field, b.RuleID, b.Reason)
}

// Diff compares previous and current IR versions of a proto file and returns all
// validation-rule breaking changes (tightened constraints, newly required fields,
// narrowed allow-lists, expanded deny-lists, or altered custom error codes).
// Relaxing a constraint is never reported as breaking.
func Diff(prev, curr *File) []BreakingFinding {
	if prev == nil || curr == nil {
		return nil
	}
	prevMsgs := indexMessages(prev.Messages)
	currMsgs := indexMessages(curr.Messages)

	var findings []BreakingFinding
	for fullName, pm := range prevMsgs {
		cm, ok := currMsgs[fullName]
		if !ok {
			continue
		}
		findings = append(findings, diffMessage(curr.Path, pm, cm)...)
	}
	return findings
}

func indexMessages(msgs []*Message) map[string]*Message {
	out := make(map[string]*Message)
	var walk func(m *Message)
	walk = func(m *Message) {
		out[m.FullName] = m
		for _, nm := range m.Nested {
			walk(nm)
		}
	}
	for _, m := range msgs {
		walk(m)
	}
	return out
}

func diffMessage(file string, pm, cm *Message) []BreakingFinding {
	var findings []BreakingFinding

	// Oneofs.
	prevOneofs := make(map[string]*Oneof, len(pm.Oneofs))
	for _, o := range pm.Oneofs {
		prevOneofs[o.Name] = o
	}
	for _, co := range cm.Oneofs {
		po, ok := prevOneofs[co.Name]
		if !ok {
			continue
		}
		if !po.Required && co.Required {
			findings = append(findings, BreakingFinding{
				File:    file,
				Message: cm.Name,
				Field:   co.Name,
				RuleID:  "oneof.required",
				Reason:  "oneof changed from optional to required",
			})
		}
		if po.Code != "" && co.Code != po.Code {
			findings = append(findings, BreakingFinding{
				File:    file,
				Message: cm.Name,
				Field:   co.Name,
				RuleID:  "oneof.code",
				Reason:  fmt.Sprintf("custom error code changed from %q to %q", po.Code, co.Code),
			})
		}
	}

	// Message-level CEL rules added or modified.
	prevCEL := make(map[string]string, len(pm.CEL))
	for _, c := range pm.CEL {
		prevCEL[c.ID] = c.Expression
	}
	for _, cc := range cm.CEL {
		oldExpr, ok := prevCEL[cc.ID]
		if !ok {
			findings = append(findings, BreakingFinding{
				File:    file,
				Message: cm.Name,
				RuleID:  cc.ID,
				Reason:  "new message-level CEL validation rule added",
			})
		} else if oldExpr != cc.Expression {
			findings = append(findings, BreakingFinding{
				File:    file,
				Message: cm.Name,
				RuleID:  cc.ID,
				Reason:  "message-level CEL expression modified",
			})
		}
	}

	// Fields.
	prevFields := make(map[int32]*Field, len(pm.Fields))
	for _, fld := range pm.Fields {
		prevFields[fld.Number] = fld
	}
	for _, cf := range cm.Fields {
		pf, ok := prevFields[cf.Number]
		if !ok {
			continue
		}
		findings = append(findings, diffFieldRules(file, cm.Name, cf.Name, pf.Rules, cf.Rules)...)
	}

	return findings
}

func diffFieldRules(file, msg, field string, prev, curr *FieldRules) []BreakingFinding {
	if curr == nil {
		// Removing all validation rules is a relaxation (backward compatible),
		// unless a documented custom code was removed? Standard relaxation = non-breaking.
		return nil
	}
	if prev == nil {
		prev = &FieldRules{}
	}
	var findings []BreakingFinding
	add := func(ruleID, reason string) {
		findings = append(findings, BreakingFinding{
			File:    file,
			Message: msg,
			Field:   field,
			RuleID:  ruleID,
			Reason:  reason,
		})
	}

	if !prev.Required && curr.Required {
		add("required", "field changed from optional to required")
	}
	if prev.Ignore == IgnoreAlways && curr.Ignore != IgnoreAlways {
		add("ignore", "field validation was previously IGNORE_ALWAYS and is now enforced")
	}
	if prev.Ignore == IgnoreIfZeroValue && curr.Ignore == IgnoreUnspecified {
		add("ignore", "field ignore tightened from IGNORE_IF_ZERO_VALUE to enforced on zero value")
	}
	if prev.Code != "" && curr.Code != prev.Code {
		add("code", fmt.Sprintf("custom error code changed from %q to %q", prev.Code, curr.Code))
	}
	for k, oldCode := range prev.RuleCodes {
		if curr.RuleCodes[k] != oldCode {
			add(k, fmt.Sprintf("custom rule_code changed from %q to %q", oldCode, curr.RuleCodes[k]))
		}
	}

	// CEL rules.
	prevCEL := make(map[string]string, len(prev.CEL))
	for _, c := range prev.CEL {
		prevCEL[c.ID] = c.Expression
	}
	for _, cc := range curr.CEL {
		oldExpr, ok := prevCEL[cc.ID]
		if !ok {
			add(cc.ID, "new field-level CEL rule added")
		} else if oldExpr != cc.Expression {
			add(cc.ID, "field-level CEL expression modified")
		}
	}

	// String rules.
	if curr.String != nil {
		ps := prev.String
		if ps == nil {
			ps = &StringRules{}
		}
		cs := curr.String
		if cs.Const != nil && (ps.Const == nil || *ps.Const != *cs.Const) {
			add("string.const", "string.const added or changed")
		}
		if cs.Len != nil && (ps.Len == nil || *ps.Len != *cs.Len) {
			add("string.len", "string.len added or changed")
		}
		if cs.MinLen != nil && (ps.MinLen == nil || *cs.MinLen > *ps.MinLen) {
			add("string.min_len", fmt.Sprintf("string.min_len tightened to %d", *cs.MinLen))
		}
		if cs.MaxLen != nil && (ps.MaxLen == nil || *cs.MaxLen < *ps.MaxLen) {
			add("string.max_len", fmt.Sprintf("string.max_len tightened to %d", *cs.MaxLen))
		}
		if cs.MinBytes != nil && (ps.MinBytes == nil || *cs.MinBytes > *ps.MinBytes) {
			add("string.min_bytes", fmt.Sprintf("string.min_bytes tightened to %d", *cs.MinBytes))
		}
		if cs.MaxBytes != nil && (ps.MaxBytes == nil || *cs.MaxBytes < *ps.MaxBytes) {
			add("string.max_bytes", fmt.Sprintf("string.max_bytes tightened to %d", *cs.MaxBytes))
		}
		if cs.Pattern != nil && (ps.Pattern == nil || *ps.Pattern != *cs.Pattern) {
			add("string.pattern", "string.pattern added or modified")
		}
		if cs.Prefix != nil && (ps.Prefix == nil || *ps.Prefix != *cs.Prefix) {
			add("string.prefix", "string.prefix added or modified")
		}
		if cs.Suffix != nil && (ps.Suffix == nil || *ps.Suffix != *cs.Suffix) {
			add("string.suffix", "string.suffix added or modified")
		}
		if cs.Contains != nil && (ps.Contains == nil || *ps.Contains != *cs.Contains) {
			add("string.contains", "string.contains added or modified")
		}
		if cs.NotContains != nil && (ps.NotContains == nil || *ps.NotContains != *cs.NotContains) {
			add("string.not_contains", "string.not_contains added or modified")
		}
		diffStringAllowDeny(add, "string", ps.In, cs.In, ps.NotIn, cs.NotIn)
		checkBoolTightened(add, "string.email", ps.Email, cs.Email)
		checkBoolTightened(add, "string.hostname", ps.Hostname, cs.Hostname)
		checkBoolTightened(add, "string.ip", ps.IP, cs.IP)
		checkBoolTightened(add, "string.ipv4", ps.IPv4, cs.IPv4)
		checkBoolTightened(add, "string.ipv6", ps.IPv6, cs.IPv6)
		checkBoolTightened(add, "string.uri", ps.URI, cs.URI)
		checkBoolTightened(add, "string.uri_ref", ps.URIRef, cs.URIRef)
		checkBoolTightened(add, "string.address", ps.Address, cs.Address)
		checkBoolTightened(add, "string.uuid", ps.UUID, cs.UUID)
		checkBoolTightened(add, "string.tuuid", ps.TUUID, cs.TUUID)
		checkBoolTightened(add, "string.ulid", ps.ULID, cs.ULID)
		checkBoolTightened(add, "string.host_and_port", ps.HostAndPort, cs.HostAndPort)
		checkBoolTightened(add, "string.ip_prefix", ps.IPPrefix, cs.IPPrefix)
		checkBoolTightened(add, "string.protobuf_fqn", ps.ProtobufFQN, cs.ProtobufFQN)
	}

	// Numeric rules (generic helper for all 6 Go numeric instantiations).
	findings = append(findings, diffNumeric(file, msg, field, prev.Float, curr.Float)...)
	findings = append(findings, diffNumeric(file, msg, field, prev.Double, curr.Double)...)
	findings = append(findings, diffNumeric(file, msg, field, prev.Int32, curr.Int32)...)
	findings = append(findings, diffNumeric(file, msg, field, prev.Int64, curr.Int64)...)
	findings = append(findings, diffNumeric(file, msg, field, prev.UInt32, curr.UInt32)...)
	findings = append(findings, diffNumeric(file, msg, field, prev.UInt64, curr.UInt64)...)

	// Enum rules.
	if curr.Enum != nil {
		pe := prev.Enum
		if pe == nil {
			pe = &EnumRules{}
		}
		ce := curr.Enum
		if ce.Const != nil && (pe.Const == nil || *pe.Const != *ce.Const) {
			add("enum.const", "enum.const added or changed")
		}
		checkBoolTightened(add, "enum.defined_only", pe.DefinedOnly, ce.DefinedOnly)
		diffSliceAllowDeny(add, "enum", pe.In, ce.In, pe.NotIn, ce.NotIn)
	}

	// Repeated rules.
	if curr.Repeated != nil {
		pr := prev.Repeated
		if pr == nil {
			pr = &RepeatedRules{}
		}
		cr := curr.Repeated
		if cr.MinItems != nil && (pr.MinItems == nil || *cr.MinItems > *pr.MinItems) {
			add("repeated.min_items", fmt.Sprintf("repeated.min_items tightened to %d", *cr.MinItems))
		}
		if cr.MaxItems != nil && (pr.MaxItems == nil || *cr.MaxItems < *pr.MaxItems) {
			add("repeated.max_items", fmt.Sprintf("repeated.max_items tightened to %d", *cr.MaxItems))
		}
		checkBoolTightened(add, "repeated.unique", pr.Unique, cr.Unique)
		findings = append(findings, diffFieldRules(file, msg, field+"[]", pr.Items, cr.Items)...)
	}

	// Map rules.
	if curr.Map != nil {
		pm := prev.Map
		if pm == nil {
			pm = &MapRules{}
		}
		cm := curr.Map
		if cm.MinPairs != nil && (pm.MinPairs == nil || *cm.MinPairs > *pm.MinPairs) {
			add("map.min_pairs", fmt.Sprintf("map.min_pairs tightened to %d", *cm.MinPairs))
		}
		if cm.MaxPairs != nil && (pm.MaxPairs == nil || *cm.MaxPairs < *pm.MaxPairs) {
			add("map.max_pairs", fmt.Sprintf("map.max_pairs tightened to %d", *cm.MaxPairs))
		}
		findings = append(findings, diffFieldRules(file, msg, field+".key", pm.Keys, cm.Keys)...)
		findings = append(findings, diffFieldRules(file, msg, field+".value", pm.Values, cm.Values)...)
	}

	// Any rules.
	if curr.Any != nil {
		pa := prev.Any
		if pa == nil {
			pa = &AnyRules{}
		}
		diffStringAllowDeny(add, "any", pa.In, curr.Any.In, pa.NotIn, curr.Any.NotIn)
	}

	return findings
}

func diffNumeric[T NumericType](file, msg, field string, prev, curr *NumericRules[T]) []BreakingFinding {
	if curr == nil {
		return nil
	}
	if prev == nil {
		prev = &NumericRules[T]{RulePrefix: curr.RulePrefix}
	}
	prefix := curr.RulePrefix
	var findings []BreakingFinding
	add := func(ruleID, reason string) {
		findings = append(findings, BreakingFinding{File: file, Message: msg, Field: field, RuleID: ruleID, Reason: reason})
	}
	if curr.Const != nil && (prev.Const == nil || *prev.Const != *curr.Const) {
		add(prefix+".const", "const added or changed")
	}
	if curr.Lt != nil && (prev.Lt == nil || *curr.Lt < *prev.Lt) {
		add(prefix+".lt", fmt.Sprintf("upper bound lt tightened to %v", *curr.Lt))
	}
	if curr.Lte != nil && (prev.Lte == nil || *curr.Lte < *prev.Lte) {
		add(prefix+".lte", fmt.Sprintf("upper bound lte tightened to %v", *curr.Lte))
	}
	if curr.Gt != nil && (prev.Gt == nil || *curr.Gt > *prev.Gt) {
		add(prefix+".gt", fmt.Sprintf("lower bound gt tightened to %v", *curr.Gt))
	}
	if curr.Gte != nil && (prev.Gte == nil || *curr.Gte > *prev.Gte) {
		add(prefix+".gte", fmt.Sprintf("lower bound gte tightened to %v", *curr.Gte))
	}
	if curr.Finite != nil && *curr.Finite && (prev.Finite == nil || !*prev.Finite) {
		add(prefix+".finite", "finite requirement added")
	}
	diffSliceAllowDeny(add, prefix, prev.In, curr.In, prev.NotIn, curr.NotIn)
	return findings
}

func checkBoolTightened(add func(string, string), ruleID string, prev, curr bool) {
	if !prev && curr {
		add(ruleID, "constraint added")
	}
}

func diffStringAllowDeny(add func(string, string), prefix string, prevIn, currIn, prevNotIn, currNotIn []string) {
	diffSliceAllowDeny(add, prefix, prevIn, currIn, prevNotIn, currNotIn)
}

func diffSliceAllowDeny[T comparable](add func(string, string), prefix string, prevIn, currIn, prevNotIn, currNotIn []T) {
	if len(currIn) > 0 {
		if len(prevIn) == 0 {
			add(prefix+".in", "allow-list constraint added")
		} else {
			for _, v := range prevIn {
				if !slices.Contains(currIn, v) {
					add(prefix+".in", fmt.Sprintf("allowed value %v removed from in-list", v))
					break
				}
			}
		}
	}
	for _, v := range currNotIn {
		if !slices.Contains(prevNotIn, v) {
			add(prefix+".not_in", fmt.Sprintf("value %v added to not_in-list", v))
			break
		}
	}
}
