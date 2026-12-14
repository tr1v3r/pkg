package rss

import (
	"encoding/xml"
	"io"
	"strings"
)

func (t AtomText) mediaType() string {
	kind, _, _ := strings.Cut(t.Type, ";")
	return strings.ToLower(strings.TrimSpace(kind))
}

func isXHTML(kind string) bool {
	return kind == "xhtml" || kind == "application/xhtml+xml"
}

// UnmarshalXML keeps nested XHTML as markup. For text and HTML the XML
// decoder already converts character references to their intended values.
func (t *AtomText) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	*t = AtomText{}
	for _, a := range start.Attr {
		if a.Name.Space != "" {
			continue
		}
		switch a.Name.Local {
		case "type":
			t.Type = a.Value
		case "src":
			t.Src = a.Value
		}
	}
	if !isXHTML(t.mediaType()) {
		return d.DecodeElement(&t.Body, &start)
	}
	var b strings.Builder
	enc := xml.NewEncoder(&b)
	if err := copyXHTML(enc, d, false); err != nil {
		return err
	}
	if err := enc.Close(); err != nil {
		return err
	}
	t.Body = strings.TrimSpace(b.String())
	return nil
}

// MarshalXML writes parsed XHTML as elements, not escaped character data.
// Tokenize the fragment so caller-supplied markup cannot close the parent.
func (t AtomText) MarshalXML(enc *xml.Encoder, start xml.StartElement) error {
	if !isXHTML(t.mediaType()) {
		type plain AtomText
		return enc.EncodeElement(plain(t), start)
	}
	start.Attr = append(start.Attr, xml.Attr{Name: xml.Name{Local: "type"}, Value: t.Type})
	if t.Src != "" {
		start.Attr = append(start.Attr, xml.Attr{Name: xml.Name{Local: "src"}, Value: t.Src})
	}
	if err := enc.EncodeToken(start); err != nil {
		return err
	}
	if err := copyXHTML(enc, xml.NewDecoder(strings.NewReader(t.Body)), true); err != nil {
		return err
	}
	return enc.EncodeToken(start.End())
}

// copyXHTML consumes the enclosing element's children or a standalone
// fragment. Token resolves even prefixes declared on the feed. Re-encode
// expanded names and character data without decoding HTML entities again.
func copyXHTML(enc *xml.Encoder, d *xml.Decoder, standalone bool) error {
	const xmlns = "xmlns"
	var spaces []string
	for {
		tok, err := d.Token()
		if standalone && err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		switch v := tok.(type) {
		case xml.StartElement:
			attrs := v.Attr[:0]
			for _, a := range v.Attr {
				if a.Name.Space != xmlns && a.Name != (xml.Name{Local: xmlns}) {
					attrs = append(attrs, a)
				}
			}
			// Declare the default namespace only where it changes.
			if len(spaces) == 0 || spaces[len(spaces)-1] != v.Name.Space {
				attrs = append(attrs, xml.Attr{Name: xml.Name{Local: xmlns}, Value: v.Name.Space})
			}
			spaces = append(spaces, v.Name.Space)
			v.Attr = attrs
			v.Name.Space = ""
			tok = v
		case xml.EndElement:
			if len(spaces) == 0 {
				return nil
			}
			spaces = spaces[:len(spaces)-1]
			v.Name.Space = ""
			tok = v
		case xml.CharData:
			if len(spaces) == 0 && strings.TrimSpace(string(v)) == "" {
				continue
			}
		default:
			continue
		}
		if err := enc.EncodeToken(tok); err != nil {
			return err
		}
	}
}

// forJSONFeed converts a copy, leaving the original XML available for
// marshaling. An empty XHTML wrapper should not hide a summary or title.
func (t AtomText) forJSONFeed() AtomText {
	if isXHTML(t.mediaType()) && t.Src == "" {
		t.Body = xhtmlToHTML(t.Body)
	}
	return t
}

const htmlInput = "input"

func htmlNamespace(space string) bool {
	return space == "http://www.w3.org/1999/xhtml" || space == ""
}

// hiddenHTML recognizes structural hiding only. Do not interpret stylesheets
// or treat attributes from other XML namespaces as HTML attributes.
func hiddenHTML(e xml.StartElement) bool {
	if !htmlNamespace(e.Name.Space) {
		return false
	}
	name := strings.ToLower(e.Name.Local)
	switch name {
	case "head", "script", "style", "template", "title":
		return true
	}
	for _, a := range e.Attr {
		if a.Name.Space != "" {
			continue
		}
		if strings.EqualFold(a.Name.Local, "hidden") {
			return true
		}
		if name == htmlInput && strings.EqualFold(a.Name.Local, "type") &&
			strings.EqualFold(strings.TrimSpace(a.Value), "hidden") {
			return true
		}
	}
	return false
}

func rendersWithoutText(name xml.Name) bool {
	switch name.Space {
	case "http://www.w3.org/2000/svg":
		return name.Local == "svg"
	case "http://www.w3.org/1998/Math/MathML":
		return name.Local == "math"
	}
	if !htmlNamespace(name.Space) {
		return false
	}
	switch strings.ToLower(name.Local) {
	case "img", "audio", "video", "iframe", "embed", "object", "canvas", "svg", "math", htmlInput, "hr":
		return true
	}
	return false
}

func htmlVoid(name xml.Name) bool {
	if !htmlNamespace(name.Space) {
		return false
	}
	switch strings.ToLower(name.Local) {
	case "area", "base", "br", "col", "embed", "hr", "img", htmlInput, "link", "meta", "param", "source", "track", "wbr":
		return true
	}
	return false
}

// xhtmlToHTML uses token offsets to omit only XHTML void end tags. Copying
// the original spans preserves entity escaping, attributes and foreign XML.
func xhtmlToHTML(body string) string {
	d := xml.NewDecoder(strings.NewReader(body))
	var out strings.Builder
	var from int64
	visible := false
	hiddenDepth := 0
	for {
		before := d.InputOffset()
		token, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			// A caller may have supplied HTML directly in AtomText.Body.
			return body
		}
		switch v := token.(type) {
		case xml.CharData:
			if hiddenDepth == 0 && strings.TrimSpace(string(v)) != "" {
				visible = true
			}
		case xml.StartElement:
			if hiddenDepth > 0 || hiddenHTML(v) {
				hiddenDepth++
			} else if rendersWithoutText(v.Name) {
				visible = true
			}
		case xml.EndElement:
			if hiddenDepth > 0 {
				hiddenDepth--
			}
			if htmlVoid(v.Name) {
				out.WriteString(body[from:before])
				from = d.InputOffset()
			}
		}
	}
	if !visible {
		return ""
	}
	if from == 0 {
		return body
	}
	out.WriteString(body[from:])
	return out.String()
}
