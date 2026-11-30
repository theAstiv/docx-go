<#
.SYNOPSIS
  Makes the Word-authored document-append fixtures (testdata/fixtures/merge/word-*.docx).

.DESCRIPTION
  Drives Microsoft Word through COM automation, the way the templating fixtures
  in testdata/fixtures/word/ were made, so Word itself writes every part:

    word-numstylelink.docx  a list defined through a list style (w:numStyleLink /
                            w:styleLink), with a second level
    word-picbullets.docx    a bulleted list with a picture bullet (w:numPicBullet)
    word-sections.docx      two sections, different first page and even pages,
                            each with its own headers and footers (page numbers),
                            the second in landscape
    word-notes.docx         footnotes and endnotes, one note with two paragraphs
    word-bookmarks.docx     a bookmark with cross-references to its text and page
                            (REF / PAGEREF fields), a heading cross-reference
                            (a hidden _Ref bookmark), and an internal hyperlink
    word-styles-a.docx      styles that clash with word-styles-b.docx: a paragraph
    word-styles-b.docx      style "Accent", a character style "Key Term" and
                            Heading 1, in different colours and fonts; both
                            have a bookmark "Summary"

  The documents are created in new, empty documents (the Normal template), so
  nothing in Word's own galleries or Normal.dotm changes. Personal information
  is removed on save.

  Requires Windows with Microsoft Word 2013 or later. Run from any directory:

    powershell -ExecutionPolicy Bypass -File scripts\make-merge-fixtures.ps1

  then run `go test ./docx -run TestAppendDocument_FixturePairs` and add the
  files (and a line in testdata/fixtures/SOURCES.md) in a commit.

.PARAMETER OutDir
  Where to write the files. Default: testdata/fixtures/merge next to this script.
#>
param(
    [string]$OutDir = (Join-Path $PSScriptRoot "..\testdata\fixtures\merge")
)

$ErrorActionPreference = "Stop"
$missing = [Type]::Missing

# Word constants.
$wdFormatDocumentDefault = 16
$wdDoNotSaveChanges = 0
$wdStyleTypeParagraph = 1
$wdStyleTypeCharacter = 2
$wdStyleTypeList = 4
$wdStyleHeading1 = -2
$wdListNumberStyleArabic = 0
$wdListNumberStyleLowercaseLetter = 4
$wdListNumberStyleBullet = 23
$wdSectionBreakNextPage = 2
$wdHeaderFooterPrimary = 1
$wdHeaderFooterFirstPage = 2
$wdHeaderFooterEvenPages = 3
$wdFieldPage = 33
$wdOrientLandscape = 1
$wdRefTypeHeading = 1
$wdRefTypeBookmark = 2
$wdContentText = -1
$wdPageNumber = 7
$wdColorRed = 255
$wdColorBlue = 16711680

New-Item -ItemType Directory -Force -Path $OutDir | Out-Null
$OutDir = (Resolve-Path $OutDir).Path

# A 16x16 picture for the picture bullet.
Add-Type -AssemblyName System.Drawing
$bulletPng = [string](Join-Path $env:TEMP "docx-go-picture-bullet.png")
$bmp = New-Object System.Drawing.Bitmap 16, 16
$g = [System.Drawing.Graphics]::FromImage($bmp)
$g.Clear([System.Drawing.Color]::SteelBlue)
$g.FillEllipse([System.Drawing.Brushes]::Gold, 3, 3, 10, 10)
$g.Dispose()
$bmp.Save($bulletPng, [System.Drawing.Imaging.ImageFormat]::Png)
$bmp.Dispose()

$word = New-Object -ComObject Word.Application
$word.Visible = $false
$word.DisplayAlerts = 0

function New-Doc {
    $doc = $word.Documents.Add()
    $doc.Activate()
    return $doc
}

function Save-Doc($doc, [string]$name) {
    $doc.RemovePersonalInformation = $true
    # A plain string: Word's COM call hangs on the PSObject Join-Path returns.
    $path = [string](Join-Path $OutDir $name)
    if (Test-Path $path) { Remove-Item $path -Confirm:$false }
    $doc.SaveAs2($path, $wdFormatDocumentDefault)
    $doc.Close([ref]$wdDoNotSaveChanges)
    Write-Host "wrote $path"
}

# Types each line as its own paragraph and returns the range they cover
# (without the paragraph mark after the last one).
function Add-Lines([string[]]$lines) {
    $sel = $word.Selection
    $start = $sel.Range.Start
    foreach ($l in $lines) {
        $sel.TypeText($l)
        $sel.TypeParagraph()
    }
    return $word.ActiveDocument.Range($start, $sel.Range.Start - 1)
}

try {
    # ── word-numstylelink.docx ────────────────────────────────────────────
    $doc = New-Doc
    $ls = $doc.Styles.Add("Merge Steps", $wdStyleTypeList)
    $lt = $ls.ListTemplate
    $l1 = $lt.ListLevels.Item(1)
    $l1.NumberStyle = $wdListNumberStyleArabic
    $l1.NumberFormat = "Step %1."
    $l2 = $lt.ListLevels.Item(2)
    $l2.NumberStyle = $wdListNumberStyleLowercaseLetter
    $l2.NumberFormat = "%2)"
    Add-Lines @("A list defined through the list style Merge Steps:") | Out-Null
    $r = Add-Lines @("Prepare the documents", "Check the styles", "Append the second document", "Save the result")
    $r.Style = "Merge Steps"
    $doc.Paragraphs.Item(3).Range.ListFormat.ListLevelNumber = 2
    Add-Lines @("A second list with the same style continues the first:") | Out-Null
    $r = Add-Lines @("Open it in Word", "Open it in LibreOffice")
    $r.Style = "Merge Steps"
    Save-Doc $doc "word-numstylelink.docx"

    # ── word-picbullets.docx ──────────────────────────────────────────────
    $doc = New-Doc
    $lt = $doc.ListTemplates.Add($false, "PictureBullets")
    $l1 = $lt.ListLevels.Item(1)
    # Format first: Word refuses the bullet style while the format is "%1.".
    $l1.NumberFormat = [string][char]0xF0B7
    $l1.NumberStyle = $wdListNumberStyleBullet
    $l1.ApplyPictureBullet($bulletPng) | Out-Null
    Add-Lines @("A list with a picture bullet:") | Out-Null
    $r = Add-Lines @("First picture-bulleted item", "Second picture-bulleted item", "Third picture-bulleted item")
    $r.ListFormat.ApplyListTemplate($lt, $false)
    Save-Doc $doc "word-picbullets.docx"

    # ── word-sections.docx ────────────────────────────────────────────────
    $doc = New-Doc
    $doc.PageSetup.DifferentFirstPageHeaderFooter = -1
    $doc.PageSetup.OddAndEvenPagesHeaderFooter = -1
    Add-Lines @("Section 1, page 1.") | Out-Null
    $word.Selection.InsertBreak(7) # wdPageBreak
    Add-Lines @("Section 1, page 2 (even).") | Out-Null
    $word.Selection.InsertBreak(7)
    Add-Lines @("Section 1, page 3 (odd).") | Out-Null
    $word.Selection.InsertBreak($wdSectionBreakNextPage)
    Add-Lines @("Section 2, landscape, page 1.") | Out-Null
    $word.Selection.InsertBreak(7)
    Add-Lines @("Section 2, page 2.") | Out-Null
    $s2 = $doc.Sections.Item(2)
    $s2.PageSetup.Orientation = $wdOrientLandscape
    foreach ($i in 1..2) {
        $s = $doc.Sections.Item($i)
        foreach ($kind in @($wdHeaderFooterPrimary, $wdHeaderFooterFirstPage, $wdHeaderFooterEvenPages)) {
            $h = $s.Headers.Item($kind)
            $f = $s.Footers.Item($kind)
            if ($i -gt 1) {
                $h.LinkToPrevious = $false
                $f.LinkToPrevious = $false
            }
            $label = @{ 1 = "odd"; 2 = "first-page"; 3 = "even" }[$kind]
            $h.Range.Text = "Section $i $label header"
            $f.Range.Text = "Section $i $label footer, page "
            $at = $f.Range.Characters.Last # the paragraph mark
            $at.Collapse(1) # wdCollapseStart: just before it
            $f.Range.Fields.Add($at, $wdFieldPage) | Out-Null
        }
    }
    Save-Doc $doc "word-sections.docx"

    # ── word-notes.docx ───────────────────────────────────────────────────
    $doc = New-Doc
    $sel = $word.Selection
    $sel.TypeText("A claim with a footnote")
    $fn = $doc.Footnotes.Add($sel.Range, $missing, "The first footnote.")
    $sel.EndKey(6) | Out-Null # wdStory
    $sel.TypeText(" and another")
    $fn2 = $doc.Footnotes.Add($sel.Range, $missing, "A footnote with two paragraphs.")
    $fn2.Range.InsertParagraphAfter()
    $fn2.Range.InsertAfter("Its second paragraph.")
    $sel.EndKey(6) | Out-Null
    $sel.TypeText(", then an endnote")
    $doc.Endnotes.Add($sel.Range, $missing, "The first endnote.") | Out-Null
    $sel.EndKey(6) | Out-Null
    $sel.TypeText(".")
    $sel.TypeParagraph()
    $sel.TypeText("A second paragraph with an endnote")
    $doc.Endnotes.Add($sel.Range, $missing, "The second endnote.") | Out-Null
    $sel.EndKey(6) | Out-Null
    $sel.TypeText(".")
    Save-Doc $doc "word-notes.docx"

    # ── word-bookmarks.docx ───────────────────────────────────────────────
    $doc = New-Doc
    $sel = $word.Selection
    $h = Add-Lines @("Results")
    $h.Style = $wdStyleHeading1
    $doc.Bookmarks.Add("Results", $h) | Out-Null
    Add-Lines @("The results are in this section.") | Out-Null
    $h2 = Add-Lines @("Method")
    $h2.Style = $wdStyleHeading1
    $sel.TypeText("See ")
    $sel.InsertCrossReference($wdRefTypeBookmark, $wdContentText, "Results", $true, $false)
    $sel.TypeText(" on page ")
    $sel.InsertCrossReference($wdRefTypeBookmark, $wdPageNumber, "Results", $true, $false)
    $sel.TypeText(", and the heading ")
    $sel.InsertCrossReference($wdRefTypeHeading, $wdContentText, 2, $true, $false) # a hidden _Ref bookmark
    $sel.TypeText(".")
    $sel.TypeParagraph()
    $doc.Hyperlinks.Add($sel.Range, "", "Results", "", "Back to the results") | Out-Null
    $sel.EndKey(6) | Out-Null
    $sel.TypeParagraph()
    Save-Doc $doc "word-bookmarks.docx"

    # ── word-styles-a.docx / word-styles-b.docx ───────────────────────────
    foreach ($v in @(@("a", $wdColorRed, "Georgia"), @("b", $wdColorBlue, "Verdana"))) {
        $name, $color, $font = $v
        $doc = New-Doc
        $h1 = $doc.Styles.Item($wdStyleHeading1)
        $h1.Font.Color = $color
        $h1.Font.Name = $font
        $acc = $doc.Styles.Add("Accent", $wdStyleTypeParagraph)
        $acc.Font.Color = $color
        $acc.Font.Bold = -1
        $acc.ParagraphFormat.LeftIndent = 36
        $key = $doc.Styles.Add("Key Term", $wdStyleTypeCharacter)
        $key.Font.Color = $color
        $key.Font.Italic = -1
        $sel = $word.Selection
        $r = Add-Lines @("Summary of document $name")
        $r.Style = $wdStyleHeading1
        $doc.Bookmarks.Add("Summary", $r) | Out-Null
        $r = Add-Lines @("An Accent paragraph of document $name.")
        $r.Style = "Accent"
        $sel.TypeText("Normal text with a ")
        $start = $sel.Range.Start
        $sel.TypeText("key term")
        $doc.Range($start, $sel.Range.Start).Style = "Key Term"
        $sel.TypeText(" in it.")
        $sel.TypeParagraph()
        Save-Doc $doc "word-styles-$name.docx"
    }
}
finally {
    $word.Quit([ref]$wdDoNotSaveChanges)
    [void][System.Runtime.InteropServices.Marshal]::ReleaseComObject($word)
    Remove-Item $bulletPng -ErrorAction SilentlyContinue
}
