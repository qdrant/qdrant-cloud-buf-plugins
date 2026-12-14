package main

import (
	"testing"

	"buf.build/go/bufplugin/check/checktest"
)

const noEffectReason = "no update_mask path can name a field of this type (it is only used in repeated, map or OUTPUT_ONLY fields, below another atomic message, or outside any update_mask resource)"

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
				Message: "atomic_update on Tag has no effect: " + noEffectReason,
				FileLocation: &checktest.ExpectedFileLocation{
					FileName:    "library.proto",
					StartLine:   35,
					StartColumn: 0,
					EndLine:     38,
					EndColumn:   1,
				},
			},
			{
				RuleID:  atomicUpdateRuleID,
				Message: "atomic_update on Label has no effect: " + noEffectReason,
				FileLocation: &checktest.ExpectedFileLocation{
					FileName:    "library.proto",
					StartLine:   41,
					StartColumn: 0,
					EndLine:     44,
					EndColumn:   1,
				},
			},
			{
				RuleID:  atomicUpdateRuleID,
				Message: "atomic_update on Stats has no effect: " + noEffectReason,
				FileLocation: &checktest.ExpectedFileLocation{
					FileName:    "library.proto",
					StartLine:   47,
					StartColumn: 0,
					EndLine:     50,
					EndColumn:   1,
				},
			},
			{
				RuleID:  atomicUpdateRuleID,
				Message: "atomic_update on Shelf has no effect: " + noEffectReason,
				FileLocation: &checktest.ExpectedFileLocation{
					FileName:    "library.proto",
					StartLine:   53,
					StartColumn: 0,
					EndLine:     56,
					EndColumn:   1,
				},
			},
			{
				RuleID:  atomicUpdateRuleID,
				Message: "atomic_update on Report has no effect: " + noEffectReason,
				FileLocation: &checktest.ExpectedFileLocation{
					FileName:    "library.proto",
					StartLine:   59,
					StartColumn: 0,
					EndLine:     62,
					EndColumn:   1,
				},
			},
			{
				RuleID:  atomicUpdateRuleID,
				Message: "atomic_update on Address has no effect: " + noEffectReason,
				FileLocation: &checktest.ExpectedFileLocation{
					FileName:    "shared.proto",
					StartLine:   7,
					StartColumn: 0,
					EndLine:     10,
					EndColumn:   1,
				},
			},
		},
	}.Run(t)
}
