package steps

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"time"
)

// A recording is kept in a file of psr4win's own, with a name that ends in
// .psr, to go on with it later: the steps as they were recorded, with the
// screenshots as they were made and the masking boxes next to them.
//
// So it is a file for who made the recording. What a masking box hides is
// in it. What is for others is an export, see WriteMP4 and WriteRTF, in
// which what is masked is not there.
//
// The file is a ZIP file with recording.json, which lists the steps and
// the boxes, and the screenshots as the PNG and JPEG files that they are.
// The edits that can be taken back are not in it: a recording that is
// opened is as it was saved.

// Extension is the end of the name of a recording file.
const Extension = ".psr"

const (
	fileFormat  = "psr4win recording"
	fileVersion = 1
	fileList    = "recording.json"

	// A file that says it holds more than this is not read: it is not a
	// recording, or one that does not fit in memory anyway.
	maxFileSteps = 100000
	maxFileShot  = 256 << 20 // bytes of one screenshot
	maxFileList  = 256 << 20
)

// The names of the kinds of steps in the file.
var kindNames = map[Kind]string{
	Click: "click", DoubleClick: "double click", DragStart: "drag start", DragEnd: "drag end",
	Wheel: "wheel", Keyboard: "keyboard", Comment: "comment",
}

// fileRecording is recording.json.
type fileRecording struct {
	Format  string     `json:"format"`
	Version int        `json:"version"`
	Program string     `json:"program"`
	System  string     `json:"system"`
	Started time.Time  `json:"started"`
	Stopped time.Time  `json:"stopped"`
	Steps   []fileStep `json:"steps"`
	Boxes   []fileBox  `json:"boxes,omitempty"`
}

type fileStep struct {
	ID     int       `json:"id"`
	At     int64     `json:"at"` // milliseconds from the start
	Time   time.Time `json:"time"`
	Kind   string    `json:"kind"`
	Button string    `json:"button,omitempty"`
	Wheel  string    `json:"wheel,omitempty"`
	Keys   string    `json:"keys,omitempty"`
	Said   string    `json:"comment,omitempty"`
	Text   string    `json:"text"`
	Edited bool      `json:"edited,omitempty"`

	Name        string  `json:"name,omitempty"`
	Type        string  `json:"type,omitempty"`
	Class       string  `json:"class,omitempty"`
	Automation  string  `json:"automationId,omitempty"`
	Window      string  `json:"window,omitempty"`
	WindowClass string  `json:"windowClass,omitempty"`
	Program     string  `json:"program,omitempty"`
	Product     string  `json:"product,omitempty"`
	Version     string  `json:"version,omitempty"`
	Pointer     *[2]int `json:"pointer,omitempty"`

	// The screenshot: the name of its file, and where its top left is on
	// the screen. Without one, Note tells why.
	Shot   string  `json:"screenshot,omitempty"`
	Origin *[2]int `json:"origin,omitempty"`
	Note   string  `json:"note,omitempty"`
}

type fileBox struct {
	ID    int    `json:"id"`
	Rect  [4]int `json:"rect"` // left, top, right and bottom on the screen
	From  int    `json:"from"`
	Until int    `json:"until,omitempty"`
}

// Save writes the recording as a recording file.
func (r *Recording) Save(out io.Writer) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	list := fileRecording{Format: fileFormat, Version: fileVersion, Program: r.program, System: r.system,
		Started: r.started, Stopped: r.stopped, Steps: []fileStep{}}
	z := zip.NewWriter(out)
	for _, s := range r.steps {
		f := fileStep{ID: s.ID, At: s.At.Milliseconds(), Time: s.Time, Kind: kindNames[s.Action.Kind],
			Button: s.Action.Button, Wheel: s.Action.Wheel, Keys: s.Action.Keys, Said: s.Action.Text,
			Text: s.Text, Edited: s.Edited,
			Name: s.Target.Name, Type: s.Target.Type, Class: s.Target.Class, Automation: s.Target.ID,
			Window: s.Target.Window, WindowClass: s.Target.WindowClass,
			Program: s.Target.Program, Product: s.Target.Product, Version: s.Target.Version, Note: s.Note}
		if s.Target.Pointer {
			f.Pointer = &[2]int{s.Target.X, s.Target.Y}
		}
		if s.Image != nil {
			ext := ".png"
			if s.Format == "jpeg" {
				ext = ".jpg"
			}
			f.Shot = fmt.Sprintf("%05d%s", s.ID, ext)
			f.Origin = &[2]int{s.Origin.X, s.Origin.Y}
			// A screenshot is packed already.
			w, err := z.CreateHeader(&zip.FileHeader{Name: f.Shot, Method: zip.Store, Modified: s.Time})
			if err != nil {
				return err
			}
			if _, err := w.Write(s.Image); err != nil {
				return err
			}
		}
		list.Steps = append(list.Steps, f)
	}
	for _, b := range r.boxes {
		list.Boxes = append(list.Boxes, fileBox{b.ID, [4]int{b.Rect.Min.X, b.Rect.Min.Y, b.Rect.Max.X, b.Rect.Max.Y}, b.From, b.Until})
	}
	data, err := json.MarshalIndent(&list, "", "  ")
	if err != nil {
		return err
	}
	w, err := z.CreateHeader(&zip.FileHeader{Name: fileList, Method: zip.Deflate, Modified: time.Now()})
	if err != nil {
		return err
	}
	if _, err := w.Write(data); err != nil {
		return err
	}
	return z.Close()
}

// errNoRecording is what Open tells of a file that is something else.
var errNoRecording = errors.New("it is not a recording of psr4win")

// readAll reads a file of a ZIP file that is max bytes at most.
func readAll(f *zip.File, max int64) ([]byte, error) {
	if f.UncompressedSize64 > uint64(max) {
		return nil, errors.New(f.Name + " in it is too large")
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, max+1))
	if err == nil && int64(len(data)) > max {
		err = errors.New(f.Name + " in it is too large")
	}
	return data, err
}

// Open reads a recording file of size bytes. The recording is as it was
// saved, with nothing to undo.
func Open(in io.ReaderAt, size int64) (*Recording, error) {
	z, err := zip.NewReader(in, size)
	if err != nil {
		return nil, errNoRecording
	}
	files := map[string]*zip.File{}
	for _, f := range z.File {
		files[f.Name] = f
	}
	if files[fileList] == nil {
		return nil, errNoRecording
	}
	data, err := readAll(files[fileList], maxFileList)
	if err != nil {
		return nil, err
	}
	var list fileRecording
	if json.Unmarshal(data, &list) != nil || list.Format != fileFormat {
		return nil, errNoRecording
	}
	if list.Version > fileVersion {
		return nil, errors.New("it is of a newer version of psr4win")
	}
	if len(list.Steps) > maxFileSteps {
		return nil, errNoRecording
	}
	kinds := map[string]Kind{}
	for kind, name := range kindNames {
		kinds[name] = kind
	}
	r := &Recording{started: list.Started, stopped: list.Stopped, system: list.System, program: list.Program}
	for _, f := range list.Steps {
		kind, ok := kinds[f.Kind]
		// The steps are in the order they were recorded in, which is what
		// the boxes go by.
		if !ok || f.ID <= r.ids {
			return nil, errNoRecording
		}
		r.ids = f.ID
		s := &Step{ID: f.ID, At: max(0, time.Duration(f.At)*time.Millisecond), Time: f.Time,
			Action: Action{Kind: kind, Button: f.Button, Wheel: f.Wheel, Keys: f.Keys, Text: f.Said},
			Target: Target{Name: f.Name, Type: f.Type, Class: f.Class, ID: f.Automation, Window: f.Window, WindowClass: f.WindowClass,
				Program: f.Program, Product: f.Product, Version: f.Version},
			Text: f.Text, Edited: f.Edited, Note: f.Note}
		if f.Pointer != nil {
			s.Target.X, s.Target.Y, s.Target.Pointer = f.Pointer[0], f.Pointer[1], true
		}
		if f.Shot != "" {
			shot := files[f.Shot]
			if shot == nil {
				return nil, errors.New("the screenshot of step " + fmt.Sprint(len(r.steps)+1) + " is not in it")
			}
			if s.Image, err = readAll(shot, maxFileShot); err != nil {
				return nil, err
			}
			// What the screenshot is, is what it is itself, not what the
			// list says of it.
			cfg, format, err := image.DecodeConfig(bytes.NewReader(s.Image))
			if err != nil || format != "png" && format != "jpeg" || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 1<<15 || cfg.Height > 1<<15 {
				return nil, errors.New("the screenshot of step " + fmt.Sprint(len(r.steps)+1) + " cannot be read")
			}
			s.Format, s.Width, s.Height = format, cfg.Width, cfg.Height
			if f.Origin != nil {
				s.Origin = image.Pt(f.Origin[0], f.Origin[1])
			}
		}
		r.steps = append(r.steps, s)
	}
	for _, b := range list.Boxes {
		rect := image.Rect(b.Rect[0], b.Rect[1], b.Rect[2], b.Rect[3])
		if b.ID <= 0 || rect.Empty() || b.From <= 0 || b.Until < 0 {
			return nil, errNoRecording
		}
		r.ids = max(r.ids, b.ID)
		r.boxes = append(r.boxes, Box{ID: b.ID, Rect: rect, From: b.From, Until: b.Until})
	}
	return r, nil
}
