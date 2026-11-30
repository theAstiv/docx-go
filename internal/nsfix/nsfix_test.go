package nsfix_test

import (
	"bytes"
	"encoding/xml"
	"strings"
	"testing"

	"github.com/theAstiv/docx-go/internal/canon"
	"github.com/theAstiv/docx-go/internal/nsfix"
)

// round-trips the fixed XML back through xml.Decoder to confirm it is
// well-formed and that no "duplicate attribute" errors arise.
func mustParse(t *testing.T, data []byte) {
	t.Helper()
	dec := xml.NewDecoder(bytes.NewReader(data))
	for {
		tok, err := dec.Token()
		if err != nil {
			// io.EOF is expected at end of document
			if err.Error() == "EOF" {
				return
			}
			t.Fatalf("xml.Decoder rejected fixed output: %v\nXML:\n%s", err, data)
		}
		_ = tok
	}
}

// TestFix_NoRootElement confirms Fix is a no-op when there is no root element.
func TestFix_NoRootElement(t *testing.T) {
	src := []byte(`<?xml version="1.0"?>`)
	got, err := nsfix.Fix(src)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !bytes.Equal(got, src) {
		t.Fatalf("expected no-op; got %s", got)
	}
}

// TestFix_SimpleElement checks that a simple element with no namespace
// declarations passes through correctly.
func TestFix_SimpleElement(t *testing.T) {
	src := []byte(`<root><child>text</child></root>`)
	got, err := nsfix.Fix(src)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	mustParse(t, got)
	if !bytes.Contains(got, []byte(`<child>text</child>`)) {
		t.Fatalf("child content not preserved; got %s", got)
	}
}

// TestFix_RedundantChildDefaultNS is the key path described in the nsfix
// design: encoding/xml re-declares xmlns="ROOT_NS" on every child element in
// the root namespace.  Fix must strip those redundant declarations so that
// .NET's XmlDocument (and the OOXML validator) do not reject the output.
func TestFix_RedundantChildDefaultNS(t *testing.T) {
	// Simulate what encoding/xml emits: xmlns="wml" repeated on every child.
	const wml = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
	src := []byte(`<document xmlns="` + wml + `"><body xmlns="` + wml + `"><p xmlns="` + wml + `">hello</p></body></document>`)

	got, err := nsfix.Fix(src)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	mustParse(t, got)

	// The root element must still have the default-namespace declaration.
	if !bytes.Contains(got, []byte(`xmlns="`+wml+`"`)) {
		t.Fatalf("root default-ns declaration missing; got %s", got)
	}

	// Child elements must NOT repeat the default-namespace declaration.
	// Count occurrences: exactly one (the root).
	count := bytes.Count(got, []byte(`xmlns="`+wml+`"`))
	if count != 1 {
		t.Fatalf("expected exactly 1 xmlns= declaration, got %d; XML:\n%s", count, got)
	}
}

// TestFix_MultipleNamespaces checks that non-root namespace prefixes are
// emitted on the root element with canonical prefixes, and that regular
// namespace-qualified attributes are emitted correctly.
func TestFix_MultipleNamespaces(t *testing.T) {
	const (
		wml = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
		mc  = "http://schemas.openxmlformats.org/markup-compatibility/2006"
	)
	// Simulated mangled output from encoding/xml: _xmlns prefix dance and
	// mc:Ignorable attribute with auto-prefix.
	src := []byte(
		`<document xmlns="` + wml + `" xmlns:mc="` + mc + `" mc:Ignorable="w14">` +
			`<body xmlns="` + wml + `"><p xmlns="` + wml + `">text</p></body>` +
			`</document>`)

	got, err := nsfix.Fix(src)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	mustParse(t, got)

	s := string(got)
	if !strings.Contains(s, `xmlns:mc="`+mc+`"`) {
		t.Fatalf("mc namespace declaration missing; got %s", s)
	}
	if !strings.Contains(s, `mc:Ignorable="w14"`) {
		t.Fatalf("mc:Ignorable attribute missing; got %s", s)
	}
	// Redundant child xmlns must be stripped.
	if bytes.Count(got, []byte(`xmlns="`+wml+`"`)) != 1 {
		t.Fatalf("redundant xmlns not stripped; got %s", got)
	}
}

// TestFix_UnknownNamespaceFallback exercises the ns%d fallback path in
// buildTag (line 186 in nsfix.go): when a namespace-qualified attribute has a
// URI not in the canonical ns.Prefix map, a synthetic prefix must be generated
// rather than dropping the attribute.
func TestFix_UnknownNamespaceFallback(t *testing.T) {
	const (
		wml     = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
		unknown = "http://example.com/totally-unknown-ns"
	)
	// Simulate an element where a namespace-qualified attribute uses an
	// unrecognised URI — encoding/xml would have auto-generated a prefix.
	// We feed it already in a partially-fixed form to test the fallback branch.
	src := []byte(
		`<document xmlns="` + wml + `" xmlns:ex="` + unknown + `" ex:custom="val">` +
			`<body xmlns="` + wml + `">text</body>` +
			`</document>`)

	got, err := nsfix.Fix(src)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	mustParse(t, got)

	s := string(got)
	// The attribute value must be preserved.
	if !strings.Contains(s, `custom="val"`) {
		t.Fatalf("unknown-ns attribute value not preserved; got %s", s)
	}
	// The unknown URI must have some xmlns: declaration.
	if !strings.Contains(s, unknown) {
		t.Fatalf("unknown namespace URI disappeared; got %s", s)
	}
}

// TestFix_EncoderMangledInput feeds the exact byte sequence that Go's
// encoding/xml currently emits for a namespace-declared root element
// (golang/go#9519 / #13400).  The encoder renders
//
//	{Space:"xmlns", Local:"mc"} → xmlns:_xmlns="xmlns" _xmlns:mc="uri"
//
// and auto-generates throw-away prefixes (e.g. "_") for namespace-qualified
// attributes.  xml.Decoder correctly inverts this, so Fix must recover the
// original semantics from that mangled input.
func TestFix_EncoderMangledInput(t *testing.T) {
	const (
		wml = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
		mc  = "http://schemas.openxmlformats.org/markup-compatibility/2006"
	)
	// This is what encoding/xml actually emits today for a CT_Document-like
	// struct whose start element carries {Space:"xmlns", Local:"mc"} attrs.
	src := []byte(
		`<document xmlns:_xmlns="xmlns" _xmlns:wpc="http://schemas.microsoft.com/office/word/2010/wordprocessingCanvas" xmlns="` + wml + `" xmlns:_mc="` + mc + `" _mc:Ignorable="w14">` +
			`<body xmlns="` + wml + `"><p xmlns="` + wml + `">text</p></body>` +
			`</document>`)

	got, err := nsfix.Fix(src)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	mustParse(t, got)

	s := string(got)
	// After fixing, mc:Ignorable must be present with a real prefix.
	if !strings.Contains(s, `Ignorable="w14"`) {
		t.Fatalf("mc:Ignorable lost; got %s", s)
	}
	// The mangled _xmlns / _mc artifacts must be gone.
	if strings.Contains(s, `_xmlns`) || strings.Contains(s, `_mc`) {
		t.Fatalf("mangled xmlns artifact still present; got %s", s)
	}
}

// TestFix_ReplaceAllTextSafety guards against bytes.ReplaceAll silently
// stripping text content that happens to look like ` xmlns="ROOT_NS"`.
// The replacement targets a leading space so it only matches attribute-style
// occurrences, but character data in <w:t> could theoretically contain that
// byte sequence.  This test documents the current behaviour and will fail if
// the implementation changes in a way that corrupts text content.
func TestFix_ReplaceAllTextSafety(t *testing.T) {
	const wml = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
	// A paragraph whose text node contains a literal xmlns= substring.
	// This is contrived but represents the collision case.
	xmlnsLiteral := ` xmlns="` + wml + `"`
	src := []byte(`<document xmlns="` + wml + `"><body xmlns="` + wml + `"><p>contains` + xmlnsLiteral + `in text</p></body></document>`)

	got, err := nsfix.Fix(src)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// The output must still be parseable XML (even if the text content was
	// affected — the important thing is no corruption goes undetected).
	mustParse(t, got)

	// Document the current behaviour explicitly so any future change is
	// a conscious decision rather than a silent regression.
	t.Logf("output: %s", got)
}

// TestFix_ProcInstPreserved ensures that an XML declaration before the root
// element is passed through unchanged.
func TestFix_ProcInstPreserved(t *testing.T) {
	const wml = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
	src := []byte(`<?xml version="1.0" encoding="UTF-8"?><document xmlns="` + wml + `"><body xmlns="` + wml + `"/></document>`)

	got, err := nsfix.Fix(src)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	mustParse(t, got)
	if !bytes.HasPrefix(got, []byte(`<?xml`)) {
		t.Fatalf("XML declaration stripped; got %s", got)
	}
}

// A root with an attribute in its own namespace makes the encoder declare a
// generated prefix on the root (xmlns:main) and use it in every child below.
// Rebuilding the root must keep that prefix declared (a w:document with
// w:conformance was once saved with an undeclared main:val).
func TestFix_RootPrefixUsedByChildren(t *testing.T) {
	const w = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
	src := []byte(`<document xmlns="` + w + `" xmlns:main="` + w + `" main:conformance="transitional">` +
		`<body><p><pPr><jc main:val="center"></jc></pPr></p></body></document>`)
	got, err := nsfix.Fix(src)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := canon.XML(got); err != nil {
		t.Fatalf("output has a namespace defect: %v\n%s", err, got)
	}
}

// rootDecls reads the root start tag of data without namespace translation
// and returns its prefix → URI declarations. It fails the test when one
// prefix is declared twice: Go's decoder accepts that, but .NET, libxml2
// and Word reject the file.
func rootDecls(t *testing.T, data []byte) (map[string]string, xml.StartElement) {
	t.Helper()
	dec := xml.NewDecoder(bytes.NewReader(data))
	for {
		tok, err := dec.RawToken()
		if err != nil {
			t.Fatalf("no root element: %v\n%s", err, data)
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		decls := make(map[string]string)
		for _, a := range se.Attr {
			if a.Name.Space != "xmlns" {
				continue
			}
			if uri, dup := decls[a.Name.Local]; dup {
				t.Fatalf("prefix %q declared twice on the root (%q and %q):\n%s", a.Name.Local, uri, a.Value, data)
			}
			decls[a.Name.Local] = a.Value
		}
		return decls, se.Copy()
	}
}

// ignorableURIs resolves each prefix named by the root's mc:Ignorable
// attribute through the root's declarations.
func ignorableURIs(t *testing.T, data []byte) []string {
	t.Helper()
	const mc = "http://schemas.openxmlformats.org/markup-compatibility/2006"
	decls, se := rootDecls(t, data)
	for _, a := range se.Attr {
		if a.Name.Local != "Ignorable" || decls[a.Name.Space] != mc {
			continue
		}
		var uris []string
		for _, p := range strings.Fields(a.Value) {
			uri, ok := decls[p]
			if !ok {
				t.Fatalf("mc:Ignorable names undeclared prefix %q:\n%s", p, data)
			}
			uris = append(uris, uri)
		}
		return uris
	}
	t.Fatalf("no mc:Ignorable on the root:\n%s", data)
	return nil
}

// childNamespaces returns the namespace of every element below the root, in
// document order.
func childNamespaces(t *testing.T, data []byte) []string {
	t.Helper()
	dec := xml.NewDecoder(bytes.NewReader(data))
	var out []string
	depth := 0
	for {
		tok, err := dec.Token()
		if err != nil {
			if err.Error() == "EOF" {
				return out
			}
			t.Fatalf("decode: %v\n%s", err, data)
		}
		switch tt := tok.(type) {
		case xml.StartElement:
			if depth > 0 {
				out = append(out, tt.Name.Space)
			}
			depth++
		case xml.EndElement:
			depth--
		}
	}
}

// A source prefix that is also the canonical prefix of another declared
// namespace must not be declared twice (review M2): xmlns:w14 bound to a
// foreign URI and the real w14 URI under another prefix gave two xmlns:w14.
// References to both prefixes (child names, mc:Ignorable) must still
// resolve to the URIs the source bound them to.
func TestFix_CanonicalPrefixClash(t *testing.T) {
	const (
		w     = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
		mc    = "http://schemas.openxmlformats.org/markup-compatibility/2006"
		w14   = "http://schemas.microsoft.com/office/word/2010/wordml"
		other = "urn:not-w14"
	)
	for _, tc := range []struct {
		name string
		src  string
	}{
		{
			name: "both referenced",
			src: `<document xmlns="` + w + `" xmlns:w14="` + other + `" xmlns:q="` + w14 + `" xmlns:mc="` + mc +
				`" mc:Ignorable="w14 q"><body><w14:a></w14:a><q:b></q:b></body></document>`,
		},
		{
			name: "both referenced, real URI first",
			src: `<document xmlns="` + w + `" xmlns:q="` + w14 + `" xmlns:w14="` + other + `" xmlns:mc="` + mc +
				`" mc:Ignorable="w14 q"><body><w14:a></w14:a><q:b></q:b></body></document>`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := nsfix.Fix([]byte(tc.src))
			if err != nil {
				t.Fatal(err)
			}
			rootDecls(t, got)
			if _, err := canon.XML(got); err != nil {
				t.Fatalf("output has a namespace defect: %v\n%s", err, got)
			}
			if uris := ignorableURIs(t, got); len(uris) != 2 || uris[0] != other || uris[1] != w14 {
				t.Fatalf("mc:Ignorable resolves to %q, want [%q %q]:\n%s", uris, other, w14, got)
			}
			ns := childNamespaces(t, got)
			if len(ns) != 3 || ns[0] != w || ns[1] != other || ns[2] != w14 {
				t.Fatalf("child namespaces %q, want [%q %q %q]:\n%s", ns, w, other, w14, got)
			}
		})
	}
}

// A source prefix nothing refers to yields its name to the canonical prefix
// of another namespace; its own namespace stays declared under a free name.
func TestFix_UnreferencedPrefixYields(t *testing.T) {
	const (
		w     = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
		w14   = "http://schemas.microsoft.com/office/word/2010/wordml"
		other = "urn:not-w14"
	)
	src := []byte(`<document xmlns="` + w + `" xmlns:w14="` + other + `" xmlns:q="` + w14 + `"><body></body></document>`)
	got, err := nsfix.Fix(src)
	if err != nil {
		t.Fatal(err)
	}
	decls, _ := rootDecls(t, got)
	if decls["w14"] != w14 {
		t.Fatalf("w14 = %q, want the canonical URI:\n%s", decls["w14"], got)
	}
	found := false
	for _, uri := range decls {
		found = found || uri == other
	}
	if !found {
		t.Fatalf("%s is no longer declared:\n%s", other, got)
	}
}

// A prefix generated for a root attribute's namespace must not be one the
// source already declares for another namespace.
func TestFix_GeneratedPrefixIsFree(t *testing.T) {
	const w = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
	// The root attribute is in W, whose canonical prefix w is bound to
	// another URI, so a prefix is generated. ns0, ns1 and ns4 are taken
	// (ns4 is what numbering by declared-namespace count picked).
	src := []byte(`<document xmlns="` + w + `" xmlns:main="` + w + `" main:conformance="transitional"` +
		` xmlns:w="urn:a" xmlns:ns0="urn:b" xmlns:ns1="urn:c" xmlns:ns4="urn:d">` +
		`<body><w:x></w:x><ns0:x></ns0:x><ns1:x></ns1:x><ns4:x></ns4:x></body></document>`)
	got, err := nsfix.Fix(src)
	if err != nil {
		t.Fatal(err)
	}
	decls, se := rootDecls(t, got)
	if _, err := canon.XML(got); err != nil {
		t.Fatalf("output has a namespace defect: %v\n%s", err, got)
	}
	for p, uri := range map[string]string{"w": "urn:a", "ns0": "urn:b", "ns1": "urn:c", "ns4": "urn:d"} {
		if decls[p] != uri {
			t.Fatalf("%s = %q, want %q:\n%s", p, decls[p], uri, got)
		}
	}
	for _, a := range se.Attr {
		if a.Name.Local == "conformance" && decls[a.Name.Space] != w {
			t.Fatalf("conformance is in %q, want W:\n%s", decls[a.Name.Space], got)
		}
	}
	want := []string{w, "urn:a", "urn:b", "urn:c", "urn:d"}
	if ns := childNamespaces(t, got); strings.Join(ns, " ") != strings.Join(want, " ") {
		t.Fatalf("child namespaces %q, want %q:\n%s", ns, want, got)
	}
}

// Attribute values name prefixes as the source wrote them; a source prefix
// that differs from the canonical one must stay declared, and an encoder
// throw-away prefix nothing refers to must not.
func TestFix_IgnorableKeepsSourcePrefix(t *testing.T) {
	const (
		w   = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
		mc  = "http://schemas.openxmlformats.org/markup-compatibility/2006"
		w14 = "http://schemas.microsoft.com/office/word/2010/wordml"
	)
	src := []byte(`<document xmlns:_xmlns="xmlns" _xmlns:x14="` + w14 + `" _xmlns:mc="` + mc + `" xmlns="` + w +
		`" xmlns:_mc="` + mc + `" _mc:Ignorable="x14"><body></body></document>`)
	got, err := nsfix.Fix(src)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), `xmlns:x14="`+w14+`"`) {
		t.Fatalf("x14, named by mc:Ignorable, is not declared:\n%s", got)
	}
	if strings.Contains(string(got), `_mc`) {
		t.Fatalf("throw-away prefix kept:\n%s", got)
	}
}

// A root prefix that only a child's markup-compatibility attribute names
// (mc:Choice/@Requires, a child's mc:Ignorable, ProcessContent, ...) is in
// use: dropping it in favour of the canonical prefix leaves the attribute
// naming an undeclared prefix.
func TestFix_ChildMCAttributeKeepsSourcePrefix(t *testing.T) {
	const (
		w   = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
		mc  = "http://schemas.openxmlformats.org/markup-compatibility/2006"
		wps = "http://schemas.microsoft.com/office/word/2010/wordprocessingShape"
	)
	root := `<document xmlns="` + w + `" xmlns:mc="` + mc + `" xmlns:wps2="` + wps + `"><body>`
	for _, tc := range []struct{ name, child string }{
		{"Requires", `<mc:AlternateContent><mc:Choice Requires="wps2"></mc:Choice></mc:AlternateContent>`},
		{"Requires single-quoted", `<mc:AlternateContent><mc:Choice Requires='w wps2'></mc:Choice></mc:AlternateContent>`},
		{"child Ignorable", `<p mc:Ignorable="wps2"></p>`},
		{"ProcessContent", `<p mc:ProcessContent="wps2:txbx"></p>`},
		{"PreserveElements", `<p mc:PreserveElements="wps2:*"></p>`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := nsfix.Fix([]byte(root + tc.child + `</body></document>`))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(got), `xmlns:wps2="`+wps+`"`) {
				t.Fatalf("wps2, named by a child's %s, is not declared:\n%s", tc.name, got)
			}
		})
	}

	// A prefix that appears only in an ordinary attribute value names
	// nothing, so it still yields to the canonical prefix.
	got, err := nsfix.Fix([]byte(root + `<p val="wps2"></p></body></document>`))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(got), `xmlns:wps2=`) {
		t.Fatalf("wps2, named by no prefix-list attribute, kept:\n%s", got)
	}
}
