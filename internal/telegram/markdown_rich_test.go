package telegram

import (
	"math/rand"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

func mustRichDoc(t *testing.T, md string) richDocument {
	t.Helper()
	doc, ok := richMarkdownToHTML(md)
	if !ok {
		t.Fatalf("richMarkdownToHTML refused a valid document: %q", md)
	}
	return doc
}

func TestRichRendererNeverEmitsModelControlledTags(t *testing.T) {
	cases := map[string]struct {
		md        string
		forbidden []string
	}{
		"raw script":      {"<script>alert(1)</script>", []string{"<script", "<tg-"}},
		"tg button":       {`<tg-button type="callback_data" data="x">ok</tg-button>`, []string{"<tg-"}},
		"web app button":  {`<tg-button type="web_app" url="https://evil.example">go</tg-button>`, []string{"<tg-", `url="https://evil`}},
		"javascript link": {"[x](javascript:alert(1))", []string{`href="javascript`}},
		"tg user link":    {"[x](tg://user?id=1)", []string{`href="tg:`, "<tg-"}},
		"image url":       {"![p](https://evil.example/x.png)", []string{"<img", "<tg-"}},
		"unclosed tags":   {"<b><i>texto", []string{"<b>", "<i>"}},
		"html in code":    {"`<b>x</b>`", []string{"<b>x"}},
		"custom emoji":    {`<tg-emoji emoji-id="1">x</tg-emoji>`, []string{"<tg-"}},
		"date tag":        {`<tg-time unix="1">x</tg-time>`, []string{"<tg-"}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			doc := mustRichDoc(t, tc.md)
			for _, bad := range tc.forbidden {
				if strings.Contains(doc.HTML, bad) {
					t.Errorf("output contains %q: %s", bad, doc.HTML)
				}
			}
		})
	}
}

func TestRichSafeLinkAndImageKeepHTTPSOnly(t *testing.T) {
	doc := mustRichDoc(t, "[ok](https://example.com/a?b=1) ![foto](https://example.com/i.png)")
	if !strings.Contains(doc.HTML, `<a href="https://example.com/a?b=1">ok</a>`) {
		t.Errorf("https link missing: %s", doc.HTML)
	}
	if !strings.Contains(doc.HTML, `<a href="https://example.com/i.png">foto</a>`) {
		t.Errorf("image must become a plain https link: %s", doc.HTML)
	}
}

// TestRichDetailsWithAttributesIsNeverEmitted: a details tag with attributes is escaped (or the
// whole render is refused), so no attribute reaches Telegram.
func TestRichDetailsWithAttributesIsNeverEmitted(t *testing.T) {
	doc, ok := richMarkdownToHTML(`<details onclick="x">a</details>`)
	if ok && (strings.Contains(doc.HTML, "onclick") || strings.Contains(doc.HTML, "<details onclick")) {
		t.Errorf("details attribute reached the output: %s", doc.HTML)
	}
}

func TestRichDetailsOnlyExactTokensAndBalanced(t *testing.T) {
	doc := mustRichDoc(t, "<details>\n<summary>Resumo</summary>\n\nTexto\n\n</details>")
	if !strings.Contains(doc.HTML, "<details>") || !strings.Contains(doc.HTML, "<summary>Resumo</summary>") {
		t.Errorf("collapsible section missing: %s", doc.HTML)
	}
	if _, ok := richMarkdownToHTML("<details>\n<summary>x</summary>"); ok {
		t.Error("unclosed details must refuse the rich render")
	}
}

func TestRichLimitsMatchTelegramBounds(t *testing.T) {
	paragraphs := func(n int) string { return strings.TrimSuffix(strings.Repeat("p\n\n", n), "\n\n") }
	if doc := mustRichDoc(t, paragraphs(500)); doc.Blocks != 500 {
		t.Errorf("500 paragraphs counted as %d blocks", doc.Blocks)
	}
	if _, ok := richMarkdownToHTML(paragraphs(501)); ok {
		t.Error("501 blocks accepted; Telegram allows 500")
	}
	if _, ok := richMarkdownToHTML(strings.Repeat("a", 33000)); ok {
		t.Error("33000 characters accepted; Telegram allows 32768")
	}
	if _, ok := richMarkdownToHTML(strings.Repeat("> ", 17) + "x"); ok {
		t.Error("17 nested quotes accepted; Telegram allows 16")
	}
	header := func(n int) string {
		cols := make([]string, n)
		for i := range cols {
			cols[i] = "c"
		}
		sep := strings.TrimSuffix(strings.Repeat("--|", n), "|")
		return "|" + strings.Join(cols, "|") + "|\n|" + sep + "|\n|" + strings.Repeat("x|", n) + "\n"
	}
	if _, ok := richMarkdownToHTML(header(21)); ok {
		t.Error("21 columns accepted; Telegram allows 20")
	}
	if doc := mustRichDoc(t, header(20)); doc.Cols != 20 {
		t.Errorf("20 columns counted as %d", doc.Cols)
	}
}

func TestRichTableRendersBorderedRowsWithAlignment(t *testing.T) {
	doc := mustRichDoc(t, "| Item | Qtd |\n|:--|--:|\n| maçã 🍎 | 2 |\n| pera | 10 |")
	for _, want := range []string{
		"<table bordered>", `<th align="left">Item</th>`, `<th align="right">Qtd</th>`,
		`<td align="left">maçã 🍎</td>`, "</table>",
	} {
		if !strings.Contains(doc.HTML, want) {
			t.Errorf("table missing %q:\n%s", want, doc.HTML)
		}
	}
}

func TestRichTaskListUsesCheckboxes(t *testing.T) {
	doc := mustRichDoc(t, "- [x] feito\n- [ ] falta")
	for _, want := range []string{`<input type="checkbox" checked>feito`, `<input type="checkbox">falta`, "<ul>"} {
		if !strings.Contains(doc.HTML, want) {
			t.Errorf("task list missing %q:\n%s", want, doc.HTML)
		}
	}
}

func TestRichHeadingsUseNumberedTags(t *testing.T) {
	doc := richMustRender(t, "# a\n\n## b\n\n### c\n\n#### d\n\n##### e\n\n###### f")
	for _, want := range []string{"<h3>a</h3>", "<h3>b</h3>", "<h4>c</h4>", "<h5>d</h5>", "<h6>e</h6>", "<h6>f</h6>"} {
		if !strings.Contains(doc.HTML, want) {
			t.Fatalf("headings wrong: missing %s in %s", want, doc.HTML)
		}
	}
}

func TestRichNestedListsKeepEveryLevel(t *testing.T) {
	doc := mustRichDoc(t, "- a\n  - b\n    - c")
	if n := strings.Count(doc.HTML, "<ul>"); n != 3 {
		t.Errorf("nested lists opened %d <ul>, want 3:\n%s", n, doc.HTML)
	}
	if doc.Depth < 3 {
		t.Errorf("depth = %d, want at least 3", doc.Depth)
	}
}

func TestRichCodeKeepsLanguageAndEscapes(t *testing.T) {
	doc := mustRichDoc(t, "```go\nfmt.Println(\"<x>\")\n```")
	if !strings.Contains(doc.HTML, `<pre><code class="language-go">`) {
		t.Errorf("language class missing:\n%s", doc.HTML)
	}
	if !strings.Contains(doc.HTML, "&lt;x&gt;") || strings.Contains(doc.HTML, "<x>") {
		t.Errorf("code not escaped:\n%s", doc.HTML)
	}
}

func TestRichPortugueseAndEmojiCountRunes(t *testing.T) {
	doc := mustRichDoc(t, "Olá, ação — ✅ 🎉")
	if !strings.Contains(doc.HTML, "Olá, ação — ✅ 🎉") {
		t.Errorf("text altered: %q", doc.HTML)
	}
	if doc.Chars != utf8.RuneCountInString(doc.HTML) {
		t.Errorf("Chars = %d, want rune count %d", doc.Chars, utf8.RuneCountInString(doc.HTML))
	}
}

var richTagPattern = regexp.MustCompile(`<(/?)([a-zA-Z][a-zA-Z0-9]*)((?:\s[^<>]*)?)>`)

var richAllowedTags = map[string]bool{
	"br": true,
	"b":  true, "i": true, "s": true, "code": true, "pre": true, "a": true,
	"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
	"p": true, "ul": true, "ol": true, "li": true, "input": true, "table": true,
	"tr": true, "th": true, "td": true, "blockquote": true, "details": true,
	"summary": true, "hr": true,
}

var richAllowedAttrs = regexp.MustCompile(`^(\s+(href="https?://[^"<>\s]+"|class="language-[a-z0-9+#.-]+"|start="[0-9]+"|align="(left|center|right)"|bordered|expandable|open|type="checkbox"|checked))*\s*$`)

// TestRichOutputHoldsOnlyAllowedTags is a deterministic property check over
// random mixes of hostile and ordinary Markdown fragments.
func TestRichOutputHoldsOnlyAllowedTags(t *testing.T) {
	fragments := []string{
		"texto", " ", "**negrito**", "*it*", "`code`", "```go\nx := \"<a>\"\n```", "# Título", "## Sub",
		"- item", "  - sub", "1. passo", "- [x] feito", "- [ ] pendente", "> citação",
		"| a | b |\n|--|--|\n| 1 | 2 |", "[link](https://x.example/p?q=1)", "[bad](javascript:alert(1))",
		"[tg](tg://user?id=5)", "![img](https://x.example/i.png)", "<b>", "</b>",
		`<tg-button type="web_app" url="https://e">x</tg-button>`, "<script>", "<details>", "</details>",
		"<summary>s</summary>", "<details open>", "***", "---", "Olá 🎉 ação", "\n\n", "\n",
		`<a href="javascript:x">y</a>`, "&amp;", "a < b & c",
	}
	rnd := rand.New(rand.NewSource(7))
	accepted := 0
	for i := 0; i < 2000; i++ {
		var b strings.Builder
		for n := 1 + rnd.Intn(14); n > 0; n-- {
			b.WriteString(fragments[rnd.Intn(len(fragments))])
		}
		md := b.String()
		doc, ok := richMarkdownToHTML(md)
		if !ok {
			continue
		}
		accepted++
		matches := richTagPattern.FindAllStringSubmatch(doc.HTML, -1)
		if strings.Count(doc.HTML, "<") != len(matches) {
			t.Fatalf("raw '<' outside an allowed tag for %q: %s", md, doc.HTML)
		}
		for _, m := range matches {
			if !richAllowedTags[strings.ToLower(m[2])] {
				t.Fatalf("tag %q not allowed for %q: %s", m[2], md, doc.HTML)
			}
			if !richAllowedAttrs.MatchString(m[3]) {
				t.Fatalf("attributes %q not allowed for %q: %s", m[3], md, doc.HTML)
			}
		}
	}
	t.Logf("accepted %d of 2000 random documents", accepted)
	if accepted < 1000 {
		t.Fatalf("only %d of 2000 documents rendered; the property check would pass vacuously", accepted)
	}
}
