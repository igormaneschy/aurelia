package telegram

import (
	"fmt"
	"strings"
	"sync"
	"testing"
)

const (
	nestedListDoc  = "- **Item A**\n  - **Sub A1**\n  - **Sub A2**\n- **Item B**\n"
	orderedListDoc = "1. Primeiro\n   1. Sub primeiro\n   2. Sub segundo\n2. Segundo\n3. Terceiro\n"
	paragraphsDoc  = "Primeiro parágrafo com **destaque**.\n\nSegundo parágrafo com *ênfase*.\n"
)

func fixedMarkdownExamples() []struct{ name, input, want string } {
	return []struct{ name, input, want string }{
		{
			name:  "nested list",
			input: nestedListDoc,
			want:  "• <b>Item A</b>\n\n  • <b>Sub A1</b>\n  • <b>Sub A2</b>\n• <b>Item B</b>",
		},
		{
			name:  "ordered nested list",
			input: orderedListDoc,
			want:  "1. Primeiro\n\n  1. Sub primeiro\n  2. Sub segundo\n3. Segundo\n4. Terceiro",
		},
		{
			name:  "paragraphs",
			input: paragraphsDoc,
			want:  "Primeiro parágrafo com <b>destaque</b>.\n\nSegundo parágrafo com <i>ênfase</i>.",
		},
	}
}

func TestMarkdownToHTML_FixedExamples(t *testing.T) {
	for _, example := range fixedMarkdownExamples() {
		if got := MarkdownToHTML(example.input); got != example.want {
			t.Fatalf("%s: got %q, want %q", example.name, got, example.want)
		}
	}
}

func TestMarkdownToHTML_ParallelConversionsStayIsolated(t *testing.T) {
	examples := fixedMarkdownExamples()
	const workers = 8
	const iterations = 100
	var wg sync.WaitGroup
	failures := make(chan string, workers)
	for worker := 0; worker < workers; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for iteration := 0; iteration < iterations; iteration++ {
				example := examples[(worker+iteration)%len(examples)]
				got := MarkdownToHTML(example.input)
				if got != example.want {
					failures <- fmt.Sprintf("%s: got %q, want %q", example.name, got, example.want)
					return
				}
			}
		}(worker)
	}
	wg.Wait()
	close(failures)
	for failure := range failures {
		t.Error(failure)
	}
}

func TestMarkdownToHTML_ParallelOutputMatchesSequential(t *testing.T) {
	docs := []string{
		"## Seção\n\nIntro.\n\n- A\n  1. um\n  2. dois\n- B\n\nFim com **negrito**.\n",
		"1. Um\n   1. Sub\n2. Dois\n\nParágrafo final.\n",
	}
	expected := make([]string, len(docs))
	for i, doc := range docs {
		expected[i] = MarkdownToHTML(doc)
	}
	const workers = 8
	var wg sync.WaitGroup
	failures := make(chan string, workers)
	for worker := 0; worker < workers; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for iteration := 0; iteration < 50; iteration++ {
				index := (worker + iteration) % len(expected)
				if got := MarkdownToHTML(docs[index]); got != expected[index] {
					failures <- fmt.Sprintf("doc %d: got %q, want %q", index, got, expected[index])
					return
				}
			}
		}(worker)
	}
	wg.Wait()
	close(failures)
	for failure := range failures {
		t.Error(failure)
	}
}

var markdownBenchmarkSink string

func benchmarkMarkdown(b *testing.B, input string) {
	b.ReportAllocs()
	b.SetBytes(int64(len(input)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		markdownBenchmarkSink = MarkdownToHTML(input)
	}
}

func BenchmarkMarkdownShort(b *testing.B) {
	benchmarkMarkdown(b, "## Resumo\n\n- **Item um**\n- *Item dois*\n\nFim.")
}

func BenchmarkMarkdownLong(b *testing.B) {
	var builder strings.Builder
	builder.WriteString("## Relatório longo\n\n")
	for i := 0; i < 40; i++ {
		fmt.Fprintf(&builder, "Parágrafo %d com **destaque**, *ênfase* e `código`.\n\n", i)
		fmt.Fprintf(&builder, "1. Primeiro item %d\n   1. Subitem a\n   2. Subitem b\n2. Segundo item %d\n\n", i, i)
	}
	benchmarkMarkdown(b, builder.String())
}

func TestMarkdownToHTML_ConvertsCommonFormatting(t *testing.T) {
	md := `## Plano

- **Bold**
- *Italic*
- ~~Strike~~
- ` + "`inline code`" + `

` + "```go\nfmt.Println(\"ok\")\n```" + `

[GitHub](https://github.com)
`

	got := MarkdownToHTML(md)

	wants := []string{
		"<b>Plano</b>",
		"• <b>Bold</b>",
		"• <i>Italic</i>",
		"• <s>Strike</s>",
		"<code>inline code</code>",
		"<pre><code class=\"language-go\">",
		"<a href=\"https://github.com\">GitHub</a>",
	}

	for _, want := range wants {
		if !containsSubstring(got, want) {
			t.Fatalf("expected output to contain %q, got:\n%s", want, got)
		}
	}
}

func TestMarkdownToHTML_EscapesRawHTML(t *testing.T) {
	got := MarkdownToHTML("Use <div> tags carefully")
	if containsSubstring(got, "<div>") {
		t.Fatalf("expected raw html to be escaped, got: %s", got)
	}
	if !containsSubstring(got, "&lt;div&gt;") {
		t.Fatalf("expected escaped html, got: %s", got)
	}
}

func containsSubstring(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexOfSubstring(s, sub) >= 0)
}

func indexOfSubstring(s, sub string) int {
	for i := 0; i <= len(s)-len(sub); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

// TestMarkdownToHTML_SeparatesBlocksForLongReplies pins the readability fix:
// block elements end with a blank line so long Telegram replies stay scannable
// (Telegram collapses a single newline into a plain line break).
func TestMarkdownToHTML_SeparatesBlocksForLongReplies(t *testing.T) {
	md := "Intro paragraph.\n\n## Seção\n\nTexto com **destaque**.\n\n```go\nx := 1\n```\n\n> citação\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\nFim.\n"
	got := MarkdownToHTML(md)

	for _, want := range []string{"</b>\n\n", "</code></pre>\n\n", "</blockquote>\n\n", "</pre>\n\n"} {
		if !containsSubstring(got, want) {
			t.Fatalf("expected %q in output:\n%s", want, got)
		}
	}
	if containsSubstring(got, "\n\n\n\n") {
		t.Fatalf("excessive blank lines in output:\n%s", got)
	}
}

// TestMarkdownToHTML_NestedListsOnOwnLines pins the nested-list fix: the first
// child of a sub-list must start on its own line and never join the parent
// item's line (the previous renderer joined them, merging the whole reply into
// a run-on block so long answers lost their visual structure in Telegram).
func TestMarkdownToHTML_NestedListsOnOwnLines(t *testing.T) {
	md := "- **Item A**\n  - **Sub A1**\n  - **Sub A2**\n- **Item B**\n"
	got := MarkdownToHTML(md)

	// The bug: a parent bullet and its first child on the same line.
	if containsSubstring(got, "</b>  •") {
		t.Fatalf("nested item joined the parent line:\n%s", got)
	}
	// Each nested item must be preceded by a newline (start on its own line).
	for _, want := range []string{"\n  • <b>Sub A1</b>", "\n  • <b>Sub A2</b>"} {
		if !containsSubstring(got, want) {
			t.Fatalf("expected %q in output:\n%s", want, got)
		}
	}
	// Sibling top-level items separated by a newline.
	if !containsSubstring(got, "\n• <b>Item B</b>") {
		t.Fatalf("sibling items not separated:\n%s", got)
	}
}
