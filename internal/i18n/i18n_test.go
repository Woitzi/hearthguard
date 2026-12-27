package i18n

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestCatalog: every text in the program has a German translation, no translation is left
// over, and the placeholders (%s, %d …) match.
func TestCatalog(t *testing.T) {
	used := map[string]bool{}
	err := filepath.WalkDir("../..", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
			return err
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			c, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			if s, ok := c.Fun.(*ast.SelectorExpr); !ok || s.Sel.Name != "T" || len(c.Args) != 1 {
				return true
			} else if x, ok := s.X.(*ast.Ident); !ok || x.Name != "i18n" {
				return true
			}
			lit, ok := c.Args[0].(*ast.BasicLit)
			if !ok {
				t.Errorf("%s: i18n.T needs a plain text", path)
				return true
			}
			s, _ := strconv.Unquote(lit.Value)
			used[s] = true
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(used) < 200 {
		t.Fatalf("only %d texts found", len(used))
	}
	for s := range used {
		if _, ok := de[s]; !ok {
			t.Errorf("no German text for %q", s)
		}
	}
	verbs := regexp.MustCompile(`%[-+0-9.]*[a-zA-Z%]`)
	for en, german := range de {
		if !used[en] {
			t.Errorf("not used any more: %q", en)
		}
		if a, b := verbs.FindAllString(en, -1), verbs.FindAllString(german, -1); !slices.Equal(a, b) {
			t.Errorf("placeholders differ: %q %v / %q %v", en, a, german, b)
		}
	}
}

func TestDetect(t *testing.T) {
	dir := t.TempDir()
	conf, setting := filepath.Join(dir, "locale.conf"), filepath.Join(dir, "language")
	os.WriteFile(conf, []byte("# x\nLANG=\"de_AT.UTF-8\"\n"), 0o644)
	os.WriteFile(setting, []byte("de\n"), 0o644)
	none := filepath.Join(dir, "none")
	for _, c := range []struct {
		env           map[string]string
		setting, conf string
		want          string
	}{
		{map[string]string{"LANG": "de_DE.UTF-8"}, none, none, "de"},
		{map[string]string{"LANG": "fr_FR.UTF-8"}, none, conf, "en"},
		{map[string]string{"LANG": "de_DE.UTF-8", "LC_ALL": "C"}, none, none, "en"},
		{map[string]string{"LANG": "en_US.UTF-8"}, setting, none, "de"},
		{map[string]string{"HEARTHGUARD_LANG": "en", "LANG": "de_DE.UTF-8"}, setting, none, "en"},
		{map[string]string{"LANG": "en_US.UTF-8", "LANGUAGE": "de:en_US"}, none, none, "de"},
		{map[string]string{"LANG": "de_DE.UTF-8", "LANGUAGE": "en_US"}, none, none, "en"},
		{map[string]string{"LANG": "C.UTF-8", "LANGUAGE": "de"}, none, none, "en"},
		{nil, none, conf, "de"},
		{nil, none, none, "en"},
	} {
		if got := detect(func(k string) string { return c.env[k] }, c.setting, c.conf); got != c.want {
			t.Errorf("%+v: %s", c, got)
		}
	}
}

func TestSetting(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, l := range []string{"de", "en", Auto, Auto} {
		if err := SaveSetting(l); err != nil || Setting() != l {
			t.Fatalf("%s: %v %s", l, err, Setting())
		}
	}
}
