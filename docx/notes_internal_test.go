package docx

import "testing"

// A new note never takes an id the settings reserve for a special note
// (w:footnotePr/w:footnote), even when the notes part lacks that note: Word
// would treat the new note as a separator. A merge avoids the same ids.
func TestAddFootnote_AvoidsSettingsNoteIDs(t *testing.T) {
	d := New()
	d.pkg.EnsureSettingsPart().CT().EnsureNotePr(false, -1, 0, 1)
	fn := d.Body().AddParagraph().AddFootnote("text")
	if fn == nil {
		t.Fatal("AddFootnote returned nil")
	}
	if fn.ID() != 2 {
		t.Errorf("footnote id %d, want 2 (1 is reserved by the settings)", fn.ID())
	}
	en := d.Body().AddParagraph().AddEndnote("text")
	if en == nil || en.ID() != 1 {
		t.Errorf("endnote %v: the endnote settings reserve nothing above 0, want id 1", en)
	}
}
