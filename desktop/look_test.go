package main

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// A missing symbol would only be an empty place.
func TestSymbols(t *testing.T) {
	for name, s := range symbols {
		if glyphs[s[0]] == "" {
			t.Errorf("%s: there is no glyph %q", name, s[0])
		}
	}
	files, _ := filepath.Glob("*.go")
	for _, f := range files {
		text, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range regexp.MustCompile(`(?:tileLabel|tilePicture|tileIcon|iconOf|tintedIcon|glyph|[bB]utton|menuItem|clickable|open|action|danger|toggle|more|add|act)\((?:menu, |s, sec\w+, )?"([a-z]+-[a-z-]+|folder|computer|configure|checkmark|documentinfo|download)"`).FindAllStringSubmatch(string(text), -1) {
			if _, ok := symbols[m[1]]; !ok {
				t.Errorf("%s: no symbol for %q", f, m[1])
			}
		}
	}
}
