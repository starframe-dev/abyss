package css

import (
	"testing"

	"github.com/starframe-dev/abyss/internal/features/dom"
)

func colorOf(t *testing.T, doc *dom.Node, styles map[*dom.Node]ComputedStyle, selector string) Color {
	t.Helper()
	node := doc.QuerySelector(selector)
	if node == nil {
		t.Fatalf("no node for %q", selector)
	}
	return styles[node].Color
}

var (
	red  = Color{R: 255, IsSet: true}
	blue = Color{B: 255, IsSet: true}
)

func TestStyleAfterLinkWinsAtEqualSpecificity(t *testing.T) {
	InvalidateCache()
	doc := dom.Parse(`<html><head><link rel="stylesheet" href="a.css"><style>p{color:#0000ff}</style></head><body><p>x</p></body></html>`)
	styles := ComputeWithExternal(doc, []string{`p{color:#ff0000}`})
	if got := colorOf(t, doc, styles, "p"); got != blue {
		t.Fatalf("later <style> must beat earlier <link>: got %+v", got)
	}
}

func TestLinkAfterStyleWinsAtEqualSpecificity(t *testing.T) {
	InvalidateCache()
	doc := dom.Parse(`<html><head><style>p{color:#0000ff}</style><link rel="stylesheet" href="a.css"></head><body><p>x</p></body></html>`)
	styles := ComputeWithExternal(doc, []string{`p{color:#ff0000}`})
	if got := colorOf(t, doc, styles, "p"); got != red {
		t.Fatalf("later <link> must beat earlier <style>: got %+v", got)
	}
}

func TestInterleavedSheetsKeepDocumentOrder(t *testing.T) {
	InvalidateCache()
	doc := dom.Parse(`<html><head>` +
		`<link rel="stylesheet" href="1.css">` +
		`<style>p{color:#0000ff}</style>` +
		`<link rel="stylesheet" href="2.css">` +
		`</head><body><p>x</p></body></html>`)
	styles := ComputeWithExternal(doc, []string{`p{color:#00ff00}`, `p{color:#ff0000}`})
	if got := colorOf(t, doc, styles, "p"); got != red {
		t.Fatalf("last link must win: got %+v", got)
	}
}

func TestFailedExternalSheetKeepsLaterSheetsInPlace(t *testing.T) {
	InvalidateCache()
	// The first link failed to load (empty entry); the remaining sheets must
	// still be attributed to their own links, not shifted onto the first one.
	doc := dom.Parse(`<html><head>` +
		`<link rel="stylesheet" href="bad.css">` +
		`<style>p{color:#0000ff}</style>` +
		`<link rel="stylesheet" href="good.css">` +
		`</head><body><p>x</p></body></html>`)
	styles := ComputeWithExternal(doc, []string{``, `p{color:#ff0000}`})
	if got := colorOf(t, doc, styles, "p"); got != red {
		t.Fatalf("good.css comes after <style> and must win: got %+v", got)
	}
	InvalidateCache()
	doc = dom.Parse(`<html><head>` +
		`<link rel="stylesheet" href="good.css">` +
		`<style>p{color:#0000ff}</style>` +
		`<link rel="stylesheet" href="bad.css">` +
		`</head><body><p>x</p></body></html>`)
	styles = ComputeWithExternal(doc, []string{`p{color:#ff0000}`, ``})
	if got := colorOf(t, doc, styles, "p"); got != blue {
		t.Fatalf("<style> follows good.css and must win: got %+v", got)
	}
}

func TestSpecificityAndImportantStillBeatSourceOrder(t *testing.T) {
	InvalidateCache()
	doc := dom.Parse(`<html><head>` +
		`<link rel="stylesheet" href="a.css">` +
		`<style>p{color:#0000ff}</style>` +
		`</head><body><p class="k">x</p></body></html>`)
	styles := ComputeWithExternal(doc, []string{`p.k{color:#ff0000}`})
	if got := colorOf(t, doc, styles, "p"); got != red {
		t.Fatalf("higher specificity must win regardless of order: got %+v", got)
	}
	InvalidateCache()
	styles = ComputeWithExternal(doc, []string{`p{color:#ff0000 !important}`})
	if got := colorOf(t, doc, styles, "p"); got != red {
		t.Fatalf("!important must win regardless of order: got %+v", got)
	}
}

func TestMediaOnStyleAndExternalSheetsRespectsSourceOrder(t *testing.T) {
	InvalidateCache()
	doc := dom.Parse(`<html><head>` +
		`<link rel="stylesheet" href="a.css" media="print">` +
		`<style media="screen">p{color:#0000ff}</style>` +
		`</head><body><p>x</p></body></html>`)
	// The fetcher already wraps linked sheets in their @media block.
	styles := ComputeWithExternalAtWidth(doc, []string{`@media print { p{color:#ff0000} }`}, 800)
	if got := colorOf(t, doc, styles, "p"); got != blue {
		t.Fatalf("print-only link must not apply on screen: got %+v", got)
	}
}

func TestExtraExternalSheetsStillApplyAfterDocumentSheets(t *testing.T) {
	InvalidateCache()
	doc := dom.Parse(`<html><head><style>p{color:#0000ff}</style></head><body><p>x</p></body></html>`)
	styles := ComputeWithExternal(doc, []string{`p{color:#ff0000}`})
	if got := colorOf(t, doc, styles, "p"); got != red {
		t.Fatalf("sheets without a link keep the legacy trailing order: got %+v", got)
	}
}

func TestRepeatedComputeKeepsRulesAndOrder(t *testing.T) {
	InvalidateCache()
	doc := dom.Parse(`<html><head><style>p{color:#0000ff}</style><link rel="stylesheet" href="a.css"></head><body><p>x</p></body></html>`)
	external := []string{`p{color:#ff0000}`}
	for i := 0; i < 3; i++ {
		styles := ComputeWithExternalAtWidth(doc, external, 800)
		if got := colorOf(t, doc, styles, "p"); got != red {
			t.Fatalf("pass %d: got %+v", i, got)
		}
	}
}
