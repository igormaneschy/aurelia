package telegram

import (
	"regexp"
	"strings"
	"testing"
)

// Telegram's Rich HTML style: a source newline does not break a line; <br> does.
var richPreBlock = regexp.MustCompile(`(?s)<pre>.*?</pre>`)

func TestRichSoftAndHardBreaksUseBR(t *testing.T) {
	doc, ok := richMarkdownToHTML("linha um\nlinha dois  \nlinha três")
	const want = "<p>linha um<br>linha dois<br>linha três</p>"
	if !ok || doc.HTML != want {
		t.Fatalf("breaks: ok=%v html=%q want %q", ok, doc.HTML, want)
	}
}

func TestRichListItemsHaveNoNewlineBeforeClose(t *testing.T) {
	doc, ok := richMarkdownToHTML("- um\n- dois\n  continua")
	const want = "<ul><li>um</li><li>dois<br>continua</li></ul>"
	if !ok || doc.HTML != want {
		t.Fatalf("list: ok=%v html=%q want %q", ok, doc.HTML, want)
	}
}

func TestRichNewlinesOnlyInsidePre(t *testing.T) {
	md := "# T\n\ntexto\nmais\n\n> citação\n> segunda\n\n- a\n- b\n\n1. x\n\n" +
		"| a | b |\n|-|-|\n| 1 | 2 |\n\n---\n\n<details>\n<summary>R</summary>\n\ntexto\n\n</details>\n\n" +
		"```go\nx\n```\n"
	doc, ok := richMarkdownToHTML(md)
	if !ok {
		t.Fatal("document refused")
	}
	if outside := richPreBlock.ReplaceAllString(doc.HTML, ""); strings.Contains(outside, "\n") {
		t.Fatalf("newline outside pre/code: %q", outside)
	}
}

func TestRichRawBlockNewlinesBecomeBreaks(t *testing.T) {
	doc, ok := richMarkdownToHTML("<div>\nalfa\nbeta\n</div>")
	const want = "&lt;div&gt;<br>alfa<br>beta<br>&lt;/div&gt;"
	if !ok || doc.HTML != want {
		t.Fatalf("raw block: ok=%v html=%q want %q", ok, doc.HTML, want)
	}
}

func TestRichDetailsBlockHasNoStrayBreaks(t *testing.T) {
	doc, ok := richMarkdownToHTML("<details>\n<summary>R</summary>\n\ntexto\n\n</details>")
	if !ok || !strings.HasPrefix(doc.HTML, "<details><summary>R</summary>") {
		t.Fatalf("details: ok=%v html=%q", ok, doc.HTML)
	}
}
