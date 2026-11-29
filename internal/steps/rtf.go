package steps

import (
	"bufio"
	"encoding/hex"
	"fmt"
	"io"
	"strings"
	"unicode/utf16"
)

// Paper is a paper size in twips (1/1440 inch), upright.
type Paper struct{ Width, Height int }

var (
	A4     = Paper{11906, 16838}
	Letter = Paper{12240, 15840}
)

// rtfMargin is the margin of the pages, in twips: half an inch.
const rtfMargin = 720

// WriteRTF writes the recording as a rich text file, for a word processor
// such as WordPad, Word or word4win. The screenshots are in the file. The
// pages are landscape, as screens are, with one step on a page.
func (r *Recording) WriteRTF(out io.Writer, paper Paper) error {
	in, steps := r.export()
	if paper.Width <= 0 || paper.Height <= 0 {
		paper = A4
	}
	pageW, pageH := max(paper.Width, paper.Height), min(paper.Width, paper.Height)
	textW, textH := pageW-2*rtfMargin, pageH-2*rtfMargin
	w := bufio.NewWriterSize(out, 1<<16)
	esc := rtfText

	w.WriteString(`{\rtf1\ansi\ansicpg1252\deff0\nouicompat\deflang1033{\fonttbl{\f0\fnil\fcharset0 Segoe UI;}}` + "\r\n")
	w.WriteString(`{\colortbl ;\red102\green102\blue102;}` + "\r\n")
	fmt.Fprintf(w, `{\info{\title %s}{\doccomm %s}}`+"\r\n", esc(Title), esc(in.program))
	fmt.Fprintf(w, `\paperw%d\paperh%d\landscape\margl%d\margr%d\margt%d\margb%d`+"\r\n",
		pageW, pageH, rtfMargin, rtfMargin, rtfMargin, rtfMargin)
	w.WriteString(`\viewkind4\uc1` + "\r\n")
	fmt.Fprintf(w, `\pard\sa60\outlinelevel0\f0\fs48\b %s\b0\par`+"\r\n", esc(Title))
	fmt.Fprintf(w, `\pard\sa240\fs20\cf1 %s\cf0\par`+"\r\n", esc(in.summary(len(steps))))

	for i := range steps {
		s := &steps[i]
		if i > 0 && s.Image != nil {
			w.WriteString(`\page` + "\r\n")
		}
		fmt.Fprintf(w, `\pard\keepn\sb240\sa60\outlinelevel1\fs36\b Step %d\b0\fs20\cf1  %s\cf0\par`+"\r\n",
			i+1, s.Time.Format("15:04:05"))
		fmt.Fprintf(w, `\pard\keepn\sa120\fs22 %s\par`+"\r\n", esc(s.Text))
		shot, format, err := s.Shot() // without what is masked
		if err != nil {
			return err
		}
		switch {
		case shot != nil && s.Width > 0 && s.Height > 0:
			// As large as fits under the title and the text of the step,
			// and not larger than it is at 96 pixels per inch.
			pw, ph := fit(s.Width*15, s.Height*15, textW, textH-2400)
			blip := `\pngblip`
			if format == "jpeg" {
				blip = `\jpegblip`
			}
			fmt.Fprintf(w, `\pard\sa120{\pict%s\picw%d\pich%d\picwgoal%d\pichgoal%d`+"\r\n", blip, s.Width, s.Height, pw, ph)
			if err := hexLines(w, shot); err != nil {
				return err
			}
			w.WriteString(`}\par` + "\r\n")
		case s.Note != "":
			fmt.Fprintf(w, `\pard\sa120\fs20\cf1\i %s\i0\cf0\par`+"\r\n", esc(s.Note))
		}
	}

	first := true
	for i := range steps {
		details := steps[i].details()
		if len(details) == 0 {
			continue
		}
		if first {
			fmt.Fprintf(w, `\page`+"\r\n"+`\pard\keepn\sa120\outlinelevel1\fs36\b Additional details\b0\par`+"\r\n")
			first = false
		}
		fmt.Fprintf(w, `\pard\keepn\sb180\sa40\outlinelevel2\fs24\b Step %d\b0\par`+"\r\n", i+1)
		for _, d := range details {
			fmt.Fprintf(w, `\pard\li2400\fi-2400\tx2400\fs20\cf1 %s\cf0\tab %s\par`+"\r\n", esc(d.name), esc(d.value))
		}
	}
	w.WriteString("}\r\n")
	return w.Flush()
}

// fit makes w by h smaller, when needed, to fit in maxW by maxH.
func fit(w, h, maxW, maxH int) (int, int) {
	maxW, maxH = max(maxW, 1), max(maxH, 1)
	if w > maxW {
		w, h = maxW, int(int64(h)*int64(maxW)/int64(w))
	}
	if h > maxH {
		w, h = int(int64(w)*int64(maxH)/int64(h)), maxH
	}
	return max(w, 1), max(h, 1)
}

// hexLines writes bytes as hex digits, in lines.
func hexLines(w *bufio.Writer, data []byte) error {
	var line [128]byte
	for len(data) > 0 {
		n := min(len(data), len(line)/2)
		hex.Encode(line[:], data[:n])
		w.Write(line[:n*2])
		if _, err := w.WriteString("\r\n"); err != nil {
			return err
		}
		data = data[n:]
	}
	return nil
}

// rtfText writes text as RTF: the three special characters escaped and
// everything that is not ASCII as a Unicode character.
func rtfText(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\\' || r == '{' || r == '}':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\t':
			b.WriteString(`\tab `)
		case r == '\n':
			b.WriteString(`\line `)
		case r < 0x20:
		case r < 0x80:
			b.WriteRune(r)
		default:
			for _, u := range utf16.Encode([]rune{r}) {
				fmt.Fprintf(&b, `\u%d?`, int16(u))
			}
		}
	}
	return b.String()
}
