package browser

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/starframe-dev/abyss/internal/features/css"
	"github.com/starframe-dev/abyss/internal/features/dom"
)

func sheetServer(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/red.css":
			_, _ = w.Write([]byte("p{color:#ff0000}"))
		case "/blue.css":
			_, _ = w.Write([]byte("p{color:#0000ff}"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func TestFetchExternalCSSKeepsOnePositionPerLink(t *testing.T) {
	server := sheetServer(t)
	doc := dom.Parse(`<link rel="stylesheet" href="/missing.css">` +
		`<link rel="stylesheet" href="/red.css">` +
		`<link rel="stylesheet" href="/red.css">` +
		`<link rel="stylesheet" href="/blue.css">`)
	got := fetchExternalCSS(doc, server.URL)
	want := []string{"", "p{color:#ff0000}", "p{color:#ff0000}", "p{color:#0000ff}"}
	if len(got) != len(want) {
		t.Fatalf("len = %d, want %d: %#v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("sheet %d = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestFetchedSheetsCascadeInDocumentOrder(t *testing.T) {
	server := sheetServer(t)
	cases := []struct {
		name string
		html string
		want css.Color
	}{
		{
			name: "style after link wins",
			html: `<head><link rel="stylesheet" href="/red.css"><style>p{color:#0000ff}</style></head><body><p>x</p></body>`,
			want: css.Color{B: 255, IsSet: true},
		},
		{
			name: "link after style wins",
			html: `<head><style>p{color:#0000ff}</style><link rel="stylesheet" href="/red.css"></head><body><p>x</p></body>`,
			want: css.Color{R: 255, IsSet: true},
		},
		{
			name: "failed first link does not shift later sheets",
			html: `<head><link rel="stylesheet" href="/missing.css"><style>p{color:#0000ff}</style><link rel="stylesheet" href="/red.css"></head><body><p>x</p></body>`,
			want: css.Color{R: 255, IsSet: true},
		},
		{
			name: "repeated link reapplies at its later position",
			html: `<head><link rel="stylesheet" href="/red.css"><style>p{color:#0000ff}</style><link rel="stylesheet" href="/red.css"></head><body><p>x</p></body>`,
			want: css.Color{R: 255, IsSet: true},
		},
		{
			name: "print-only link is ignored on screen",
			html: `<head><link rel="stylesheet" href="/red.css" media="print"><style>p{color:#0000ff}</style></head><body><p>x</p></body>`,
			want: css.Color{B: 255, IsSet: true},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			css.InvalidateCache()
			doc := dom.Parse(tc.html)
			external := fetchExternalCSS(doc, server.URL)
			styles := css.ComputeWithExternalAtWidth(doc, external, 800)
			if got := styles[doc.QuerySelector("p")].Color; got != tc.want {
				t.Fatalf("color = %+v, want %+v", got, tc.want)
			}
			// A re-render reuses the stored sheets and must give the same cascade.
			css.InvalidateCache()
			styles = css.ComputeWithExternalAtWidth(doc, external, 800)
			if got := styles[doc.QuerySelector("p")].Color; got != tc.want {
				t.Fatalf("after re-render color = %+v, want %+v", got, tc.want)
			}
		})
	}
}
