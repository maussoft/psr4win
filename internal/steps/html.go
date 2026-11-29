package steps

import (
	"bufio"
	"encoding/base64"
	"fmt"
	"html"
	"io"
)

// Title is the title of the files.
const Title = "Recorded Steps"

// The look of the HTML file. A screenshot is as wide as the page at most;
// a click on it shows it in full and a second click makes it fit again
// (the hidden check box before it remembers which). There is no script.
const htmlStyle = `:root{color-scheme:light dark}
body{font:15px/1.5 "Segoe UI",system-ui,sans-serif;margin:0 auto;padding:24px;max-width:1200px;color:#1b1b1b;background:#fff}
h1{font-size:26px;margin:0 0 4px}
.meta{color:#666;margin:0 0 32px}
.step{margin:0 0 36px;break-inside:avoid}
h2{font-size:17px;margin:0 0 2px}
h2 span{font-weight:400;font-size:13px;color:#666;margin-left:8px}
.step p{margin:0 0 10px}
.step img{display:block;max-width:100%;height:auto;border:1px solid #c8c8c8;cursor:zoom-in}
.step input{display:none}
.step input:checked+img{max-width:none;cursor:zoom-out}
.comment p{border-left:4px solid #e3a400;background:#fff6d6;padding:6px 12px}
.none{color:#666;font-style:italic}
h2.more{font-size:20px;margin:48px 0 4px;padding-top:16px;border-top:1px solid #c8c8c8}
h3{font-size:15px;margin:20px 0 4px}
table{border-collapse:collapse}
th,td{text-align:left;vertical-align:top;padding:1px 16px 1px 0;font-weight:400}
th{color:#666;white-space:nowrap}
@media (prefers-color-scheme:dark){
body{color:#eee;background:#1e1e1e}
.meta,h2 span,th,.none{color:#aaa}
.step img,h2.more{border-color:#555}
.comment p{background:#3d3200}
}
@media print{body{padding:0;max-width:none}.step img{cursor:auto}}
`

// WriteHTML writes the recording as one HTML file. The screenshots are in
// the file itself, as data URLs, so it can be sent or moved as it is.
func (r *Recording) WriteHTML(out io.Writer) error {
	in, steps := r.export()
	w := bufio.NewWriterSize(out, 1<<16)
	esc := html.EscapeString
	fmt.Fprintf(w, "<!DOCTYPE html>\n<html lang=\"en\">\n<head>\n<meta charset=\"utf-8\">\n"+
		"<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n"+
		"<meta name=\"generator\" content=\"%s\">\n<title>%s</title>\n<style>\n%s</style>\n</head>\n<body>\n",
		esc(in.program), Title, htmlStyle)
	fmt.Fprintf(w, "<h1>%s</h1>\n<p class=\"meta\">%s</p>\n", Title, esc(in.summary(len(steps))))

	for i := range steps {
		s := &steps[i]
		class := "step"
		if s.Action.Kind == Comment {
			class = "step comment"
		}
		fmt.Fprintf(w, "<div class=\"%s\" id=\"step%d\">\n<h2>Step %d <span>%s</span></h2>\n<p>%s</p>\n",
			class, i+1, i+1, s.Time.Format("15:04:05"), esc(s.Text))
		shot, format, err := s.Shot() // without what is masked
		if err != nil {
			return err
		}
		switch {
		case shot != nil:
			fmt.Fprintf(w, "<label><input type=\"checkbox\"><img width=\"%d\" height=\"%d\" alt=\"Screenshot of step %d\" src=\"data:image/%s;base64,",
				s.Width, s.Height, i+1, format)
			enc := base64.NewEncoder(base64.StdEncoding, w)
			if _, err := enc.Write(shot); err != nil {
				return err
			}
			if err := enc.Close(); err != nil {
				return err
			}
			w.WriteString("\"></label>\n")
		case s.Note != "":
			fmt.Fprintf(w, "<p class=\"none\">%s</p>\n", esc(s.Note))
		}
		w.WriteString("</div>\n")
	}

	// What is known about the steps beyond their descriptions, as Problem
	// Steps Recorder had under "Additional Details".
	first := true
	for i := range steps {
		details := steps[i].details()
		if len(details) == 0 {
			continue
		}
		if first {
			w.WriteString("<h2 class=\"more\">Additional details</h2>\n")
			first = false
		}
		fmt.Fprintf(w, "<h3>Step %d</h3>\n<table>\n", i+1)
		for _, d := range details {
			fmt.Fprintf(w, "<tr><th>%s</th><td>%s</td></tr>\n", esc(d.name), esc(d.value))
		}
		w.WriteString("</table>\n")
	}
	w.WriteString("</body>\n</html>\n")
	return w.Flush()
}
