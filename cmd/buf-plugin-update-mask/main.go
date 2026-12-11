// Package main implements a plugin that checks the
// (qdrant.cloud.common.v1.atomic_update) field option is only set where it
// has an effect.
//
// The option sits on a field of a resource message (e.g. BackupSchedule), but
// the update_mask whose paths it restricts sits on the request message (e.g.
// UpdateBackupScheduleRequest). The rule therefore works on the whole module:
//
//  1. Every message with a field named update_mask of type
//     google.protobuf.FieldMask is an update request. Its other singular
//     message fields are the resources the mask paths refer to.
//  2. Starting from those resources, every message reachable through singular
//     message fields can be named by a mask path. A path can't step into a
//     repeated or map field, so the walk stops there.
//  3. A field with atomic_update = true must be a singular message field, must
//     be declared in a message from step 2, and must not be OUTPUT_ONLY.
//
// To use this plugin:
//
//	# buf.yaml
//	version: v2
//	lint:
//	  use:
//	   - STANDARD # omit if you do not want to use the rules builtin to buf
//	   - QDRANT_CLOUD_ATOMIC_UPDATE
//	plugins:
//	  - plugin: buf-plugin-update-mask
package main

import (
	"context"
	"fmt"
	"strings"

	"buf.build/go/bufplugin/check"
	"buf.build/go/bufplugin/descriptor"
	"buf.build/go/bufplugin/info"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"
)

const (
	// atomicUpdateRuleID is the Rule ID of the atomicUpdate rule.
	atomicUpdateRuleID = "QDRANT_CLOUD_ATOMIC_UPDATE"

	atomicUpdateExtensionName  = protoreflect.FullName("qdrant.cloud.common.v1.atomic_update")
	fieldBehaviorExtensionName = protoreflect.FullName("google.api.field_behavior")
	fieldMaskMessageName       = protoreflect.FullName("google.protobuf.FieldMask")
	updateMaskFieldName        = protoreflect.Name("update_mask")
	// outputOnlyFieldBehavior is google.api.FieldBehavior.OUTPUT_ONLY.
	outputOnlyFieldBehavior = protoreflect.EnumNumber(3)
)

var (
	atomicUpdateRuleSpec = &check.RuleSpec{
		ID:      atomicUpdateRuleID,
		Default: true,
		Purpose: `Checks that the atomic_update field option is only set on singular message fields that an update_mask path can reach.`,
		Type:    check.RuleTypeLint,
		Handler: check.RuleHandlerFunc(checkAtomicUpdate),
	}
	spec = &check.Spec{
		Rules: []*check.RuleSpec{
			atomicUpdateRuleSpec,
		},
		Info: &info.Spec{
			Documentation: `A plugin that checks field options related to update_mask based partial updates.`,
			SPDXLicenseID: "",
			LicenseURL:    "",
		},
	}
)

func main() {
	check.Main(spec)
}

// checkAtomicUpdate reports every field with atomic_update = true that has no
// effect. Reachability is computed from all files in the request, imports
// included, because a resource may live in a different file than its request.
// Annotations are only added for fields in non-import files.
func checkAtomicUpdate(_ context.Context, responseWriter check.ResponseWriter, request check.Request) error {
	files := request.FileDescriptors()
	extensions := findExtensions(files, atomicUpdateExtensionName, fieldBehaviorExtensionName)
	atomicUpdate := extensions[atomicUpdateExtensionName]
	if atomicUpdate == nil {
		// The option isn't declared anywhere, so nothing can use it.
		return nil
	}
	resolver := new(protoregistry.Types)
	for _, ext := range extensions {
		if err := resolver.RegisterExtension(ext); err != nil {
			return err
		}
	}
	fieldBehavior := extensions[fieldBehaviorExtensionName]
	reachable := reachableMessages(files)

	for _, file := range files {
		if file.IsImport() {
			continue
		}
		var err error
		forEachMessage(file.ProtoreflectFileDescriptor().Messages(), func(msg protoreflect.MessageDescriptor) {
			fields := msg.Fields()
			for i := 0; i < fields.Len() && err == nil; i++ {
				field := fields.Get(i)
				var options protoreflect.Message
				options, err = resolveFieldOptions(field, resolver)
				if err != nil || options == nil {
					continue
				}
				if !options.Get(atomicUpdate.TypeDescriptor()).Bool() {
					continue
				}
				if reason := ineffectiveReason(field, reachable, options, fieldBehavior); reason != "" {
					responseWriter.AddAnnotation(
						check.WithMessage(fmt.Sprintf("atomic_update on %s has no effect: %s", displayName(field), reason)),
						check.WithDescriptor(field),
					)
				}
			}
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// ineffectiveReason returns why atomic_update has no effect on field, or an
// empty string if it does have an effect.
func ineffectiveReason(
	field protoreflect.FieldDescriptor,
	reachable map[protoreflect.FullName]struct{},
	options protoreflect.Message,
	fieldBehavior protoreflect.ExtensionType,
) string {
	switch {
	case field.IsMap():
		return "it is a map field, and update_mask paths can't name anything below a map"
	case field.IsList():
		return "it is a repeated field, and update_mask paths can't name anything below a repeated field"
	case !isMessageField(field):
		return "it is a scalar field, so there are no subfields to restrict; set it only on message fields"
	}
	parent := field.ContainingMessage()
	if _, ok := reachable[parent.FullName()]; !ok {
		return fmt.Sprintf("%s is not reachable from any update_mask resource", displayName(parent))
	}
	if fieldBehavior != nil && options.Has(fieldBehavior.TypeDescriptor()) {
		behaviors := options.Get(fieldBehavior.TypeDescriptor()).List()
		for i := 0; i < behaviors.Len(); i++ {
			if behaviors.Get(i).Enum() == outputOnlyFieldBehavior {
				return "the field is OUTPUT_ONLY, so update_mask paths never name it"
			}
		}
	}
	return ""
}

// reachableMessages returns the full names of all messages an update_mask path
// can step into: the resources of every update request, and everything below
// them through singular message fields.
func reachableMessages(files []descriptor.FileDescriptor) map[protoreflect.FullName]struct{} {
	reachable := make(map[protoreflect.FullName]struct{})
	var visit func(msg protoreflect.MessageDescriptor)
	visit = func(msg protoreflect.MessageDescriptor) {
		if _, ok := reachable[msg.FullName()]; ok {
			return
		}
		reachable[msg.FullName()] = struct{}{}
		fields := msg.Fields()
		for i := 0; i < fields.Len(); i++ {
			if field := fields.Get(i); isSingularMessageField(field) {
				visit(field.Message())
			}
		}
	}
	for _, file := range files {
		forEachMessage(file.ProtoreflectFileDescriptor().Messages(), func(msg protoreflect.MessageDescriptor) {
			if !hasUpdateMask(msg) {
				return
			}
			fields := msg.Fields()
			for i := 0; i < fields.Len(); i++ {
				field := fields.Get(i)
				if field.Name() != updateMaskFieldName && isSingularMessageField(field) {
					visit(field.Message())
				}
			}
		})
	}
	return reachable
}

// hasUpdateMask reports whether msg has a field update_mask of type
// google.protobuf.FieldMask.
func hasUpdateMask(msg protoreflect.MessageDescriptor) bool {
	field := msg.Fields().ByName(updateMaskFieldName)
	return field != nil && isSingularMessageField(field) && field.Message().FullName() == fieldMaskMessageName
}

// findExtensions returns dynamic types for the named extensions declared in
// files. Names not declared in any file are left out.
func findExtensions(files []descriptor.FileDescriptor, names ...protoreflect.FullName) map[protoreflect.FullName]protoreflect.ExtensionType {
	wanted := make(map[protoreflect.FullName]struct{}, len(names))
	for _, name := range names {
		wanted[name] = struct{}{}
	}
	found := make(map[protoreflect.FullName]protoreflect.ExtensionType)
	addAll := func(exts protoreflect.ExtensionDescriptors) {
		for i := 0; i < exts.Len(); i++ {
			ext := exts.Get(i)
			if _, ok := wanted[ext.FullName()]; ok {
				found[ext.FullName()] = dynamicpb.NewExtensionType(ext)
			}
		}
	}
	for _, file := range files {
		fd := file.ProtoreflectFileDescriptor()
		addAll(fd.Extensions())
		forEachMessage(fd.Messages(), func(msg protoreflect.MessageDescriptor) {
			addAll(msg.Extensions())
		})
	}
	return found
}

// resolveFieldOptions returns the options of field, with the extensions in
// resolver parsed. The options as given hold extensions that the plugin binary
// has no generated Go types for as unknown fields, so they are re-read here.
// It returns nil if the field has no options.
func resolveFieldOptions(field protoreflect.FieldDescriptor, resolver *protoregistry.Types) (protoreflect.Message, error) {
	options, ok := field.Options().(*descriptorpb.FieldOptions)
	if !ok || options == nil {
		return nil, nil
	}
	raw, err := proto.Marshal(options)
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return nil, nil
	}
	resolved := new(descriptorpb.FieldOptions)
	if err := (proto.UnmarshalOptions{Resolver: resolver}).Unmarshal(raw, resolved); err != nil {
		return nil, err
	}
	return resolved.ProtoReflect(), nil
}

// forEachMessage calls fn for each message in msgs and, recursively, for each
// message nested in them.
func forEachMessage(msgs protoreflect.MessageDescriptors, fn func(protoreflect.MessageDescriptor)) {
	for i := 0; i < msgs.Len(); i++ {
		msg := msgs.Get(i)
		if msg.IsMapEntry() {
			continue
		}
		fn(msg)
		forEachMessage(msg.Messages(), fn)
	}
}

func isMessageField(field protoreflect.FieldDescriptor) bool {
	return field.Kind() == protoreflect.MessageKind || field.Kind() == protoreflect.GroupKind
}

func isSingularMessageField(field protoreflect.FieldDescriptor) bool {
	return isMessageField(field) && field.Cardinality() != protoreflect.Repeated
}

// displayName returns the name of d without its package, e.g. "Cluster.config".
func displayName(d protoreflect.Descriptor) string {
	return strings.TrimPrefix(string(d.FullName()), string(d.ParentFile().Package())+".")
}
