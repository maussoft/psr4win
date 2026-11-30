package video

import (
	"encoding/binary"
	"errors"
	"image"
	"io"
	"slices"
	"time"
)

// Writer writes pictures to an MP4 file, each shown for its own time, with
// a text for each as a subtitle.
type Writer struct {
	// Title and Comment are what the file tells about itself, to players
	// and to the properties of the file.
	Title, Comment string

	w   io.WriteSeeker
	enc *encoder
	err error

	start   int64 // where the pictures begin in the file
	size    int64 // how many bytes of pictures there are
	sizes   []uint32
	times   []uint32 // how long each picture is shown, in milliseconds
	keys    []uint32 // the pictures that stand by themselves, counted from 1
	total   uint64   // of times
	marks   []mark
	texts   []string // the subtitle of each picture
	created time.Time
}

// mark is a chapter: a name for the part of the video from a time on.
type mark struct {
	at   uint64 // in milliseconds
	name string
}

// timescale is the number of ticks in a second that the file counts in.
const timescale = 1000

// NewWriter begins an MP4 file of pictures of width by height pixels. The
// pictures are added with Add and the file is done with Close.
func NewWriter(w io.WriteSeeker, width, height int) (*Writer, error) {
	if width <= 0 || height <= 0 || width%2 != 0 || height%2 != 0 {
		return nil, errors.New("video: the width and the height have to be even")
	}
	if ((width+15)/16)*((height+15)/16)*256 > MaxPixels {
		return nil, errors.New("video: the pictures are too large")
	}
	v := &Writer{w: w, enc: newEncoder(width, height), created: time.Now()}
	// What kind of file this is, and the box of the pictures, of which the
	// size is filled in at the end.
	head := box("ftyp", []byte("isom"), u32(0x200), []byte("isomiso2avc1mp41"))
	head = append(head, u32(0)...)
	head = append(head, "mdat"...)
	v.start = int64(len(head))
	_, v.err = w.Write(head)
	return v, v.err
}

// Add adds a picture, which is shown for the time d. With chapter the
// video has a chapter of that name from this picture on, and with text a
// subtitle for as long as the picture is shown.
func (v *Writer) Add(img *image.RGBA, d time.Duration, chapter, text string) error {
	if v.err != nil {
		return v.err
	}
	if b := img.Bounds(); b.Min != (image.Point{}) || b.Dx() < v.enc.width || b.Dy() < v.enc.height {
		return errors.New("video: the picture is smaller than the video")
	}
	v.enc.load(img)
	unit, key := v.enc.encode()
	if v.size+int64(len(unit))+4 > 1<<32-1<<20 {
		v.err = errors.New("video: the file would be larger than 4 GB")
		return v.err
	}
	if _, v.err = v.w.Write(append(u32(uint32(len(unit))), unit...)); v.err != nil {
		return v.err
	}
	ms := uint32(max(d.Milliseconds(), 1))
	if chapter != "" {
		v.marks = append(v.marks, mark{v.total, chapter})
	}
	v.sizes = append(v.sizes, uint32(len(unit))+4)
	v.times = append(v.times, ms)
	v.texts = append(v.texts, text)
	v.total += uint64(ms)
	v.size += int64(len(unit)) + 4
	if key {
		v.keys = append(v.keys, uint32(len(v.sizes)))
	}
	return nil
}

// Close writes what the file tells about its pictures. The file itself is
// for who opened it to close.
func (v *Writer) Close() error {
	if v.err != nil {
		return v.err
	}
	if len(v.sizes) == 0 {
		return errors.New("video: no pictures")
	}
	// The subtitles go after the pictures: for each picture the length of
	// its text and the text, which is how MP4 keeps text (3GPP timed text).
	var subs []byte
	var subSizes []uint32
	for _, t := range v.texts {
		if len(t) > 0xFFFF {
			t = t[:0xFFFF]
		}
		subs = append(subs, concat(u16(uint16(len(t))), []byte(t))...)
		subSizes = append(subSizes, uint32(len(t))+2)
	}
	if !v.hasText() {
		subs, subSizes = nil, nil
	}
	if _, v.err = v.w.Write(subs); v.err != nil {
		return v.err
	}
	if _, v.err = v.w.Write(v.moov(uint32(v.start+v.size), subSizes)); v.err != nil {
		return v.err
	}
	if _, v.err = v.w.Seek(v.start-8, io.SeekStart); v.err != nil {
		return v.err
	}
	if _, v.err = v.w.Write(u32(uint32(v.size + int64(len(subs)) + 8))); v.err != nil {
		return v.err
	}
	_, v.err = v.w.Seek(0, io.SeekEnd)
	return v.err
}

func u16(v uint16) []byte { return binary.BigEndian.AppendUint16(nil, v) }
func u32(v uint32) []byte { return binary.BigEndian.AppendUint32(nil, v) }
func u64(v uint64) []byte { return binary.BigEndian.AppendUint64(nil, v) }

// box makes a box of an MP4 file: its size, its name and what is in it.
func box(name string, parts ...[]byte) []byte {
	n := 8
	for _, p := range parts {
		n += len(p)
	}
	out := make([]byte, 0, n)
	out = append(out, u32(uint32(n))...)
	out = append(out, name...)
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

// full makes a box that begins with a version and flags.
func full(name string, version byte, flags uint32, parts ...[]byte) []byte {
	return box(name, append([][]byte{u32(uint32(version)<<24 | flags)}, parts...)...)
}

// matrix is the unity matrix of a video that is shown as it is.
var matrix = [][]byte{u32(0x10000), u32(0), u32(0), u32(0), u32(0x10000), u32(0), u32(0), u32(0), u32(0x40000000)}

func concat(parts ...[]byte) []byte {
	var out []byte
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

// hasText tells that a picture has a subtitle.
func (v *Writer) hasText() bool {
	for _, t := range v.texts {
		if t != "" {
			return true
		}
	}
	return false
}

// timesBox is the box that tells how long each picture, or each subtitle,
// is shown: as runs of equal times.
func (v *Writer) timesBox() []byte {
	var stts []byte
	runs := uint32(0)
	for i := 0; i < len(v.times); {
		j := i
		for j < len(v.times) && v.times[j] == v.times[i] {
			j++
		}
		stts = append(stts, concat(u32(uint32(j-i)), u32(v.times[i]))...)
		runs++
		i = j
	}
	return full("stts", 0, 0, u32(runs), stts)
}

// tx3g is how the subtitles look, for the players that go by it: white, 18
// high, in the middle at the bottom.
//
// The display flags say that some of the texts are forced, which none of
// them is marked as. It is there for VLC, which shows a subtitle track of an
// MP4 file without being asked only when it has this flag, and the texts
// are half of what a recording tells. They can be turned off as any
// subtitles can.
var tx3g = []byte{
	0x40, 0, 0, 0, // display flags
	1, 0xFF, // in the middle, at the bottom
	0, 0, 0, 0, // background
	0, 0, 0, 0, 0, 0, 0, 0, // the box of the text: all of the track
	0, 0, 0, 0, 0, 1, 0, 18, 0xFF, 0xFF, 0xFF, 0xFF, // style: font 1, size 18, white
	0, 0, 0, 18, 'f', 't', 'a', 'b', 0, 1, 0, 1, 5, 'S', 'e', 'r', 'i', 'f', // the fonts: one
}

// subtitles is the track of the texts: one for each picture, for as long
// as the picture, which begin at offset in the file.
func (v *Writer) subtitles(stamp, duration []byte, offset uint32, sizes []uint32) []byte {
	var stsz []byte
	for _, s := range sizes {
		stsz = append(stsz, u32(s)...)
	}
	n := u32(uint32(len(sizes)))
	stbl := box("stbl",
		full("stsd", 0, 0, u32(1), box("tx3g", make([]byte, 6), u16(1), tx3g)),
		v.timesBox(),
		full("stsc", 0, 0, u32(1), u32(1), n, u32(1)),
		full("stsz", 0, 0, u32(0), n, stsz),
		full("stco", 0, 0, u32(1), u32(offset)))
	minf := box("minf",
		full("nmhd", 0, 0),
		box("dinf", full("dref", 0, 0, u32(1), full("url ", 0, 1))),
		stbl)
	mdia := box("mdia",
		full("mdhd", 0, 0, stamp, stamp, u32(timescale), duration, u16(0x15C7), u16(0)), // language: English
		full("hdlr", 0, 0, u32(0), []byte("sbtl"), make([]byte, 12), []byte("Steps\x00")),
		minf)
	// The texts are in a band at the bottom of the picture, for the players
	// that go by where the track is.
	band := min(max(v.enc.height*15/100, 60), v.enc.height)
	place := slices.Clone(matrix)
	place[7] = u32(uint32(v.enc.height-band) << 16)
	return box("trak",
		full("tkhd", 0, 3, stamp, stamp, u32(2), u32(0), duration, make([]byte, 8),
			u16(0), u16(0), u16(0), u16(0), concat(place...),
			u32(uint32(v.enc.width)<<16), u32(uint32(band)<<16)),
		mdia)
}

// moov is the box that tells where the pictures are, how large they are
// and how long each is shown. The subtitles, when there are any, begin at
// subOffset in the file and have the sizes subSizes.
func (v *Writer) moov(subOffset uint32, subSizes []uint32) []byte {
	e := v.enc
	// Seconds since 1904, as MP4 counts.
	stamp := u32(uint32(v.created.Unix() + 2082844800))
	duration := u32(uint32(min(v.total, 1<<32-1)))

	sps, pps := e.sps(), e.pps()
	avcC := box("avcC", []byte{1, sps[1], sps[2], sps[3], 0xFF, 0xE1}, u16(uint16(len(sps))), sps,
		[]byte{1}, u16(uint16(len(pps))), pps)
	// The colours once more, for players that go by the file.
	colr := box("colr", []byte("nclx"), u16(1), u16(1), u16(1), []byte{0})
	avc1 := box("avc1", make([]byte, 6), u16(1), make([]byte, 16),
		u16(uint16(e.width)), u16(uint16(e.height)), u32(0x480000), u32(0x480000), u32(0),
		u16(1), make([]byte, 32), u16(24), u16(0xFFFF), avcC, colr)
	stsd := full("stsd", 0, 0, u32(1), avc1)

	var stss, stsz []byte
	for _, k := range v.keys {
		stss = append(stss, u32(k)...)
	}
	for _, s := range v.sizes {
		stsz = append(stsz, u32(s)...)
	}
	n := u32(uint32(len(v.sizes)))
	stbl := box("stbl", stsd,
		v.timesBox(),
		full("stss", 0, 0, u32(uint32(len(v.keys))), stss),
		// All pictures are one after the other in the file: one chunk.
		full("stsc", 0, 0, u32(1), u32(1), n, u32(1)),
		full("stsz", 0, 0, u32(0), n, stsz),
		full("stco", 0, 0, u32(1), u32(uint32(v.start))))
	minf := box("minf",
		full("vmhd", 0, 1, make([]byte, 8)),
		box("dinf", full("dref", 0, 0, u32(1), full("url ", 0, 1))),
		stbl)
	mdia := box("mdia",
		full("mdhd", 0, 0, stamp, stamp, u32(timescale), duration, u16(0x55C4), u16(0)), // language: undetermined
		full("hdlr", 0, 0, u32(0), []byte("vide"), make([]byte, 12), []byte("psr4win\x00")),
		minf)
	trak := box("trak",
		full("tkhd", 0, 3, stamp, stamp, u32(1), u32(0), duration, make([]byte, 8),
			u16(0), u16(0), u16(0), u16(0), concat(matrix...),
			u32(uint32(e.width)<<16), u32(uint32(e.height)<<16)),
		mdia)
	mvhd := full("mvhd", 0, 0, stamp, stamp, u32(timescale), duration, u32(0x10000), u16(0x100), make([]byte, 10),
		concat(matrix...), make([]byte, 24), u32(3))
	parts := [][]byte{mvhd, trak}
	var user []byte // what the file tells about itself
	if len(subSizes) > 0 {
		parts = append(parts, v.subtitles(stamp, duration, subOffset, subSizes))
	}
	if len(v.marks) > 0 {
		// The chapters, as most players know them: at most 255, with the
		// times in tenths of a microsecond and names of 255 bytes at most.
		marks := v.marks[:min(len(v.marks), 255)]
		chpl := []byte{byte(len(marks))}
		for _, m := range marks {
			name := m.name
			for len(name) > 255 { // not in the middle of a character
				_, size := lastRune(name)
				name = name[:len(name)-size]
			}
			chpl = append(chpl, concat(u64(m.at*10000), []byte{byte(len(name))}, []byte(name))...)
		}
		user = append(user, full("chpl", 1, 0, u32(0), chpl)...)
	}
	if v.Title != "" || v.Comment != "" {
		// As iTunes began and all players read: a list of items, each a
		// name with its text in UTF-8.
		var items []byte
		for _, item := range [][2]string{{"\xA9nam", v.Title}, {"\xA9cmt", v.Comment}} {
			if item[1] != "" {
				items = append(items, box(item[0], box("data", u32(1), u32(0), []byte(item[1])))...)
			}
		}
		user = append(user, full("meta", 0, 0,
			full("hdlr", 0, 0, u32(0), []byte("mdirappl"), make([]byte, 9)),
			box("ilst", items))...)
	}
	if len(user) > 0 {
		parts = append(parts, box("udta", user))
	}
	return box("moov", parts...)
}

// lastRune returns the last character of a text and its size in bytes.
func lastRune(s string) (rune, int) {
	for size := 1; size <= 4 && size <= len(s); size++ {
		if c := s[len(s)-size]; c < 0x80 || c >= 0xC0 {
			return 0, size
		}
	}
	return 0, 1
}
