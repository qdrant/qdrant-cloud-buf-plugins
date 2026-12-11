package main

import (
	"testing"

	"buf.build/go/bufplugin/check/checktest"
)

func TestSpec(t *testing.T) {
	t.Parallel()
	checktest.SpecTest(t, spec)
}

func TestSuccess(t *testing.T) {
	t.Parallel()

	checktest.CheckTest{
		Request: &checktest.RequestSpec{
			Files: &checktest.ProtoFileSpec{
				DirPaths:  []string{"testdata/success"},
				FilePaths: []string{"library.proto", "shared.proto"},
			},
		},
		Spec: spec,
	}.Run(t)
}

func TestFailure(t *testing.T) {
	t.Parallel()

	checktest.CheckTest{
		Request: &checktest.RequestSpec{
			Files: &checktest.ProtoFileSpec{
				DirPaths:  []string{"testdata/failure"},
				FilePaths: []string{"library.proto", "shared.proto"},
			},
		},
		Spec: spec,
		ExpectedAnnotations: []checktest.ExpectedAnnotation{
			{
				RuleID:  atomicUpdateRuleID,
				Message: "atomic_update on Book.tags has no effect: it is a repeated field, and update_mask paths can't name anything below a repeated field",
				FileLocation: &checktest.ExpectedFileLocation{
					FileName:    "library.proto",
					StartLine:   17,
					StartColumn: 4,
					EndLine:     17,
					EndColumn:   74,
				},
			},
			{
				RuleID:  atomicUpdateRuleID,
				Message: "atomic_update on Book.tags_by_name has no effect: it is a map field, and update_mask paths can't name anything below a map",
				FileLocation: &checktest.ExpectedFileLocation{
					FileName:    "library.proto",
					StartLine:   18,
					StartColumn: 4,
					EndLine:     18,
					EndColumn:   86,
				},
			},
			{
				RuleID:  atomicUpdateRuleID,
				Message: "atomic_update on Book.title has no effect: it is a scalar field, so there are no subfields to restrict; set it only on message fields",
				FileLocation: &checktest.ExpectedFileLocation{
					FileName:    "library.proto",
					StartLine:   19,
					StartColumn: 4,
					EndLine:     19,
					EndColumn:   69,
				},
			},
			{
				RuleID:  atomicUpdateRuleID,
				Message: "atomic_update on Book.created_by has no effect: the field is OUTPUT_ONLY, so update_mask paths never name it",
				FileLocation: &checktest.ExpectedFileLocation{
					FileName:    "library.proto",
					StartLine:   20,
					StartColumn: 4,
					EndLine:     23,
					EndColumn:   6,
				},
			},
			{
				RuleID:  atomicUpdateRuleID,
				Message: "atomic_update on Tag.origin has no effect: Tag is not reachable from any update_mask resource",
				FileLocation: &checktest.ExpectedFileLocation{
					FileName:    "library.proto",
					StartLine:   34,
					StartColumn: 4,
					EndLine:     34,
					EndColumn:   78,
				},
			},
			{
				RuleID:  atomicUpdateRuleID,
				Message: "atomic_update on Report.Section.location has no effect: Report.Section is not reachable from any update_mask resource",
				FileLocation: &checktest.ExpectedFileLocation{
					FileName:    "library.proto",
					StartLine:   40,
					StartColumn: 8,
					EndLine:     40,
					EndColumn:   84,
				},
			},
			{
				RuleID:  atomicUpdateRuleID,
				Message: "atomic_update on Report.section has no effect: Report is not reachable from any update_mask resource",
				FileLocation: &checktest.ExpectedFileLocation{
					FileName:    "library.proto",
					StartLine:   42,
					StartColumn: 4,
					EndLine:     42,
					EndColumn:   72,
				},
			},
		},
	}.Run(t)
}
