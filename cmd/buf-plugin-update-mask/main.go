// Package main implements a plugin that checks the
// (qdrant.cloud.common.v1.atomic_update) message option is only set where it
// has an effect.
//
// The option sits on a message type (e.g. BillingAddress), but the
// update_mask whose paths it restricts sits on an update request message
// (e.g. UpdatePaymentMethodRequest). The rule therefore works on the whole
// module:
//
//  1. Every message with a field named update_mask of type
//     google.protobuf.FieldMask is an update request. Its other singular
//     message fields are the resources the mask paths refer to.
//  2. Starting from those resources, a mask path can name every singular
//     message field that is not OUTPUT_ONLY. A path can't step into a
//     repeated or map field, an OUTPUT_ONLY field, or below a field whose
//     type is itself atomic, so the walk stops there.
//  3. A message with atomic_update = true must be the type of at least one
//     field from step 2. Otherwise no mask path can name it and the option
//     has no effect.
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
		Purpose: `Checks that the atomic_update message option is only set on messages that an update_mask path can name.`,
		Type:    check.RuleTypeLint,
		Handler: check.RuleHandlerFunc(checkAtomicUpdate),
	}
	spec = &check.Spec{
		Rules: []*check.RuleSpec{
			atomicUpdateRuleSpec,
		},
		Info: &info.Spec{
			Documentation: `A plugin that checks options related to update_mask based partial updates.`,
			SPDXLicenseID: "",
			LicenseURL:    "",
		},
	}
)

func main() {
	check.Main(spec)
}

// options reads the custom options of descriptors. The options as given hold
// extensions that the plugin binary has no generated Go types for as unknown
// fields, so they are re-read with a resolver that knows them.
type options struct {
	resolver      *protoregistry.Types
	atomicUpdate  protoreflect.ExtensionType
	fieldBehavior protoreflect.ExtensionType // nil if not declared
}

// isAtomic reports whether msg has atomic_update = true.
func (o *options) isAtomic(msg protoreflect.MessageDescriptor) (bool, error) {
	resolved, err := o.resolve(msg.Options(), new(descriptorpb.MessageOptions))
	if err != nil || resolved == nil {
		return false, err
	}
	return resolved.Get(o.atomicUpdate.TypeDescriptor()).Bool(), nil
}

// isOutputOnly reports whether field has (google.api.field_behavior) = OUTPUT_ONLY.
func (o *options) isOutputOnly(field protoreflect.FieldDescriptor) (bool, error) {
	if o.fieldBehavior == nil {
		return false, nil
	}
	resolved, err := o.resolve(field.Options(), new(descriptorpb.FieldOptions))
	if err != nil || resolved == nil || !resolved.Has(o.fieldBehavior.TypeDescriptor()) {
		return false, err
	}
	behaviors := resolved.Get(o.fieldBehavior.TypeDescriptor()).List()
	for i := 0; i < behaviors.Len(); i++ {
		if behaviors.Get(i).Enum() == outputOnlyFieldBehavior {
			return true, nil
		}
	}
	return false, nil
}

// resolve re-reads opts into into with the known extensions parsed. It
// returns nil if opts is empty.
func (o *options) resolve(opts proto.Message, into proto.Message) (protoreflect.Message, error) {
	if opts == nil || !opts.ProtoReflect().IsValid() {
		return nil, nil
	}
	raw, err := proto.Marshal(opts)
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return nil, nil
	}
	if err := (proto.UnmarshalOptions{Resolver: o.resolver}).Unmarshal(raw, into); err != nil {
		return nil, err
	}
	return into.ProtoReflect(), nil
}

// checkAtomicUpdate reports every message with atomic_update = true that no
// update_mask path can name. Paths are computed from all files in the
// request, imports included, because a message may be used in a different
// file than the one declaring it. Annotations are only added for messages in
// non-import files.
func checkAtomicUpdate(_ context.Context, responseWriter check.ResponseWriter, request check.Request) error {
	files := request.FileDescriptors()
	extensions := findExtensions(files, atomicUpdateExtensionName, fieldBehaviorExtensionName)
	atomicUpdate := extensions[atomicUpdateExtensionName]
	if atomicUpdate == nil {
		// The option isn't declared anywhere, so nothing can use it.
		return nil
	}
	opts := &options{
		resolver:      new(protoregistry.Types),
		atomicUpdate:  atomicUpdate,
		fieldBehavior: extensions[fieldBehaviorExtensionName],
	}
	for _, ext := range extensions {
		if err := opts.resolver.RegisterExtension(ext); err != nil {
			return err
		}
	}
	nameable, err := nameableMessages(files, opts)
	if err != nil {
		return err
	}

	for _, file := range files {
		if file.IsImport() {
			continue
		}
		forEachMessage(file.ProtoreflectFileDescriptor().Messages(), func(msg protoreflect.MessageDescriptor) {
			if err != nil {
				return
			}
			var atomic bool
			if atomic, err = opts.isAtomic(msg); err != nil || !atomic {
				return
			}
			if _, ok := nameable[msg.FullName()]; !ok {
				responseWriter.AddAnnotation(
					check.WithMessage(fmt.Sprintf(
						"atomic_update on %s has no effect: no update_mask path can name a field of this type "+
							"(it is only used in repeated, map or OUTPUT_ONLY fields, below another atomic message, "+
							"or outside any update_mask resource)",
						displayName(msg),
					)),
					check.WithDescriptor(msg),
				)
			}
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// nameableMessages returns the full names of all message types that an
// update_mask path can name as a field: the types of every singular,
// non-OUTPUT_ONLY message field below an update request's resources. The
// walk doesn't step below atomic messages, because paths can't go there.
func nameableMessages(files []descriptor.FileDescriptor, opts *options) (map[protoreflect.FullName]struct{}, error) {
	nameable := make(map[protoreflect.FullName]struct{})
	var visit func(msg protoreflect.MessageDescriptor) error
	visit = func(msg protoreflect.MessageDescriptor) error {
		fields := msg.Fields()
		for i := 0; i < fields.Len(); i++ {
			field := fields.Get(i)
			if !isSingularMessageField(field) {
				continue
			}
			outputOnly, err := opts.isOutputOnly(field)
			if err != nil {
				return err
			}
			if outputOnly {
				continue
			}
			child := field.Message()
			if _, ok := nameable[child.FullName()]; ok {
				continue
			}
			nameable[child.FullName()] = struct{}{}
			atomic, err := opts.isAtomic(child)
			if err != nil {
				return err
			}
			if atomic {
				continue
			}
			if err := visit(child); err != nil {
				return err
			}
		}
		return nil
	}
	var err error
	for _, file := range files {
		forEachMessage(file.ProtoreflectFileDescriptor().Messages(), func(msg protoreflect.MessageDescriptor) {
			if err != nil || !hasUpdateMask(msg) {
				return
			}
			fields := msg.Fields()
			for i := 0; i < fields.Len() && err == nil; i++ {
				field := fields.Get(i)
				if field.Name() != updateMaskFieldName && isSingularMessageField(field) {
					// The resource itself is not named by any path; its fields are.
					err = visit(field.Message())
				}
			}
		})
		if err != nil {
			return nil, err
		}
	}
	return nameable, nil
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
