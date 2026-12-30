package domain

// Files that go with the guest e-mails (DDPortugal, 2026-12-30), as the business's current system sends them:
// the reservation as a PDF ("Reservation_<booking>.pdf") and a calendar entry for the pick-up
// ("confirmation-<booking>.ics"). Both are built here with no outside libraries: the PDF is a plain
// A4 document in the standard Helvetica font, the calendar entry is a standard iCalendar event.

import (
	"bytes"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"concierge-engine/services/core-api/internal/model"
)

type NoticeFile struct {
	Name, ContentType string
	Data              []byte
}

// files: the attachments for an e-mail kind. Confirmation and updated-booking e-mails carry the PDF and the
// calendar entry; the cancellation carries a calendar cancellation so the entry leaves the guest's calendar.
func (v *noticeView) files() []NoticeFile {
	switch v.Kind {
	case model.NoticeConfirmation, model.NoticeChanged:
		out := []NoticeFile{{Name: "Reservation_" + v.Ref + ".pdf", ContentType: "application/pdf", Data: v.pdf()}}
		if v.Item.PickupAt > 0 {
			out = append(out, NoticeFile{Name: "confirmation-" + v.Ref + ".ics", ContentType: "text/calendar", Data: v.ics(false)})
		}
		return out
	case model.NoticeCancellation:
		if v.Item.PickupAt > 0 {
			return []NoticeFile{{Name: "cancellation-" + v.Ref + ".ics", ContentType: "text/calendar", Data: v.ics(true)}}
		}
	}
	return nil
}

// ------------------------------------------------------------------ calendar entry

func icsEscape(s string) string {
	r := strings.NewReplacer(`\`, `\\`, ";", `\;`, ",", `\,`, "\r\n", `\n`, "\n", `\n`)
	return r.Replace(s)
}

// icsFold: lines longer than 75 bytes continue on the next line after a space, never inside a character.
func icsFold(line string) string {
	var b strings.Builder
	n := 0
	for _, r := range line {
		l := utf8.RuneLen(r)
		if n+l > 75 {
			b.WriteString("\r\n ")
			n = 1
		}
		b.WriteRune(r)
		n += l
	}
	return b.String()
}

func (v *noticeView) ics(cancel bool) []byte {
	w := noticeWords[v.Lang]
	start := time.Unix(v.Item.PickupAt, 0).UTC()
	dur := time.Hour
	if v.Item.Hours > 0 {
		dur = time.Duration(v.Item.Hours) * time.Hour
	}
	method, status, seq := "PUBLISH", "CONFIRMED", "0"
	if cancel {
		method, status, seq = "CANCEL", "CANCELLED", "1"
	}
	summary := fmt.Sprintf("%s — %s %s", v.Business, w["Booking"], v.Ref)
	desc := []string{}
	for _, r := range v.rows() {
		desc = append(desc, r.k+": "+r.v)
	}
	lines := []string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//Concierge//Reservations//EN", "CALSCALE:GREGORIAN",
		"METHOD:" + method, "BEGIN:VEVENT",
		"UID:" + strings.ToLower(v.Ref) + "@reservations",
		"SEQUENCE:" + seq,
		"DTSTAMP:" + v.CreatedOn.UTC().Format("20060102T150405Z"),
		"DTSTART:" + start.Format("20060102T150405Z"),
		"DTEND:" + start.Add(dur).Format("20060102T150405Z"),
		"STATUS:" + status,
		"SUMMARY:" + icsEscape(summary),
		"LOCATION:" + icsEscape(v.Item.PickupAddress),
		"DESCRIPTION:" + icsEscape(strings.Join(desc, "\n")),
		"END:VEVENT", "END:VCALENDAR"}
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(icsFold(l))
		b.WriteString("\r\n")
	}
	return []byte(b.String())
}

// ------------------------------------------------------------------ reservation PDF

// winAnsi: the PDF's standard fonts use the Windows-1252 character set; Portuguese letters, € and dashes fit.
func winAnsi(s string) []byte {
	special := map[rune]byte{'€': 0x80, '‚': 0x82, '„': 0x84, '…': 0x85, '‘': 0x91, '’': 0x92, '“': 0x93, '”': 0x94,
		'•': 0x95, '–': 0x96, '—': 0x97, '™': 0x99}
	out := make([]byte, 0, len(s))
	for _, r := range s {
		switch {
		case r == '(' || r == ')' || r == '\\':
			out = append(out, '\\', byte(r))
		case r < 0x80 || (r >= 0xA0 && r <= 0xFF):
			out = append(out, byte(r))
		case special[r] != 0:
			out = append(out, special[r])
		default:
			out = append(out, '?')
		}
	}
	return out
}

// wrap: break text into lines of at most n characters, on spaces where possible.
func wrap(s string, n int) []string {
	var out []string
	for _, para := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		words := strings.Fields(para)
		line := ""
		for _, wd := range words {
			for utf8.RuneCountInString(wd) > n {
				if line != "" {
					out = append(out, line)
					line = ""
				}
				rs := []rune(wd)
				out = append(out, string(rs[:n]))
				wd = string(rs[n:])
			}
			switch {
			case line == "":
				line = wd
			case utf8.RuneCountInString(line)+1+utf8.RuneCountInString(wd) <= n:
				line += " " + wd
			default:
				out = append(out, line)
				line = wd
			}
		}
		out = append(out, line)
	}
	return out
}

type pdfText struct {
	x, y float64
	size float64
	bold bool
	gray bool
	text string
}

func (v *noticeView) pdf() []byte {
	w := noticeWords[v.Lang]
	const top, bottom, left = 790.0, 60.0, 50.0
	pages := [][]pdfText{{}}
	y := top
	put := func(t pdfText, lead float64) {
		if y-lead < bottom {
			pages = append(pages, []pdfText{})
			y = top
		}
		y -= lead
		t.y = y
		pages[len(pages)-1] = append(pages[len(pages)-1], t)
	}
	put(pdfText{x: left, size: 18, bold: true, text: v.Business}, 0)
	put(pdfText{x: left, size: 12, text: strings.ToUpper(w["head_"+v.Kind]) + "  " + v.Ref}, 22)
	put(pdfText{x: left, size: 9, gray: true, text: w["Created on"] + ": " + fmtDay(v.CreatedOn, v.Lang)}, 16)
	y -= 10
	for _, r := range v.rows() {
		lines := wrap(r.v, 60)
		for i, l := range lines {
			lead := 13.0
			if i == 0 {
				lead = 16
				put(pdfText{x: left, size: 10, bold: true, text: r.k}, lead)
				pages[len(pages)-1] = append(pages[len(pages)-1], pdfText{x: 210, y: y, size: 10, text: l})
				continue
			}
			put(pdfText{x: 210, size: 10, text: l}, lead)
		}
	}
	if v.Terms != "" {
		head := w["Terms"]
		if v.Kind == model.NoticeChauffeur {
			head = w["Rules"]
		}
		y -= 12
		put(pdfText{x: left, size: 11, bold: true, text: head}, 16)
		for _, l := range wrap(v.Terms, 110) {
			put(pdfText{x: left, size: 8, gray: true, text: l}, 11)
		}
	}
	contact := []string{}
	if v.ContactEmail != "" {
		contact = append(contact, v.ContactEmail)
	}
	if v.ContactPhone != "" {
		contact = append(contact, v.ContactPhone)
	}

	// Objects: 1 catalog, 2 pages, 3 regular font, 4 bold font, then a page + content pair per page.
	var objs [][]byte
	objs = append(objs, []byte("<< /Type /Catalog /Pages 2 0 R >>"), nil,
		[]byte("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>"),
		[]byte("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding >>"))
	kids := []string{}
	for i, pg := range pages {
		var c bytes.Buffer
		for _, t := range pg {
			font := "F1"
			if t.bold {
				font = "F2"
			}
			col := "0 g"
			if t.gray {
				col = "0.3 g"
			}
			fmt.Fprintf(&c, "BT %s /%s %.1f Tf %.1f %.1f Td (", col, font, t.size, t.x, t.y)
			c.Write(winAnsi(t.text))
			c.WriteString(") Tj ET\n")
		}
		foot := fmt.Sprintf("%s  ·  %s %s  ·  %d/%d", strings.Join(append([]string{v.Business}, contact...), "  ·  "), w["Booking"], v.Ref, i+1, len(pages))
		fmt.Fprintf(&c, "BT 0.45 g /F1 8 Tf %.1f 36 Td (", left)
		c.Write(winAnsi(foot))
		c.WriteString(") Tj ET\n")
		pageNo := len(objs) + 1
		objs = append(objs, []byte(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 3 0 R /F2 4 0 R >> >> /Contents %d 0 R >>", pageNo+1)))
		objs = append(objs, append([]byte(fmt.Sprintf("<< /Length %d >>\nstream\n", c.Len())), append(c.Bytes(), []byte("endstream")...)...))
		kids = append(kids, fmt.Sprintf("%d 0 R", pageNo))
	}
	objs[1] = []byte(fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(kids)))

	var out bytes.Buffer
	out.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n", i+1)
		out.Write(o)
		out.WriteString("\nendobj\n")
	}
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, off := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	return out.Bytes()
}
