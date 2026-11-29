// Package video writes pictures that are each shown for a while as an MP4
// file with H.264 video, which every player and browser can show.
//
// It is a small encoder for one kind of video: screenshots that differ
// little from one to the next. A macroblock (the squares of 16 by 16
// pixels that H.264 works in) that is as it was in the picture before is
// skipped, which costs next to nothing, and so is one that only moved up
// or down, as a page that is scrolled does. One that changed is predicted
// from the picture before, or from its neighbours in the picture, in the
// ways that H.264 has for it, and what is left is transformed, rounded and
// written in the entropy coding CAVLC. Of the ways to encode a macroblock
// the one is taken that is best for its bits. Text is rounded finely and
// photos coarsely, see qpText.
//
// It stays within the Constrained Baseline profile, the kind of H.264 that
// every decoder knows, and does without B pictures, parts of a pixel and
// the deblocking filter. The encoder keeps the pictures as the decoder
// makes them, to predict from what the decoder predicts from.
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

	// keyEvery is how many pictures there are from one that stands by
	// itself to the next. A player jumps to those and plays on from there,
	// and such a picture is several times as large as the others.
	keyEvery = 60
)

// The quantiser is how coarsely a macroblock is rounded, from 0 to 51: six
// more halves the precision and takes about a third off the size. Text and
// the lines of windows get qpText, at which they are as sharp as in the
// screenshot. A macroblock with more than photoShades shades of grey, or
// with shades that are no more than softRange apart, is part of a photo or
// of a soft background and gets qpPhoto, which is hardly seen there and
// saves most where a picture costs most.
var (
	qpText      = 24
	qpPhoto     = 30
	photoShades = 64
	softRange   = 32
)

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
	b.se(qpText - 26)
	b.se(0)   // pic_init_qs_minus26
	b.se(0)   // chroma_qp_index_offset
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
