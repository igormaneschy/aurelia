package telegram

import (
	"fmt"
	"math/rand"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

func richMustRefuse(t *testing.T, md string) {
	t.Helper()
	if doc, ok := richMarkdownToHTML(md); ok {
		t.Fatalf("accepted %q as rich: %s", md, doc.HTML)
	}
}

func richMustRender(t *testing.T, md string) richDocument {
	t.Helper()
	doc, ok := richMarkdownToHTML(md)
	if !ok {
		t.Fatalf("refused %q", md)
	}
	return doc
}

// Item 1: one stack for details and summary.
func TestRichRefusesSummaryOutsideDetails(t *testing.T) {
	richMustRefuse(t, "<summary>R</summary>\n\ntexto")
}

func TestRichRefusesCrossedDetailsAndSummary(t *testing.T) {
	richMustRefuse(t, "<details><summary></details></summary>")
}

func TestRichRefusesSecondSummary(t *testing.T) {
	richMustRefuse(t, "<details>\n<summary>A</summary>\n<summary>B</summary>\n</details>")
}

func TestRichRefusesSummaryAfterContent(t *testing.T) {
	richMustRefuse(t, "<details>\n\ntexto\n\n<summary>R</summary>\n\n</details>")
}

func TestRichRefusesUnclosedDetails(t *testing.T) {
	richMustRefuse(t, "<details>\n<summary>R</summary>\n\ntexto")
}

func TestRichRefusesDetailsInsideBlockquote(t *testing.T) {
	richMustRefuse(t, "> <details>\n> <summary>R</summary>\n>\n> x\n>\n> </details>")
}

func TestRichRefusesDetailsInsideListItem(t *testing.T) {
	richMustRefuse(t, "- <details>\n  <summary>R</summary>\n\n  x\n\n  </details>")
}

func TestRichAcceptsWellFormedDetails(t *testing.T) {
	doc := richMustRender(t, "<details>\n<summary>R</summary>\n\ntexto\n\n</details>")
	if !strings.HasPrefix(doc.HTML, "<details><summary>R</summary>") {
		t.Fatalf("well-formed details changed: %s", doc.HTML)
	}
}

// Item 2: details, depth and breaks count as the page describes; hr and br count conservatively.
func TestRichCountsDetailsAsBlock(t *testing.T) {
	if doc := richMustRender(t, "<details>\n<summary>R</summary>\n\nx\n\n</details>"); doc.Blocks != 2 {
		t.Fatalf("details + paragraph must count 2 blocks, got %d", doc.Blocks)
	}
}

func TestRichDetailsLimitCountsEachSection(t *testing.T) {
	section := "<details>\n<summary>x</summary>\n\np\n\n</details>\n\n"
	richMustRender(t, strings.Repeat(section, 250))
	richMustRefuse(t, strings.Repeat(section, 251))
}

func TestRichDepthCountsNestedDetails(t *testing.T) {
	nested := func(n int) string {
		return strings.Repeat("<details>\n<summary>s</summary>\n\n", n) + "x" + strings.Repeat("\n\n</details>\n\n", n)
	}
	richMustRender(t, nested(16))
	richMustRefuse(t, nested(17))
}

func TestRichLineBreakInParagraphIsNotBlock(t *testing.T) {
	if doc := richMustRender(t, "a\nb"); doc.Blocks != 1 {
		t.Fatalf("a paragraph with a line break must count 1 block, got %d", doc.Blocks)
	}
}

func TestRichCountsRuleAsBlock(t *testing.T) {
	if doc := richMustRender(t, "a\n\n---\n\nb"); doc.Blocks != 3 {
		t.Fatalf("two paragraphs + rule must count 3 blocks, got %d", doc.Blocks)
	}
}

// Item 3: no empty anchor, heading, paragraph, list item or code block.
func TestRichLinkWithoutTextShowsURL(t *testing.T) {
	doc := richMustRender(t, "[](https://x.example/p)")
	if strings.Contains(doc.HTML, "<a") || !strings.Contains(doc.HTML, "https://x.example/p") {
		t.Fatalf("empty link must show its URL as text: %s", doc.HTML)
	}
}

func TestRichEmptyHeadingIsDropped(t *testing.T) {
	doc := richMustRender(t, "#\n\ntexto")
	if strings.Contains(doc.HTML, "<h1") || !strings.Contains(doc.HTML, "<p>texto</p>") {
		t.Fatalf("empty heading must be dropped: %s", doc.HTML)
	}
}

func TestRichEmptyListItemIsDropped(t *testing.T) {
	doc := richMustRender(t, "- \n- a")
	if strings.Contains(doc.HTML, "<li></li>") || !strings.Contains(doc.HTML, "<li>a</li>") {
		t.Fatalf("empty list item must be dropped: %s", doc.HTML)
	}
}

func TestRichEmptyCodeBlockIsDropped(t *testing.T) {
	doc := richMustRender(t, "```\n```\n\ntexto")
	if strings.Contains(doc.HTML, "<pre") || !strings.Contains(doc.HTML, "<p>texto</p>") {
		t.Fatalf("empty code block must be dropped: %s", doc.HTML)
	}
}

// Item 4: NUL and invalid UTF-8 are normalised; valid text is unchanged.
func TestRichNormalisesNULAndInvalidUTF8(t *testing.T) {
	doc := richMustRender(t, "a\x00b\xffc")
	if strings.Contains(doc.HTML, "\x00") || !utf8.ValidString(doc.HTML) {
		t.Fatalf("NUL or invalid UTF-8 reached the output: %q", doc.HTML)
	}
	if !strings.Contains(doc.HTML, "a\uFFFDb\uFFFDc") {
		t.Fatalf("normalised text missing: %q", doc.HTML)
	}
}

func TestRichKeepsValidTextUnchanged(t *testing.T) {
	const md = "Olá, ação 🎉 — 日本 “aspas”"
	if doc := richMustRender(t, md); doc.HTML != "<p>"+md+"</p>" {
		t.Fatalf("valid text changed: %q", doc.HTML)
	}
}

// Item 9: property check over permutations, with a real tag stack.
var richTagToken = regexp.MustCompile(`<(/?)([a-z][a-z0-9]*)((?: [a-zA-Z-]+(?:="[^"]*")?)*)>`)

var richVoidTags = map[string]bool{"br": true, "hr": true, "input": true}

var richEmptyForbidden = map[string]bool{"a": true, "h1": true, "h2": true, "h3": true, "h4": true,
	"h5": true, "h6": true, "p": true, "li": true, "pre": true, "code": true, "blockquote": true,
	"ul": true, "ol": true, "b": true, "i": true, "s": true}

type richOpenTag struct {
	name      string
	bodyStart int
	children  int
	summaries int
	hasText   bool
}

// richWellFormed checks the output as a browser would: a matching tag stack, only allowlisted
// tags, no empty forbidden element, and summary only as the first child of a details.
func richWellFormed(html string) error {
	var stack []richOpenTag
	pos := 0
	for _, loc := range richTagToken.FindAllStringSubmatchIndex(html, -1) {
		text := html[pos:loc[0]]
		pos = loc[1]
		closing := loc[3] > loc[2]
		name := html[loc[4]:loc[5]]
		if !richAllowedTags[name] {
			return fmt.Errorf("tag %q not allowed", name)
		}
		if len(stack) > 0 {
			parent := &stack[len(stack)-1]
			if strings.TrimSpace(text) != "" {
				parent.hasText = true
			}
			if !closing {
				if name == "summary" {
					if parent.name != "details" || parent.children > 0 || parent.hasText || parent.summaries > 0 {
						return fmt.Errorf("summary is not the first child of an open details")
					}
					parent.summaries++
				}
				parent.children++
			}
		}
		if closing {
			if len(stack) == 0 || stack[len(stack)-1].name != name {
				return fmt.Errorf("closing </%s> crosses or has no open tag", name)
			}
			open := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if richEmptyForbidden[name] && strings.TrimSpace(html[open.bodyStart:loc[0]]) == "" {
				return fmt.Errorf("empty <%s>", name)
			}
			continue
		}
		if name == "summary" && len(stack) == 0 {
			return fmt.Errorf("summary outside details")
		}
		if richVoidTags[name] {
			continue
		}
		if name == "a" && richHasOpen(stack, "a") {
			return fmt.Errorf("nested <a>")
		}
		stack = append(stack, richOpenTag{name: name, bodyStart: loc[1]})
	}
	if len(stack) != 0 {
		return fmt.Errorf("unclosed <%s>", stack[len(stack)-1].name)
	}
	return nil
}

var richPropertyFragments = []string{
	"texto", " ", "**negrito**", "*it*", "`code`", "```go\nx := \"<a>\"\n```", "# Título", "## Sub",
	"- item", "  - sub", "1. passo", "- [x] feito", "- [ ] pendente", "> citação",
	"| a | b |\n|--|--|\n| 1 | 2 |", "[link](https://x.example/p?q=1)", "[bad](javascript:alert(1))",
	"[](https://x.example/e)", "![img](https://x.example/i.png)", "<b>", "</b>",
	`<tg-button type="web_app" url="https://e">x</tg-button>`, "<script>",
	"<details>\n<summary>s</summary>\n\n", "</details>\n\n", "<details open>\n<summary>o</summary>\n\n",
	"<summary>s</summary>", "</summary>", "<details><summary></details></summary>", "<details>",
	"\n\n", "\n", "***", "---", "- \n", "#\n", "```\n```\n", "Olá 🎉 ação", "\x00", "\xff",
	"&copy;", "&lt;b&gt;", "&#39;", "&amp;", "a < b & c", "&lt;/details&gt;",
	"[![a](https://img.example/i.png)](https://x.example)", "[see <https://a.example>](https://b.example)",
	"[![](https://img.example/i.png)](https://x.example)",
}

func TestRichPropertyOutputIsWellFormed(t *testing.T) {
	rnd := rand.New(rand.NewSource(11))
	accepted := 0
	for i := 0; i < 3000; i++ {
		var b strings.Builder
		for n := 1 + rnd.Intn(14); n > 0; n-- {
			b.WriteString(richPropertyFragments[rnd.Intn(len(richPropertyFragments))])
		}
		md := b.String()
		doc, ok := richMarkdownToHTML(md)
		if !ok {
			continue
		}
		accepted++
		if err := richWellFormed(doc.HTML); err != nil {
			t.Fatalf("%v for %q: %s", err, md, doc.HTML)
		}
	}
	if accepted < 300 {
		t.Fatalf("only %d of 3000 documents rendered; the check would pass vacuously", accepted)
	}
	t.Logf("accepted %d of 3000 random documents", accepted)
}

// TestRichRefusesDetailsClosedInsideSummary: a details closed while its summary is open crosses the
// summary, even when a later, well-formed details would hide the crossing from a counter.
func TestRichRefusesDetailsClosedInsideSummary(t *testing.T) {
	richMustRefuse(t, "<details><summary></details>\n\n<details>\n<summary>b</summary>\n\nx\n\n</details>")
}

// richHasOpen reports whether an element with the name is still open.
func richHasOpen(stack []richOpenTag, name string) bool {
	for _, open := range stack {
		if open.name == name {
			return true
		}
	}
	return false
}
