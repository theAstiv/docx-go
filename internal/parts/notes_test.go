package parts

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/theAstiv/docx-go/internal/canon"
	"github.com/theAstiv/docx-go/internal/opc"
	"github.com/theAstiv/docx-go/internal/oxml/wml"
)

// EnsureFootnotesPart wires the three things that must agree (content
// type, relationship, settings) and starts with the two separator notes.
func TestEnsureFootnotesPart(t *testing.T) {
	p := New()
	notes := p.EnsureFootnotesPart()
	if notes == nil || len(*notes) != 2 {
		t.Fatalf("new footnotes = %v", notes)
	}
	if (*notes)[0].Type != wml.NoteTypeSeparator || (*notes)[0].ID != -1 ||
		(*notes)[1].Type != wml.NoteTypeContinuationSeparator || (*notes)[1].ID != 0 {
		t.Errorf("separator notes = %+v, %+v", (*notes)[0], (*notes)[1])
	}
	if got := p.NotePath(Footnotes); got != "word/footnotes.xml" {
		t.Errorf("NotePath = %q", got)
	}
	if again := p.EnsureFootnotesPart(); again != notes {
		t.Error("a second EnsureFootnotesPart made another part")
	}
	if ids := p.SetPart.CT().NotePrIDs(false); len(ids) != 2 {
		t.Errorf("settings footnotePr ids = %v", ids)
	}
	if p.NoteList(Endnotes) != nil {
		t.Error("endnotes exist without being asked for")
	}
	// The part is saved, and reads back.
	q, err := Open(bytes.NewReader(saveBytes(t, p)), int64(len(saveBytes(t, p))))
	if err != nil {
		t.Fatal(err)
	}
	if got := q.NoteList(Footnotes); len(got) != 2 {
		t.Errorf("reopened footnotes = %d", len(got))
	}
}

// Every notes part in the fixture corpus reads into the typed tree and
// writes back equal under canonicalisation; and a part that is only handed
// out for editing, not changed, keeps its bytes on Save.
func TestNotes_CorpusRoundTrip(t *testing.T) {
	files, err := filepath.Glob("../../testdata/fixtures/*/*.docx")
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		p, err := Open(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			continue // fixtures Open refuses are covered elsewhere
		}
		for _, kind := range []NoteKind{Footnotes, Endnotes} {
			path := p.NotePath(kind)
			if path == "" {
				continue
			}
			orig := p.pkg.Part(path)
			if p.EditNotes(kind) == nil {
				t.Errorf("%s: %s does not parse", f, path)
				continue
			}
			out, err := marshalNotes(p.notes[notesIndex(kind)].root)
			if err != nil {
				t.Fatalf("%s: %s: %v", f, path, err)
			}
			if eq, err := canon.Equal(canon.StripXMLDecl(orig), canon.StripXMLDecl(out)); err != nil || !eq {
				t.Errorf("%s: %s changed on round trip (err %v)", f, path, err)
			}
			checked++
		}
		saved := saveBytes(t, p)
		q, err := opc.Open(bytes.NewReader(saved), int64(len(saved)))
		if err != nil {
			t.Fatal(err)
		}
		for _, kind := range []NoteKind{Footnotes, Endnotes} {
			if path := p.NotePath(kind); path != "" && !bytes.Equal(q.Part(path), zipPart(t, data, path)) {
				t.Errorf("%s: unchanged %s was rewritten", f, path)
			}
		}
	}
	if checked == 0 {
		t.Fatal("no fixture has footnotes or endnotes")
	}
	t.Logf("checked %d notes parts", checked)
}

func zipPart(t *testing.T, data []byte, name string) []byte {
	t.Helper()
	pkg, err := opc.Open(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	return pkg.Part(name)
}

// An existing settings part gets its content back on restore, in the same
// object.
func TestSnapshotRestore_Settings(t *testing.T) {
	p := New()
	p.EnsureSettingsPart()
	p = reopen(t, p)
	ct := p.SetPart.CT()
	before := saveBytes(t, p)
	s, err := p.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	on := true
	ct.SetEvenAndOddHeaders(&on)
	p.EnsureFootnotesPart() // adds w:footnotePr to the settings
	p.Restore(s)
	if p.SetPart.CT() != ct {
		t.Error("restore replaced the settings object")
	}
	if after := saveBytes(t, p); !bytes.Equal(after, before) {
		t.Error("restored package differs")
	}
	ct.SetEvenAndOddHeaders(&on)
	p.Restore(s)
	if after := saveBytes(t, p); !bytes.Equal(after, before) {
		t.Error("second restore differs")
	}
}

func reopen(t *testing.T, p *Package) *Package {
	t.Helper()
	data := saveBytes(t, p)
	q, err := Open(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	return q
}

// A notes part created after a snapshot goes away on restore, with its
// relationship and content type.
func TestSnapshotRestore_Notes(t *testing.T) {
	p := New()
	before := saveBytes(t, p)
	s, err := p.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	p.EnsureEndnotesPart()
	p.Restore(s)
	if p.NoteList(Endnotes) != nil {
		t.Error("the endnotes part survived the restore")
	}
	// The settings part EnsureEndnotesPart made goes too.
	if p.SetPart != nil {
		t.Error("the settings part survived the restore")
	}
	if after := saveBytes(t, p); !bytes.Equal(after, before) {
		t.Error("restored package differs")
	}
}
