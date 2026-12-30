package telegram

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// goldenText fixes the trailing newline so golden files have no blank line at EOF.
func goldenText(s string) string {
	return strings.TrimRight(s, "\n") + "\n"
}

var updateRichGolden = flag.Bool("update-rich-golden", false, "rewrite the rich sample golden files")

// TestRichSamplesMatchGolden renders each reference sample twice: the classic HTML from
// MarkdownToHTML and the rich HTML. Both are compared with golden files.
func TestRichSamplesMatchGolden(t *testing.T) {
	for _, name := range []string{"comparison-table", "step-list-code", "long-collapsible", "usage", "daily-agenda", "spacing"} {
		t.Run(name, func(t *testing.T) {
			src, err := os.ReadFile(filepath.Join("testdata", "rich", name+".md"))
			if err != nil {
				t.Fatal(err)
			}
			doc, ok := richMarkdownToHTML(string(src))
			if !ok {
				t.Fatalf("sample %s refused by the rich renderer", name)
			}
			outputs := map[string]string{
				name + ".classic.html": goldenText(MarkdownToHTML(string(src))),
				name + ".rich.html":    goldenText(doc.HTML),
			}
			for file, got := range outputs {
				golden := filepath.Join("testdata", "rich", file)
				if *updateRichGolden {
					if err := os.WriteFile(golden, []byte(got), 0o600); err != nil {
						t.Fatal(err)
					}
					continue
				}
				want, err := os.ReadFile(golden)
				if err != nil {
					t.Fatalf("golden %s: %v (run with -update-rich-golden)", file, err)
				}
				if string(want) != got {
					t.Errorf("%s differs from golden:\n%s", file, got)
				}
			}
		})
	}
}
