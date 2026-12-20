package kue_test

import (
	"github.com/secondarykey/kue"
	"testing"
)

func TestPattern(t *testing.T) {
	matchPattern(t, "*", "test.txt", true)
	matchPattern(t, "*", "test.go", true)
	matchPattern(t, "", "test.txt", true)
	matchPattern(t, "*.txt", "test.txt", true)
	matchPattern(t, "*.txt", "test.go", false)
	matchPattern(t, "*.txt", "test.txta", false)
	matchPattern(t, "*.txt*", "test.txta", true)

	matchPattern(t, "aaa.*", "aaa.go", true)
	matchPattern(t, "aaa.*", "aaa.text", true)
	matchPattern(t, "aaa.*", "aab.text", false)

	matchPattern(t, "aaa*bbb", "aaabbb", true)
	matchPattern(t, "aaa*bbb", "aaabbbc", false)
	matchPattern(t, "aaa*bbb", "aaaaacccbbbb", true)

}

func matchPattern(t *testing.T, ptn string, v string, wont bool) {
	p := kue.ExportParsePattern(ptn)
	got := kue.ExportPatternMatch(p, v)
	if got != wont {
		t.Errorf("pattern(%s) match error: %s(got %t)", ptn, v, got)
	}
}
