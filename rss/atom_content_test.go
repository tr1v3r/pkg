package rss

import (
	"encoding/json"
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestAtomInlineContentXML(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		requests.Add(1)
	}))
	defer server.Close()
	const div = `<div xmlns="http://www.w3.org/1999/xhtml">`
	const body = div + `<p>A &amp; B &lt;b&gt; &amp;lt; <a href="/?x=1&amp;y=2">link</a></p></div>`
	const brief = div + "<em>brief</em></div>"
	const summary = `<summary type="xhtml"><x:div><x:em>brief</x:em></x:div></summary>`
	const start = `<summary>brief</summary><content type="xhtml"><x:div>`
	const end = `</x:div></content>`
	const binary = `<content type="image/png">YWJj</content>`
	src := `<content type="text/html" src="` + server.URL + `"/>`
	for _, tt := range []struct {
		name, entry, wantSummary, wantText, wantHTML string
	}{
		{"xhtml body", "<summary>short</summary><content type=\"xhtml\">\n" + body + "\n</content>", "short", "", body},
		{"prefixed xhtml summary", summary, brief, "", brief},
		{"text before xhtml summary", summary + `<content>real &amp; &lt;b&gt;</content>`, brief, "real & <b>", ""},
		{"xhtml media type", `<content type="application/xhtml+xml"><x:p>body</x:p></content>`, "", "", `<p xmlns="http://www.w3.org/1999/xhtml">body</p>`},
		{"mixed namespaces", `<content type="xhtml"><x:div><svg xmlns="http://www.w3.org/2000/svg"><title>icon</title></svg><x:p xml:lang="en">text</x:p></x:div></content>`,
			"", "", div + `<svg xmlns="http://www.w3.org/2000/svg"><title>icon</title></svg><p xml:lang="en">text</p></div>`},
		{"whitespace", "<content type=\"xhtml\">\n </content><summary>brief</summary>", "brief", "brief", ""},
		{"empty div", `<content type="xhtml"><x:div/></content><summary>brief</summary>`, "brief", "brief", ""},
		{"blank nested div", `<content type="xhtml"><x:div><x:p> &#xA0; </x:p></x:div></content>` + summary, brief, "", brief},
		{"blank summary", `<summary type="xhtml"><x:div>  </x:div></summary>`, "", "Title", ""},
		{"empty body without summary", `<content type="xhtml"><x:div> </x:div></content>`, "", "Title", ""},
		{"hidden input", start + `<x:input type="hidden"/>` + end, "brief", "brief", ""},
		{"mixed case hidden input", start + `<x:INPUT TYPE=" HiDdEn "/>` + end, "brief", "brief", ""},
		{"foreign image", start + `<img xmlns="urn:custom" src="a"/>` + end, "brief", "brief", ""},
		{"prefixed foreign image", start + `<z:img xmlns:z="urn:custom"/>` + end, "brief", "brief", ""},
		{"hidden summary", `<summary type="xhtml"><x:div><x:input type="HIDDEN"/></x:div></summary>`, "", "Title", ""},
		{"visible input", start + `<x:input type="text"/>` + end, "brief", "", div + `<input type="text"></div>`},
		{"foreign type attribute", start + `<x:input xmlns:f="https://example.org/custom" f:type="hidden"/>` + end,
			"brief", "", div + `<input xmlns:custom="https://example.org/custom" custom:type="hidden"></div>`},
		{"hidden then image", start + `<x:input type="hidden"/><x:img src="photo"/>` + end,
			"brief", "", div + `<input type="hidden"><img src="photo"></div>`},
		{"uppercase image", start + `<x:IMG src="photo"/>` + end, "brief", "", div + `<IMG src="photo"></div>`},
		{"mixed input and text", start + `<x:input type="hidden"/>A<x:BR/>B` + end, "brief", "", div + `<input type="hidden">A<BR>B</div>`},
		{"foreign then real image", start + `<img xmlns="urn:custom"/><x:img src="a"/>` + end,
			"brief", "", div + `<img xmlns="urn:custom"></img><img src="a"></div>`},
		{"hidden subtree", start + `<x:p hidden="hidden"><x:img src="photo"/>text</x:p>` + end, "brief", "brief", ""},
		{"hidden then visible", start + `<x:p hidden="">text</x:p>visible` + end, "brief", "", div + `<p hidden="">text</p>visible</div>`},
		{"non-rendered markup", start + `<x:style>p{}</x:style><x:template>text</x:template>` + end, "brief", "brief", ""},
		{"SVG image", start + `<svg xmlns="http://www.w3.org/2000/svg"><path d="M0 0"/></svg>` + end,
			"brief", "", div + `<svg xmlns="http://www.w3.org/2000/svg"><path d="M0 0"></path></svg></div>`},
		{"image alone", `<summary>brief</summary><content type="xhtml"><x:div><x:img src="a&amp;b"/></x:div></content>`,
			"brief", "", div + `<img src="a&amp;b"></div>`},
		{"mixed void and normal", `<content type="xhtml"><x:div>A<x:br/>B<x:hr/><x:span/><x:img src="pic"/>C &lt;/br&gt;</x:div></content>`,
			"", "", div + `A<br>B<hr><span></span><img src="pic">C &lt;/br&gt;</div>`},
		{"foreign br", `<content type="xhtml"><x:div><br xmlns="urn:example">keep</br><x:br/>B</x:div></content>`,
			"", "", div + `<br xmlns="urn:example">keep</br><br>B</div>`},
		{"image summary", `<summary type="xhtml"><x:div><x:img src="a"/></x:div></summary>`,
			div + `<img src="a"></div>`, "", div + `<img src="a"></div>`},
		{"binary", binary + "<summary>brief</summary>", "brief", "brief", ""},
		{"binary without summary", binary, "", "Title", ""},
		{"external html", src + `<summary type="html">&lt;i&gt;A &amp;amp; B&lt;/i&gt;</summary>`, "<i>A &amp; B</i>", "", "<i>A &amp; B</i>"},
		{"external xhtml", src + summary, brief, "", brief},
		{"external text", src + "<summary>A &lt;b&gt;</summary>", "A <b>", "A <b>", ""},
		{"external without summary", src, "", "Title", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f, err := ParseAtom([]byte(`<feed xmlns="http://www.w3.org/2005/Atom" xmlns:x="http://www.w3.org/1999/xhtml"><entry><id>1</id><title>Title</title>` + tt.entry + "</entry></feed>"))
			if err != nil {
				t.Fatal(err)
			}
			data, err := json.Marshal(f.ToJSONFeed())
			if err != nil {
				t.Fatal(err)
			}
			jf, err := ParseJSONFeed(data)
			if err != nil {
				t.Fatal(err)
			}
			item := jf.Items[0]
			assertEqual(t, "summary", item.Summary, tt.wantSummary)
			assertEqual(t, "content_text", item.ContentText, tt.wantText)
			assertEqual(t, "content_html", item.ContentHTML, tt.wantHTML)

			wire, err := xml.Marshal(f)
			if err != nil {
				t.Fatal(err)
			}
			roundTrip, err := ParseAtom(wire)
			if err != nil {
				t.Fatal(err)
			}
			assertEqual(t, "round trip content", roundTrip.Entries[0].Content, f.Entries[0].Content)
			assertEqual(t, "round trip summary", roundTrip.Entries[0].Summary, f.Entries[0].Summary)
		})
	}
	assertEqual(t, "external requests", requests.Load(), int32(0))
}

func TestAtomNoDisplayableText(t *testing.T) {
	feed, err := ParseAtom([]byte(`<feed><entry><id>1</id><content type="application/octet-stream">YWJj</content></entry></feed>`))
	if err != nil {
		t.Fatal(err)
	}
	assertEqual(t, "metadata only", feed.ToJSONFeed().Items[0], JSONFeedItem{ID: "1"})
}

func TestAtomMalformedXHTML(t *testing.T) {
	if _, err := ParseAtom([]byte(`<feed><entry><summary type="xhtml"><div></summary></entry></feed>`)); err == nil {
		t.Fatal("accepted unclosed XHTML div")
	}
	if _, err := xml.Marshal(AtomText{Type: "xhtml", Body: "</content><entry/>"}); err == nil {
		t.Fatal("accepted unmatched XHTML end tag")
	}
}
