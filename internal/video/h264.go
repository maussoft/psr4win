// Package video writes pictures that are each shown for a while as an MP4
// file with H.264 video, which every player and browser can show.
//
// It is not a general encoder. A recording is a row of screenshots that
// differ little from one to the next and are flat for a large part, so
// three kinds of macroblock (the squares of 16 by 16 pixels that H.264
// works in) are enough:
//
//   - one that is as it was in the picture before is skipped,
//   - one that is one colour, or goes on as its neighbour does, is told by
//     the difference with what the decoder predicts for it,
//   - any other is stored as it is (I_PCM).
//
// All three give back exactly what went in, so the encoder needs no
// decoder of its own to know what the decoder will predict from: it is the
// picture itself. The only loss is that of the colour format of video, in
// which two by two pixels share their colour.
package video

import "image"

// bits collects the bits of a part of the stream.
type bits struct {
	buf  []byte
	cur  uint64 // the bits that are not a whole byte yet, in the low end
	held uint   // how many
}

// u writes the lowest n bits of v, at most 32.
func (b *bits) u(n uint, v uint32) {
	b.cur = b.cur<<n | uint64(v)&(1<<n-1)
	b.held += n
	for b.held >= 8 {
		b.held -= 8
		b.buf = append(b.buf, byte(b.cur>>b.held))
	}
}

// ue writes a number in the Exp-Golomb code of H.264.
func (b *bits) ue(v uint32) {
	v++
	n := uint(0)
	for v>>(n+1) != 0 {
		n++
	}
	b.u(n, 0)
	b.u(n+1, v)
}

// se writes a number that can be negative in that code.
func (b *bits) se(v int) {
	if v > 0 {
		b.ue(uint32(2*v - 1))
	} else {
		b.ue(uint32(-2 * v))
	}
}

// align writes zero bits up to a whole byte.
func (b *bits) align() {
	if b.held > 0 {
		b.u(8-b.held, 0)
	}
}

// trail ends the part: a one and zeros up to a whole byte.
func (b *bits) trail() {
	b.u(1, 1)
	b.align()
}

// nal wraps a part as a NAL unit: a byte that tells what it is, and the
// bytes with a 3 put in wherever they would look like a start code.
func nal(refIdc, kind byte, payload []byte) []byte {
	out := make([]byte, 0, len(payload)+len(payload)/64+8)
	out = append(out, refIdc<<5|kind)
	zeros := 0
	for _, c := range payload {
		if zeros >= 2 && c <= 3 {
			out = append(out, 3)
			zeros = 0
		}
		out = append(out, c)
		if c == 0 {
			zeros++
		} else {
			zeros = 0
		}
	}
	return out
}

const (
	nalSlice = 1
	nalIDR   = 5
	nalSPS   = 7
	nalPPS   = 8

	// qp is the quantiser of all macroblocks. With it, and 6 less for the
	// colour, the one number that a predicted macroblock has is the
	// difference with the prediction itself.
	qp             = 28
	chromaQPOffset = -6

	// keyEvery is how many pictures there are from one that stands by
	// itself to the next: a player can only jump to those.
	keyEvery = 20
)

// The kinds of prediction of a macroblock, as their numbers in the stream.
const (
	lumaVertical = iota
	lumaHorizontal
	lumaDC
)

const (
	chromaDC = iota
	chromaHorizontal
	chromaVertical
)

// encoder makes the stream of one video.
type encoder struct {
	width, height int // of the pictures, both even
	mbw, mbh      int // in macroblocks

	// The picture that is being encoded and the one before it, as video
	// has them: brightness (Y) for every pixel and two colour values (Cb
	// and Cr) for every two by two, padded to whole macroblocks.
	y, cb, cr    []byte
	py, pcb, pcr []byte

	pcm      []bool // which macroblocks of the picture are stored as they are
	frames   int    // pictures so far
	sinceKey int    // pictures since the last one that stands by itself
	frameNum uint32
	idrID    uint32
}

func newEncoder(width, height int) *encoder {
	e := &encoder{width: width, height: height, mbw: (width + 15) / 16, mbh: (height + 15) / 16}
	n := e.mbw * e.mbh
	e.y, e.py = make([]byte, n*256), make([]byte, n*256)
	e.cb, e.pcb = make([]byte, n*64), make([]byte, n*64)
	e.cr, e.pcr = make([]byte, n*64), make([]byte, n*64)
	e.pcm = make([]bool, n)
	return e
}

// level is the level of H.264 that the size of the pictures asks for.
func (e *encoder) level() byte {
	switch n := e.mbw * e.mbh; {
	case n <= 1620:
		return 30
	case n <= 3600:
		return 31
	case n <= 8192:
		return 40
	case n <= 22080:
		return 50
	}
	return 51
}

// MaxPixels is the most pixels a picture can have: more does not fit in the
// highest level of H.264.
const MaxPixels = 36864 * 256

// sps is the sequence parameter set: what kind of video this is.
func (e *encoder) sps() []byte {
	var b bits
	b.u(8, 66)   // profile_idc: Baseline
	b.u(8, 0xC0) // constraint_set0 and 1: also Constrained Baseline
	b.u(8, uint32(e.level()))
	b.ue(0) // seq_parameter_set_id
	b.ue(0) // log2_max_frame_num_minus4
	b.ue(2) // pic_order_cnt_type: the pictures are shown in the order they come
	b.ue(1) // max_num_ref_frames
	b.u(1, 0)
	b.ue(uint32(e.mbw - 1))
	b.ue(uint32(e.mbh - 1))
	b.u(1, 1) // frame_mbs_only_flag
	b.u(1, 1) // direct_8x8_inference_flag
	if right, bottom := e.mbw*16-e.width, e.mbh*16-e.height; right > 0 || bottom > 0 {
		b.u(1, 1) // frame_cropping_flag: what of the macroblocks is no picture
		b.ue(0)
		b.ue(uint32(right / 2))
		b.ue(0)
		b.ue(uint32(bottom / 2))
	} else {
		b.u(1, 0)
	}
	b.u(1, 1) // vui_parameters_present_flag
	b.u(1, 0) // aspect_ratio_info_present_flag
	b.u(1, 0) // overscan_info_present_flag
	b.u(1, 1) // video_signal_type_present_flag
	b.u(3, 5) // video_format: not said
	b.u(1, 0) // video_full_range_flag: 16 to 235, as video is
	b.u(1, 1) // colour_description_present_flag
	b.u(8, 1) // colour_primaries: BT.709
	b.u(8, 1) // transfer_characteristics
	b.u(8, 1) // matrix_coefficients
	b.u(1, 0) // chroma_loc_info_present_flag
	b.u(1, 0) // timing_info_present_flag: the file tells the times
	b.u(1, 0) // nal_hrd_parameters_present_flag
	b.u(1, 0) // vcl_hrd_parameters_present_flag
	b.u(1, 0) // pic_struct_present_flag
	b.u(1, 1) // bitstream_restriction_flag
	b.u(1, 1) // motion_vectors_over_pic_boundaries_flag
	b.ue(0)   // max_bytes_per_pic_denom: no limit
	b.ue(0)   // max_bits_per_mb_denom
	b.ue(16)  // log2_max_mv_length_horizontal
	b.ue(16)  // log2_max_mv_length_vertical
	b.ue(0)   // max_num_reorder_frames: none, so a picture shows as it comes
	b.ue(1)   // max_dec_frame_buffering
	b.trail()
	return nal(3, nalSPS, b.buf)
}

// pps is the picture parameter set: how the pictures are coded.
func (e *encoder) pps() []byte {
	var b bits
	b.ue(0)   // pic_parameter_set_id
	b.ue(0)   // seq_parameter_set_id
	b.u(1, 0) // entropy_coding_mode_flag: CAVLC
	b.u(1, 0) // bottom_field_pic_order_in_frame_present_flag
	b.ue(0)   // num_slice_groups_minus1
	b.ue(0)   // num_ref_idx_l0_default_active_minus1
	b.ue(0)   // num_ref_idx_l1_default_active_minus1
	b.u(1, 0) // weighted_pred_flag
	b.u(2, 0) // weighted_bipred_idc
	b.se(qp - 26)
	b.se(0) // pic_init_qs_minus26
	b.se(chromaQPOffset)
	b.u(1, 1) // deblocking_filter_control_present_flag: to turn it off
	b.u(1, 0) // constrained_intra_pred_flag
	b.u(1, 0) // redundant_pic_cnt_present_flag
	b.trail()
	return nal(3, nalPPS, b.buf)
}

// load makes the picture the one to encode: from red, green and blue to
// the brightness and colour of video (BT.709, 16 to 235), the edge repeated
// into what is left of the last macroblocks.
func (e *encoder) load(img *image.RGBA) {
	e.y, e.py = e.py, e.y
	e.cb, e.pcb = e.pcb, e.cb
	e.cr, e.pcr = e.pcr, e.cr
	w, h := e.mbw*16, e.mbh*16
	b := img.Bounds()
	at := func(x, y int) (int, int, int) {
		x, y = min(x, e.width-1, b.Dx()-1), min(y, e.height-1, b.Dy()-1)
		p := img.Pix[(y*img.Stride)+x*4:]
		return int(p[0]), int(p[1]), int(p[2])
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, bl := at(x, y)
			e.y[y*w+x] = byte((47*r+157*g+16*bl+128)>>8 + 16)
		}
	}
	for y := 0; y < h/2; y++ {
		for x := 0; x < w/2; x++ {
			var r, g, bl int
			for i := 0; i < 4; i++ {
				r1, g1, b1 := at(2*x+i&1, 2*y+i>>1)
				r, g, bl = r+r1, g+g1, bl+b1
			}
			e.cb[y*w/2+x] = byte((-26*r-87*g+112*bl+512)>>10 + 128)
			e.cr[y*w/2+x] = byte((112*r-102*g-10*bl+512)>>10 + 128)
		}
	}
}

// same tells that a macroblock is as it was in the picture before.
func (e *encoder) same(mx, my int) bool {
	w := e.mbw * 16
	for y := 0; y < 16; y++ {
		o := (my*16+y)*w + mx*16
		if string(e.y[o:o+16]) != string(e.py[o:o+16]) {
			return false
		}
	}
	for y := 0; y < 8; y++ {
		o := (my*8+y)*w/2 + mx*8
		if string(e.cb[o:o+8]) != string(e.pcb[o:o+8]) || string(e.cr[o:o+8]) != string(e.pcr[o:o+8]) {
			return false
		}
	}
	return true
}

// constant tells whether a square of size by size of a plane differs from
// its prediction by the same number everywhere, and returns that number.
func constant(plane []byte, stride, x0, y0, size int, pred func(x, y int) int) (int, bool) {
	d := int(plane[y0*stride+x0]) - pred(0, 0)
	for y := 0; y < size; y++ {
		row := plane[(y0+y)*stride+x0:]
		for x := 0; x < size; x++ {
			if int(row[x])-pred(x, y) != d {
				return 0, false
			}
		}
	}
	return d, true
}

// lumaPred returns what the decoder predicts for the brightness of a
// macroblock in a mode, from the pixels left of it and above it, or nil
// when the mode needs a neighbour that is not there.
func (e *encoder) lumaPred(mx, my, mode int) func(x, y int) int {
	w := e.mbw * 16
	x0, y0 := mx*16, my*16
	left, top := mx > 0, my > 0
	switch mode {
	case lumaVertical:
		if top {
			return func(x, _ int) int { return int(e.y[(y0-1)*w+x0+x]) }
		}
	case lumaHorizontal:
		if left {
			return func(_, y int) int { return int(e.y[(y0+y)*w+x0-1]) }
		}
	case lumaDC:
		sum, n := 0, 0
		if top {
			for x := 0; x < 16; x++ {
				sum += int(e.y[(y0-1)*w+x0+x])
			}
			n += 16
		}
		if left {
			for y := 0; y < 16; y++ {
				sum += int(e.y[(y0+y)*w+x0-1])
			}
			n += 16
		}
		dc := 128
		if n > 0 {
			dc = (sum + n/2) / n
		}
		return func(_, _ int) int { return dc }
	}
	return nil
}

// chromaPred does the same for one of the two colour planes, which are 8
// by 8 for a macroblock. The DC mode predicts each quarter by itself.
func (e *encoder) chromaPred(plane []byte, mx, my, mode int) func(x, y int) int {
	w := e.mbw * 8
	x0, y0 := mx*8, my*8
	left, top := mx > 0, my > 0
	switch mode {
	case chromaVertical:
		if top {
			return func(x, _ int) int { return int(plane[(y0-1)*w+x0+x]) }
		}
	case chromaHorizontal:
		if left {
			return func(_, y int) int { return int(plane[(y0+y)*w+x0-1]) }
		}
	case chromaDC:
		var dc [4]int
		for q := 0; q < 4; q++ {
			qx, qy := q&1*4, q>>1*4
			var sumTop, sumLeft int
			for i := 0; i < 4; i++ {
				if top {
					sumTop += int(plane[(y0-1)*w+x0+qx+i])
				}
				if left {
					sumLeft += int(plane[(y0+qy+i)*w+x0-1])
				}
			}
			// The quarter at the top right goes by what is above it and
			// the one at the bottom left by what is left of it, when that
			// is there; the other two by both.
			useTop, useLeft := top, left
			if q == 1 && top {
				useLeft = false
			}
			if q == 2 && left {
				useTop = false
			}
			switch {
			case useTop && useLeft:
				dc[q] = (sumTop + sumLeft + 4) >> 3
			case useTop:
				dc[q] = (sumTop + 2) >> 2
			case useLeft:
				dc[q] = (sumLeft + 2) >> 2
			default:
				dc[q] = 128
			}
		}
		return func(x, y int) int { return dc[y>>2<<1|x>>2] }
	}
	return nil
}

// predicted is a macroblock that is its prediction plus one number for the
// brightness and one for each colour.
type predicted struct {
	luma, chroma int // the modes
	dy, dcb, dcr int // the differences
}

// predict finds a way to tell a macroblock as a prediction. Of the ways
// that there are it takes the one with the smallest numbers.
func (e *encoder) predict(mx, my int) (best predicted, ok bool) {
	abs := func(v int) int { return max(v, -v) }
	cost := -1
	for mode := range 3 {
		pred := e.lumaPred(mx, my, mode)
		if pred == nil {
			continue
		}
		if d, flat := constant(e.y, e.mbw*16, mx*16, my*16, 16, pred); flat && (cost < 0 || abs(d) < cost) {
			best.luma, best.dy, cost = mode, d, abs(d)
		}
	}
	if cost < 0 {
		return best, false
	}
	cost = -1
	for mode := range 3 {
		pb, pr := e.chromaPred(e.cb, mx, my, mode), e.chromaPred(e.cr, mx, my, mode)
		if pb == nil {
			continue
		}
		db, flatB := constant(e.cb, e.mbw*8, mx*8, my*8, 8, pb)
		dr, flatR := constant(e.cr, e.mbw*8, mx*8, my*8, 8, pr)
		if flatB && flatR && (cost < 0 || abs(db)+abs(dr) < cost) {
			best.chroma, best.dcb, best.dcr, cost = mode, db, dr, abs(db)+abs(dr)
		}
	}
	return best, cost >= 0
}

// level writes a block of numbers that has one number at most, its first:
// the difference of a predicted macroblock. many tells that the blocks next
// to this one are full of numbers, which changes the code; chroma that it
// is a block of the colour, which has a code of its own.
func level(b *bits, v int, many, chroma bool) {
	// coeff_token: how many numbers, and how many of them are 1 or -1.
	type code struct {
		n uint
		v uint32
	}
	tokens := [3][3]code{
		{{1, 1}, {6, 5}, {2, 1}}, // few numbers around
		{{6, 3}, {6, 0}, {6, 1}}, // many
		{{2, 1}, {6, 7}, {1, 1}}, // colour
	}
	table := 0
	if chroma {
		table = 2
	} else if many {
		table = 1
	}
	switch {
	case v == 0:
		b.u(tokens[table][0].n, tokens[table][0].v)
		return
	case v == 1 || v == -1:
		b.u(tokens[table][2].n, tokens[table][2].v)
		if v < 0 {
			b.u(1, 1)
		} else {
			b.u(1, 0)
		}
	default:
		b.u(tokens[table][1].n, tokens[table][1].v)
		// The number itself, which is known not to be 0, 1 or -1.
		c := 2*v - 2
		if v < 0 {
			c = -2*v - 1
		}
		c -= 2
		switch {
		case c < 14:
			b.u(uint(c), 0)
			b.u(1, 1)
		case c < 30:
			b.u(14, 0)
			b.u(1, 1)
			b.u(4, uint32(c-14))
		default:
			b.u(15, 0)
			b.u(1, 1)
			b.u(12, uint32(c-30))
		}
	}
	b.u(1, 1) // total_zeros: none before it
}

// encode makes the picture that load took the next of the stream. It
// returns the NAL unit and whether the picture stands by itself.
func (e *encoder) encode() ([]byte, bool) {
	key := e.frames == 0 || e.sinceKey >= keyEvery
	if key {
		e.frameNum, e.sinceKey = 0, 0
	}
	var b bits
	b.ue(0) // first_mb_in_slice
	if key {
		b.ue(7) // slice_type: I, as all of the picture
	} else {
		b.ue(5) // P
	}
	b.ue(0) // pic_parameter_set_id
	b.u(4, e.frameNum)
	if key {
		b.ue(e.idrID)
		e.idrID ^= 1
	} else {
		b.u(1, 0) // num_ref_idx_active_override_flag
		b.u(1, 0) // ref_pic_list_modification_flag_l0
	}
	if key {
		b.u(1, 0) // no_output_of_prior_pics_flag
		b.u(1, 0) // long_term_reference_flag
	} else {
		b.u(1, 0) // adaptive_ref_pic_marking_mode_flag
	}
	b.se(0) // slice_qp_delta
	b.ue(1) // disable_deblocking_filter_idc: nothing is smoothed

	offset := uint32(0)
	if !key {
		offset = 5 // the kinds of macroblock of a P slice come first
	}
	skipped := uint32(0)
	w := e.mbw * 16
	for my := 0; my < e.mbh; my++ {
		for mx := 0; mx < e.mbw; mx++ {
			i := my*e.mbw + mx
			if !key && e.same(mx, my) {
				skipped++
				e.pcm[i] = false
				continue
			}
			if !key {
				b.ue(skipped)
				skipped = 0
			}
			if p, ok := e.predict(mx, my); ok {
				e.pcm[i] = false
				colour := uint32(0)
				if p.dcb != 0 || p.dcr != 0 {
					colour = 1
				}
				b.ue(offset + 1 + uint32(p.luma) + 4*colour) // mb_type: Intra 16x16
				b.ue(uint32(p.chroma))                       // intra_chroma_pred_mode
				b.se(0)                                      // mb_qp_delta
				// The code of the block goes by how many numbers the
				// blocks left of it and above it have: 16 in a macroblock
				// that is stored as it is, none in the others.
				n, sides := 0, 0
				if mx > 0 {
					sides++
					if e.pcm[i-1] {
						n += 16
					}
				}
				if my > 0 {
					sides++
					if e.pcm[i-e.mbw] {
						n += 16
					}
				}
				if sides == 2 {
					n = (n + 1) >> 1
				}
				level(&b, p.dy, n >= 8, false)
				if colour != 0 {
					level(&b, p.dcb, false, true)
					level(&b, p.dcr, false, true)
				}
				continue
			}
			e.pcm[i] = true
			b.ue(offset + 25) // mb_type: I_PCM
			b.align()
			for y := 0; y < 16; y++ {
				o := (my*16+y)*w + mx*16
				b.buf = append(b.buf, e.y[o:o+16]...)
			}
			for _, plane := range [][]byte{e.cb, e.cr} {
				for y := 0; y < 8; y++ {
					o := (my*8+y)*w/2 + mx*8
					b.buf = append(b.buf, plane[o:o+8]...)
				}
			}
		}
	}
	if skipped > 0 {
		b.ue(skipped)
	}
	b.trail()
	e.frames++
	e.sinceKey++
	e.frameNum = (e.frameNum + 1) & 15
	if key {
		return nal(3, nalIDR, b.buf), true
	}
	return nal(2, nalSlice, b.buf), false
}
