package kue

import "path"

var ExportParsePattern = parsePatterns

// ExportPatternMatch mirrors the matching semantics used by sendPath in
// kue.go: a nil pattern list matches everything, otherwise any pattern
// matching is enough.
func ExportPatternMatch(ptns []string, v string) bool {
	if ptns == nil {
		return true
	}
	for _, ptn := range ptns {
		if m, _ := path.Match(ptn, v); m {
			return true
		}
	}
	return false
}
