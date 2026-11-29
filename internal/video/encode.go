package video

import "math"

// encoder makes the stream of one video.
type encoder struct {
	width, height int // of the pictures, both even
	mbw, mbh      int // in macroblocks

	// The picture that is being encoded and the one before it, as video
	// has them: brightness (Y) for every pixel and two colour values (Cb
	// and Cr) for every two by two, padded to whole macroblocks.
	y, cb, cr    []byte
	py, pcb, pcr []byte

	// The same two pictures as the decoder makes them, which is what a
	// macroblock is predicted from.
	ry, rcb, rcr []byte
	fy, fcb, fcr []byte

	// For the entropy coding: how many numbers each block of 4 by 4 of the
	// picture has, and the way that each is predicted from its neighbours
	// (2 where a macroblock is not predicted block by block).
	nzY, nzCb, nzCr []uint8
	modes           []int8

	// For each macroblock of the picture: whether it is taken from the
	// picture before, and from how far away, in quarters of a pixel. The
	// decoder guesses that of a macroblock from those of its neighbours.
	moved    []bool
	mvx, mvy []int16
	gx, gy   int // what it guesses for the macroblock that is being encoded
	sx, sy   int // and what it takes for one that is skipped

	frames   int // pictures so far
	sinceKey int // pictures since the last one that stands by itself
	frameNum uint32
	idrID    uint32

	// The quantiser of the macroblock that is being encoded, and the one
	// that the decoder has from the macroblocks before it: a macroblock
	// tells the difference.
	q, last int

	cand [4]macro // room for the ways to encode a macroblock
}

func newEncoder(width, height int) *encoder {
	e := &encoder{width: width, height: height, mbw: (width + 15) / 16, mbh: (height + 15) / 16}
	n := e.mbw * e.mbh
	for _, p := range []*[]byte{&e.y, &e.py, &e.ry, &e.fy} {
		*p = make([]byte, n*256)
	}
	for _, p := range []*[]byte{&e.cb, &e.pcb, &e.cr, &e.pcr, &e.rcb, &e.fcb, &e.rcr, &e.fcr} {
		*p = make([]byte, n*64)
	}
	e.nzY, e.modes = make([]uint8, n*16), make([]int8, n*16)
	e.nzCb, e.nzCr = make([]uint8, n*4), make([]uint8, n*4)
	e.moved, e.mvx, e.mvy = make([]bool, n), make([]int16, n), make([]int16, n)
	return e
}

// The kinds of prediction, as their numbers in the stream. A block of 4 by
// 4 and a macroblock as a whole are predicted from above (vertical), from
// the left (horizontal) or as the average of both (DC); the colour of a
// macroblock has the same three, with other numbers.
const (
	predVertical = iota
	predHorizontal
	predDC
)

const (
	chromaDC = iota
	chromaHorizontal
	chromaVertical
)

// zigzag is the order in which the numbers of a block are written: from
// the coarse ones at the top left to the fine ones at the bottom right.
var zigzag = [16]int{0, 1, 4, 8, 5, 2, 3, 6, 9, 12, 13, 10, 7, 11, 14, 15}

// The blocks of 4 by 4 of a macroblock are written quarter by quarter:
// blockAt is where each is, as a place in rows of four.
var blockAt = [16]int{0, 1, 4, 5, 2, 3, 6, 7, 8, 9, 12, 13, 10, 11, 14, 15}

// What a number is multiplied by when it is rounded, and by what when it
// is made large again, by the quantiser modulo 6 and by the kind of place
// in the block.
var (
	quantMul   = [6][3]int32{{13107, 5243, 8066}, {11916, 4660, 7490}, {10082, 4194, 6554}, {9362, 3647, 5825}, {8192, 3355, 5243}, {7282, 2893, 4559}}
	dequantMul = [6][3]int32{{10, 16, 13}, {11, 18, 14}, {13, 20, 16}, {14, 23, 18}, {16, 25, 20}, {18, 29, 23}}
	placeKind  = [16]int{0, 2, 0, 2, 2, 1, 2, 1, 0, 2, 0, 2, 2, 1, 2, 1}
)

// forward transforms a block of differences into numbers for its coarse
// and its fine parts: the integer transform of H.264.
func forward(b *[16]int32) {
	for i := 0; i < 16; i += 4 {
		s, t, u, v := b[i]+b[i+3], b[i+1]+b[i+2], b[i+1]-b[i+2], b[i]-b[i+3]
		b[i], b[i+1], b[i+2], b[i+3] = s+t, 2*v+u, s-t, v-2*u
	}
	for i := 0; i < 4; i++ {
		s, t, u, v := b[i]+b[i+12], b[i+4]+b[i+8], b[i+4]-b[i+8], b[i]-b[i+12]
		b[i], b[i+4], b[i+8], b[i+12] = s+t, 2*v+u, s-t, v-2*u
	}
}

// inverse makes the differences again of the numbers of a block, to the
// bit as a decoder does.
func inverse(d *[16]int32) {
	for i := 0; i < 16; i += 4 {
		s, t := d[i]+d[i+2], d[i]-d[i+2]
		u, v := d[i+1]>>1-d[i+3], d[i+1]+d[i+3]>>1
		d[i], d[i+1], d[i+2], d[i+3] = s+v, t+u, t-u, s-v
	}
	for i := 0; i < 4; i++ {
		s, t := d[i]+d[i+8], d[i]-d[i+8]
		u, v := d[i+4]>>1-d[i+12], d[i+4]+d[i+12]>>1
		d[i], d[i+4], d[i+8], d[i+12] = (s+v+32)>>6, (t+u+32)>>6, (t-u+32)>>6, (s-v+32)>>6
	}
}

// hadamard transforms the first numbers of the 16 blocks of a macroblock
// once more, which H.264 does for a macroblock that is predicted as a
// whole.
func hadamard(b *[16]int32) {
	for i := 0; i < 16; i += 4 {
		s, t, u, v := b[i]+b[i+1], b[i]-b[i+1], b[i+2]+b[i+3], b[i+2]-b[i+3]
		b[i], b[i+1], b[i+2], b[i+3] = s+u, s-u, t-v, t+v
	}
	for i := 0; i < 4; i++ {
		s, t, u, v := b[i]+b[i+4], b[i]-b[i+4], b[i+8]+b[i+12], b[i+8]-b[i+12]
		b[i], b[i+4], b[i+8], b[i+12] = s+u, s-u, t-v, t+v
	}
}

// round rounds a number: multiplied by mul, with part of 1<<shift added
// (a third for a block that is predicted from its neighbours, a sixth for
// one from the picture before), and shifted.
func round(v, mul int32, shift uint, intra bool) int32 {
	add := int64(1) << shift / 6
	if intra {
		add = int64(1) << shift / 3
	}
	if v < 0 {
		return -int32((int64(-v)*int64(mul) + add) >> shift)
	}
	return int32((int64(v)*int64(mul) + add) >> shift)
}

func clip(v int32) byte {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return byte(v)
}

// macro is a macroblock, encoded in one of the ways that there are.
type macro struct {
	bits   bits      // what is written for it
	y      [256]byte // and what the decoder makes of that
	cb, cr [64]byte
	nzY    [16]uint8 // how many numbers its blocks have, by their place
	nzC    [2][4]uint8
	modes  [16]int8 // how its blocks are predicted, by their place
	quant  bool     // it tells its quantiser
	moved  bool     // it is taken from the picture before,
	vx, vy int      // from this many pixels away
}

func (m *macro) reset() {
	m.bits.buf, m.bits.cur, m.bits.held = m.bits.buf[:0], 0, 0
	m.nzY, m.nzC, m.quant = [16]uint8{}, [2][4]uint8{}, false
	m.moved, m.vx, m.vy = false, 0, 0
	for i := range m.modes {
		m.modes[i] = predDC
	}
}

// size is the number of bits that are written for the macroblock.
func (m *macro) size() int { return len(m.bits.buf)*8 + int(m.bits.held) }

// add writes the bits of another part after these.
func (b *bits) add(o *bits) {
	for _, c := range o.buf {
		b.u(8, uint32(c))
	}
	if o.held > 0 {
		b.u(o.held, uint32(o.cur))
	}
}

// code writes a code of the entropy coding.
func (b *bits) code(c vlc) { b.u(uint(c.n), uint32(c.v)) }

// block writes the numbers of a block, which are in the order of zigzag,
// and returns how many of them are not zero. around is how many numbers
// the blocks left of it and above it have, or -1 for the block of the
// first numbers of the colour, which has codes of its own.
func (b *bits) block(coef []int32, around int) uint8 {
	total, ones, last := 0, 0, -1
	for i, c := range coef {
		if c != 0 {
			total++
			last = i
		}
	}
	// The ones: up to three of 1 or -1 at the fine end.
	for i := last; i >= 0 && ones < 3; i-- {
		if coef[i] == 0 {
			continue
		}
		if coef[i] != 1 && coef[i] != -1 {
			break
		}
		ones++
	}
	switch {
	case around < 0:
		b.code(coeffTokenDC[total][ones])
	case around < 2:
		b.code(coeffToken[0][total][ones])
	case around < 4:
		b.code(coeffToken[1][total][ones])
	case around < 8:
		b.code(coeffToken[2][total][ones])
	default:
		b.code(coeffToken[3][total][ones])
	}
	if total == 0 {
		return 0
	}
	// The numbers from the fine end to the coarse: of the ones only the
	// sign, the others with a code that grows with the numbers.
	suffix := uint(0)
	if total > 10 && ones < 3 {
		suffix = 1
	}
	seen := 0
	for i := last; i >= 0; i-- {
		c := coef[i]
		if c == 0 {
			continue
		}
		if seen < ones {
			if c < 0 {
				b.u(1, 1)
			} else {
				b.u(1, 0)
			}
			seen++
			continue
		}
		v := 2*c - 2
		if c < 0 {
			v = -2*c - 1
		}
		if seen == ones && ones < 3 {
			v -= 2 // it cannot be 1 or -1: that would have been one of the ones
		}
		switch {
		case suffix == 0 && v < 14:
			b.u(uint(v), 0)
			b.u(1, 1)
		case suffix == 0 && v < 30:
			b.u(14, 0)
			b.u(1, 1)
			b.u(4, uint32(v-14))
		case suffix > 0 && v>>suffix < 15:
			b.u(uint(v>>suffix), 0)
			b.u(1, 1)
			b.u(suffix, uint32(v))
		default:
			// The escape, which has room for 12 bits. A number that does
			// not fit is made the largest that does.
			base := int32(15) << suffix
			if suffix == 0 {
				base = 30
			}
			b.u(15, 0)
			b.u(1, 1)
			b.u(12, uint32(min(v-base, 4095)))
		}
		if suffix == 0 {
			suffix = 1
		}
		if c < 0 {
			c = -c
		}
		if c > 3<<(suffix-1) && suffix < 6 {
			suffix++
		}
		seen++
	}
	// The zeros: how many there are before the last number, and before
	// each number but the first how many of those are right before it.
	zeros := last + 1 - total
	if total < len(coef) {
		if around < 0 {
			b.code(totalZerosDC[total-1][zeros])
		} else {
			b.code(totalZeros[total-1][zeros])
		}
	}
	left, n := zeros, 0
	for i := last; i >= 0 && left > 0 && n < total-1; i-- {
		if coef[i] == 0 {
			continue
		}
		run := 0
		for j := i - 1; j >= 0 && coef[j] == 0; j-- {
			run++
		}
		b.code(runBefore[min(left, 7)-1][run])
		left -= run
		n++
	}
	return uint8(total)
}

// around returns how many numbers the blocks left of and above a block
// have, as the entropy coding counts that: the average of both, or the one
// that is there. nz are the counts of the macroblock itself and all those
// of the picture, in which the macroblock is at mx, my and has side blocks
// in a row; the block is at bx, by in it.
func around(nz []uint8, all []uint8, mbw, side, mx, my, bx, by int) int {
	left, top := -1, -1
	switch {
	case bx > 0:
		left = int(nz[by*side+bx-1])
	case mx > 0:
		left = int(all[(my*side+by)*mbw*side+mx*side-1])
	}
	switch {
	case by > 0:
		top = int(nz[(by-1)*side+bx])
	case my > 0:
		top = int(all[(my*side-1)*mbw*side+mx*side+bx])
	}
	switch {
	case left >= 0 && top >= 0:
		return (left + top + 1) >> 1
	case left >= 0:
		return left
	case top >= 0:
		return top
	}
	return 0
}

// residual is what is left of a macroblock after the prediction, rounded:
// the numbers of its blocks, each in the order of zigzag.
type residual struct {
	luma   [16][16]int32   // by the place of the block
	dc     [16]int32       // the first numbers, of a macroblock predicted as a whole
	chroma [2][4][16]int32 // of both colour planes
	cdc    [2][4]int32
	cbp    int // which parts have numbers: see cbpIntra
}

// lumaBlock rounds the differences of a block with its prediction, with
// the quantiser q, and writes what the decoder makes of it to out, a row of
// which is stride.
func lumaBlock(src []byte, srcStride int, pred *[16]byte, out []byte, stride int, coef *[16]int32, q int, intra bool) uint8 {
	var w [16]int32
	for i := 0; i < 16; i++ {
		w[i] = int32(src[i/4*srcStride+i%4]) - int32(pred[i])
	}
	forward(&w)
	return finish(&w, pred, out, stride, coef, q, intra, false, 0, true)
}

// finish rounds the numbers of a transformed block into coef, in the order
// of zigzag, and writes what the decoder makes of them to out. It returns
// how many are not zero. With hasDC the first number is dc, which is not
// counted; without keep the numbers are thrown away after all.
func finish(w *[16]int32, pred *[16]byte, out []byte, stride int, coef *[16]int32, q int, intra, hasDC bool, dc int32, keep bool) uint8 {
	shift := uint(15 + q/6)
	var d [16]int32
	n := uint8(0)
	for i, at := range zigzag {
		if hasDC && at == 0 {
			coef[i] = 0
			continue
		}
		c := round(w[at], quantMul[q%6][placeKind[at]], shift, intra)
		if !keep {
			c = 0
		}
		coef[i] = c
		if c != 0 {
			n++
			d[at] = c * dequantMul[q%6][placeKind[at]] << (q / 6)
		}
	}
	if hasDC {
		d[0] = dc
	}
	if n == 0 && d[0] == 0 {
		for i := 0; i < 16; i++ {
			out[i/4*stride+i%4] = pred[i]
		}
		return 0
	}
	inverse(&d)
	for i := 0; i < 16; i++ {
		out[i/4*stride+i%4] = clip(int32(pred[i]) + d[i])
	}
	return n
}

// The quantiser of the colour goes with that of the brightness, and stays
// behind above 29.
var chromaQP = [52]int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29,
	29, 30, 31, 32, 32, 33, 34, 34, 35, 35, 36, 36, 37, 37, 37, 38, 38, 38, 39, 39, 39, 39}

// chroma encodes the colour of a macroblock: both planes, of 8 by 8. pred
// are the predictions and m gets what the decoder makes of it. It returns
// 0 when there is nothing left to write, 1 when only the first numbers of
// the blocks are, and 2 for all.
func (e *encoder) chroma(mx, my int, pred *[2][64]byte, intra bool, r *residual, m *macro) int {
	q := chromaQP[e.q]
	stride := e.mbw * 8
	some, first := false, false
	var w [2][4][16]int32
	var dc [2][4]int32
	for p, plane := range [][]byte{e.cb, e.cr} {
		for k := 0; k < 4; k++ {
			x0, y0 := k%2*4, k/2*4
			for i := 0; i < 16; i++ {
				w[p][k][i] = int32(plane[(my*8+y0+i/4)*stride+mx*8+x0+i%4]) - int32(pred[p][(y0+i/4)*8+x0+i%4])
			}
			forward(&w[p][k])
		}
		// The first numbers of the four blocks, transformed once more.
		a, b, c, d := w[p][0][0], w[p][1][0], w[p][2][0], w[p][3][0]
		for k, v := range [4]int32{a + b + c + d, a - b + c - d, a + b - c - d, a - b - c + d} {
			r.cdc[p][k] = round(v, quantMul[q%6][0], uint(16+q/6), intra)
			first = first || r.cdc[p][k] != 0
		}
		// As the decoder makes them large again.
		a, b, c, d = r.cdc[p][0], r.cdc[p][1], r.cdc[p][2], r.cdc[p][3]
		for k, v := range [4]int32{a + b + c + d, a - b + c - d, a + b - c - d, a - b - c + d} {
			dc[p][k] = (v * 16 * dequantMul[q%6][0] << (q / 6)) >> 5
		}
		for k := 0; k < 4; k++ {
			shift := uint(15 + q/6)
			for i := 1; i < 16; i++ {
				if round(w[p][k][zigzag[i]], quantMul[q%6][placeKind[zigzag[i]]], shift, intra) != 0 {
					some = true
				}
			}
		}
	}
	cbp := 0
	if some {
		cbp = 2
	} else if first {
		cbp = 1
	}
	for p, out := range [][]byte{m.cb[:], m.cr[:]} {
		for k := 0; k < 4; k++ {
			x0, y0 := k%2*4, k/2*4
			var block [16]byte
			for i := 0; i < 16; i++ {
				block[i] = pred[p][(y0+i/4)*8+x0+i%4]
			}
			d := int32(0)
			if cbp > 0 {
				d = dc[p][k]
			}
			m.nzC[p][k] = finish(&w[p][k], &block, out[y0*8+x0:], 8, &r.chroma[p][k], q, intra, true, d, cbp == 2)
		}
	}
	if cbp == 0 {
		r.cdc = [2][4]int32{}
	}
	return cbp
}

// writeChroma writes the numbers of the colour of a macroblock.
func (e *encoder) writeChroma(mx, my, cbp int, r *residual, m *macro) {
	if cbp == 0 {
		return
	}
	for p := 0; p < 2; p++ {
		m.bits.block(r.cdc[p][:], -1)
	}
	if cbp < 2 {
		return
	}
	for p, all := range [][]uint8{e.nzCb, e.nzCr} {
		for k := 0; k < 4; k++ {
			m.bits.block(r.chroma[p][k][1:], around(m.nzC[p][:], all, e.mbw, 2, mx, my, k%2, k/2))
		}
	}
}

// chromaPred predicts the colour of a macroblock from its neighbours in a
// mode, or reports false when the mode needs a neighbour that is not there.
func (e *encoder) chromaPred(mx, my, mode int, pred *[2][64]byte) bool {
	stride := e.mbw * 8
	x0, y0 := mx*8, my*8
	left, top := mx > 0, my > 0
	for p, plane := range [][]byte{e.rcb, e.rcr} {
		switch mode {
		case chromaVertical:
			if !top {
				return false
			}
			for i := 0; i < 64; i++ {
				pred[p][i] = plane[(y0-1)*stride+x0+i%8]
			}
		case chromaHorizontal:
			if !left {
				return false
			}
			for i := 0; i < 64; i++ {
				pred[p][i] = plane[(y0+i/8)*stride+x0-1]
			}
		default:
			// Each quarter by itself: the one at the top right goes by
			// what is above it and the one at the bottom left by what is
			// left of it, when that is there; the other two by both.
			for k := 0; k < 4; k++ {
				qx, qy := k%2*4, k/2*4
				sumTop, sumLeft := 0, 0
				for i := 0; i < 4; i++ {
					if top {
						sumTop += int(plane[(y0-1)*stride+x0+qx+i])
					}
					if left {
						sumLeft += int(plane[(y0+qy+i)*stride+x0-1])
					}
				}
				useTop, useLeft := top, left
				if k == 1 && top {
					useLeft = false
				}
				if k == 2 && left {
					useTop = false
				}
				v := 128
				switch {
				case useTop && useLeft:
					v = (sumTop + sumLeft + 4) >> 3
				case useTop:
					v = (sumTop + 2) >> 2
				case useLeft:
					v = (sumLeft + 2) >> 2
				}
				for i := 0; i < 16; i++ {
					pred[p][(qy+i/4)*8+qx+i%4] = byte(v)
				}
			}
		}
	}
	return true
}

// chromaIntra finds the mode that predicts the colour of a macroblock best
// and encodes the colour with it.
func (e *encoder) chromaIntra(mx, my int, r *residual, m *macro) (mode, cbp int) {
	stride := e.mbw * 8
	var pred, best [2][64]byte
	least := -1
	for try := 0; try < 3; try++ {
		if !e.chromaPred(mx, my, try, &pred) {
			continue
		}
		sad := 0
		for p, plane := range [][]byte{e.cb, e.cr} {
			for i := 0; i < 64; i++ {
				d := int(plane[(my*8+i/8)*stride+mx*8+i%8]) - int(pred[p][i])
				sad += max(d, -d)
			}
		}
		if least < 0 || sad < least {
			least, mode, best = sad, try, pred
		}
	}
	return mode, e.chroma(mx, my, &best, true, r, m)
}

// guess works out what the decoder guesses for where macroblock mx, my
// comes from in the picture before: the middle one of what its neighbours
// left of it, above it and above it to the right were taken from, and for a
// macroblock that is skipped nothing at all when a neighbour stayed where
// it was.
func (e *encoder) guess(mx, my int) {
	type side struct {
		there, moved bool
		x, y         int
	}
	at := func(x, y int) side {
		if x < 0 || y < 0 || x >= e.mbw {
			return side{}
		}
		i := y*e.mbw + x
		return side{true, e.moved[i], int(e.mvx[i]), int(e.mvy[i])}
	}
	a, b, c := at(mx-1, my), at(mx, my-1), at(mx+1, my-1)
	if !c.there {
		c = at(mx-1, my-1)
	}
	left, above := a, b
	if !b.there && !c.there && a.there {
		b, c = a, a
	}
	n := 0
	for _, s := range []side{a, b, c} {
		if s.moved {
			n++
			e.gx, e.gy = s.x, s.y
		}
	}
	if n != 1 {
		middle := func(p, q, r int) int { return p + q + r - min(p, q, r) - max(p, q, r) }
		// One that is not taken from the picture before counts as 0, 0.
		e.gx, e.gy = middle(a.x, b.x, c.x), middle(a.y, b.y, c.y)
	}
	e.sx, e.sy = e.gx, e.gy
	still := func(s side) bool { return s.moved && s.x == 0 && s.y == 0 }
	if !left.there || !above.there || still(left) || still(above) {
		e.sx, e.sy = 0, 0
	}
}

// motion takes the prediction of a macroblock from the picture before, vx,
// vy pixels from where the macroblock is. Past the edge of the picture the
// edge goes on, and the colour, which has half as many pixels, is taken
// from between two of them for an odd number.
func (e *encoder) motion(mx, my, vx, vy int, luma *[256]byte, chroma *[2][64]byte) {
	w, h := e.mbw*16, e.mbh*16
	for y := 0; y < 16; y++ {
		from := min(max(my*16+y+vy, 0), h-1) * w
		for x := 0; x < 16; x++ {
			luma[y*16+x] = e.fy[from+min(max(mx*16+x+vx, 0), w-1)]
		}
	}
	cw, ch := w/2, h/2
	fx, fy := vx*4&7, vy*4&7
	for p, plane := range [][]byte{e.fcb, e.fcr} {
		for y := 0; y < 8; y++ {
			y0 := min(max(my*8+y+vy*4>>3, 0), ch-1) * cw
			y1 := min(max(my*8+y+vy*4>>3+1, 0), ch-1) * cw
			for x := 0; x < 8; x++ {
				x0 := min(max(mx*8+x+vx*4>>3, 0), cw-1)
				x1 := min(max(mx*8+x+vx*4>>3+1, 0), cw-1)
				chroma[p][y*8+x] = byte(((8-fx)*(8-fy)*int(plane[y0+x0]) + fx*(8-fy)*int(plane[y0+x1]) +
					(8-fx)*fy*int(plane[y1+x0]) + fx*fy*int(plane[y1+x1]) + 32) >> 6)
			}
		}
	}
}

// inter encodes a macroblock as a part of the picture before, vx, vy
// pixels from where it is, plus what is different. When nothing is left of
// the difference after rounding and the place is the one that the decoder
// takes for a skipped macroblock, nothing is written: it is skipped. With
// plain the difference is not looked at: the macroblock is the part of the
// picture before and no more, which is for one that has not changed.
func (e *encoder) inter(mx, my, vx, vy int, m *macro, plain bool) {
	m.reset()
	m.moved, m.vx, m.vy = true, vx, vy
	var r residual
	w := e.mbw * 16
	var luma [256]byte
	var cpred [2][64]byte
	e.motion(mx, my, vx, vy, &luma, &cpred)
	chroma := 0
	if plain {
		m.y, m.cb, m.cr = luma, cpred[0], cpred[1]
	} else {
		var pred [16]byte
		for k := 0; k < 16; k++ {
			x0, y0 := k%4*4, k/4*4
			for i := 0; i < 16; i++ {
				pred[i] = luma[(y0+i/4)*16+x0+i%4]
			}
			m.nzY[k] = lumaBlock(e.y[(my*16+y0)*w+mx*16+x0:], w, &pred, m.y[y0*16+x0:], 16, &r.luma[k], e.q, false)
		}
		// A quarter without numbers is not written.
		for q := 0; q < 4; q++ {
			x0, y0 := q%2*2, q/2*2
			if m.nzY[y0*4+x0]|m.nzY[y0*4+x0+1]|m.nzY[y0*4+4+x0]|m.nzY[y0*4+4+x0+1] != 0 {
				r.cbp |= 1 << q
			}
		}
		chroma = e.chroma(mx, my, &cpred, false, &r, m)
		r.cbp |= chroma << 4
	}
	if r.cbp == 0 && vx*4 == e.sx && vy*4 == e.sy {
		return
	}
	b := &m.bits
	b.ue(0)           // mb_type: one block of 16 by 16 from the picture before
	b.se(vx*4 - e.gx) // mvd_l0: where from, against what the decoder guesses
	b.se(vy*4 - e.gy)
	b.ue(uint32(cbpInter[r.cbp]))
	if r.cbp != 0 {
		b.se(e.q - e.last) // mb_qp_delta
		m.quant = true
		e.writeLuma(mx, my, &r, m)
		e.writeChroma(mx, my, chroma, &r, m)
	}
}

// writeLuma writes the numbers of the brightness of a macroblock, of the
// quarters that have any.
func (e *encoder) writeLuma(mx, my int, r *residual, m *macro) {
	for i, k := range blockAt {
		if r.cbp&(1<<(i/4)) == 0 {
			continue
		}
		m.bits.block(r.luma[k][:], around(m.nzY[:], e.nzY, e.mbw, 4, mx, my, k%4, k/4))
	}
}

// lumaEdge reads the pixels above and left of a block of size by size at
// x, y of the macroblock: from the macroblock as far as it is made, and
// from the picture around it. It reports which of the two are there.
func (e *encoder) lumaEdge(mx, my, x, y, size int, m *macro, top, left *[16]byte) (hasTop, hasLeft bool) {
	w := e.mbw * 16
	if y > 0 {
		copy(top[:size], m.y[(y-1)*16+x:])
		hasTop = true
	} else if my > 0 {
		copy(top[:size], e.ry[(my*16-1)*w+mx*16+x:])
		hasTop = true
	}
	if x > 0 {
		for i := 0; i < size; i++ {
			left[i] = m.y[(y+i)*16+x-1]
		}
		hasLeft = true
	} else if mx > 0 {
		for i := 0; i < size; i++ {
			left[i] = e.ry[(my*16+y+i)*w+mx*16-1]
		}
		hasLeft = true
	}
	return
}

// dcOf is the prediction of the mode DC: the average of what is above and
// left, of what there is of it, or the middle grey.
func dcOf(top, left *[16]byte, size int, hasTop, hasLeft bool) byte {
	sum, n := 0, 0
	if hasTop {
		for _, v := range top[:size] {
			sum += int(v)
		}
		n += size
	}
	if hasLeft {
		for _, v := range left[:size] {
			sum += int(v)
		}
		n += size
	}
	if n == 0 {
		return 128
	}
	return byte((sum + n/2) / n)
}

// intra4 encodes a macroblock block by block, each block of 4 by 4
// predicted from the blocks next to it. offset is what the kinds of
// macroblock of this picture begin at.
func (e *encoder) intra4(mx, my int, offset uint32, m *macro) {
	m.reset()
	var r residual
	w := e.mbw * 16
	var top, left [16]byte
	var pred, try [16]byte
	for _, k := range blockAt {
		x0, y0 := k%4*4, k/4*4
		hasTop, hasLeft := e.lumaEdge(mx, my, x0, y0, 4, m, &top, &left)
		at := (my*16+y0)*w + mx*16 + x0
		least := -1
		for mode := 0; mode < 3; mode++ {
			switch {
			case mode == predVertical && hasTop:
				for i := 0; i < 16; i++ {
					try[i] = top[i%4]
				}
			case mode == predHorizontal && hasLeft:
				for i := 0; i < 16; i++ {
					try[i] = left[i/4]
				}
			case mode == predDC:
				dc := dcOf(&top, &left, 4, hasTop, hasLeft)
				for i := range try {
					try[i] = dc
				}
			default:
				continue
			}
			sad := 0
			for i := 0; i < 16; i++ {
				d := int(e.y[at+i/4*w+i%4]) - int(try[i])
				sad += max(d, -d)
			}
			// The mode that is expected takes fewer bits to tell.
			if mode != e.expected(mx, my, k, m) {
				sad += 6
			}
			if least < 0 || sad < least {
				least, pred = sad, try
				m.modes[k] = int8(mode)
			}
		}
		m.nzY[k] = lumaBlock(e.y[at:], w, &pred, m.y[y0*16+x0:], 16, &r.luma[k], e.q, true)
	}
	for q := 0; q < 4; q++ {
		x0, y0 := q%2*2, q/2*2
		if m.nzY[y0*4+x0]|m.nzY[y0*4+x0+1]|m.nzY[y0*4+4+x0]|m.nzY[y0*4+4+x0+1] != 0 {
			r.cbp |= 1 << q
		}
	}
	mode, chroma := e.chromaIntra(mx, my, &r, m)
	r.cbp |= chroma << 4
	b := &m.bits
	b.ue(offset) // mb_type: predicted block by block
	for _, k := range blockAt {
		// prev_intra4x4_pred_mode_flag, or which of the other modes.
		expected := e.expected(mx, my, k, m)
		switch mode := int(m.modes[k]); {
		case mode == expected:
			b.u(1, 1)
		case mode < expected:
			b.u(4, uint32(mode))
		default:
			b.u(4, uint32(mode-1))
		}
	}
	b.ue(uint32(mode)) // intra_chroma_pred_mode
	b.ue(uint32(cbpIntra[r.cbp]))
	if r.cbp != 0 {
		b.se(e.q - e.last) // mb_qp_delta
		m.quant = true
	}
	e.writeLuma(mx, my, &r, m)
	e.writeChroma(mx, my, chroma, &r, m)
}

// expected is the mode that the decoder expects for block k of a
// macroblock: the lower of those of the blocks left of it and above it,
// and DC when one of the two is not there.
func (e *encoder) expected(mx, my, k int, m *macro) int {
	bx, by := k%4, k/4
	left, top := -1, -1
	switch {
	case bx > 0:
		left = int(m.modes[k-1])
	case mx > 0:
		left = int(e.modes[(my*4+by)*e.mbw*4+mx*4-1])
	}
	switch {
	case by > 0:
		top = int(m.modes[k-4])
	case my > 0:
		top = int(e.modes[(my*4-1)*e.mbw*4+mx*4+bx])
	}
	if left < 0 || top < 0 {
		return predDC
	}
	return min(left, top)
}

// intra16 encodes a macroblock that is predicted as a whole from its
// neighbours.
func (e *encoder) intra16(mx, my int, offset uint32, m *macro) {
	m.reset()
	var r residual
	w := e.mbw * 16
	var top, left [16]byte
	hasTop, hasLeft := e.lumaEdge(mx, my, 0, 0, 16, m, &top, &left)
	var pred, try [256]byte
	best, least := predDC, -1
	for mode := 0; mode < 3; mode++ {
		switch {
		case mode == predVertical && hasTop:
			for i := range try {
				try[i] = top[i%16]
			}
		case mode == predHorizontal && hasLeft:
			for i := range try {
				try[i] = left[i/16]
			}
		case mode == predDC:
			dc := dcOf(&top, &left, 16, hasTop, hasLeft)
			for i := range try {
				try[i] = dc
			}
		default:
			continue
		}
		sad := 0
		for i := range try {
			d := int(e.y[(my*16+i/16)*w+mx*16+i%16]) - int(try[i])
			sad += max(d, -d)
		}
		if least < 0 || sad < least {
			least, best, pred = sad, mode, try
		}
	}
	// The blocks, and their first numbers once more together.
	var blocks [16][16]int32
	for k := 0; k < 16; k++ {
		x0, y0 := k%4*4, k/4*4
		for i := 0; i < 16; i++ {
			blocks[k][i] = int32(e.y[(my*16+y0+i/4)*w+mx*16+x0+i%4]) - int32(pred[(y0+i/4)*16+x0+i%4])
		}
		forward(&blocks[k])
		r.dc[k] = blocks[k][0]
	}
	hadamard(&r.dc)
	qp := e.q
	var dc, made [16]int32
	for i, at := range zigzag {
		dc[i] = round(r.dc[at]/2, quantMul[qp%6][0], uint(16+qp/6), true)
		made[at] = dc[i]
	}
	r.dc = dc
	// As the decoder makes the first numbers large again.
	hadamard(&made)
	scale := 16 * dequantMul[qp%6][0]
	down := 6 - qp/6 // not a constant, so the shifts below can go both ways
	for i := range made {
		if down <= 0 {
			made[i] = made[i] * scale << -down
		} else {
			made[i] = (made[i]*scale + 1<<(down-1)) >> down
		}
	}
	// The other numbers are written for all blocks or for none.
	some := false
	shift := uint(15 + qp/6)
	for k := 0; k < 16 && !some; k++ {
		for i := 1; i < 16; i++ {
			if round(blocks[k][zigzag[i]], quantMul[qp%6][placeKind[zigzag[i]]], shift, true) != 0 {
				some = true
				break
			}
		}
	}
	for k := 0; k < 16; k++ {
		x0, y0 := k%4*4, k/4*4
		var block [16]byte
		for i := 0; i < 16; i++ {
			block[i] = pred[(y0+i/4)*16+x0+i%4]
		}
		m.nzY[k] = finish(&blocks[k], &block, m.y[y0*16+x0:], 16, &r.luma[k], qp, true, true, made[k], some)
	}
	mode, chroma := e.chromaIntra(mx, my, &r, m)
	b := &m.bits
	kind := offset + 1 + uint32(best) + 4*uint32(chroma)
	if some {
		kind += 12
	}
	b.ue(kind)         // mb_type
	b.ue(uint32(mode)) // intra_chroma_pred_mode
	b.se(e.q - e.last) // mb_qp_delta
	m.quant = true
	b.block(r.dc[:], around(m.nzY[:], e.nzY, e.mbw, 4, mx, my, 0, 0))
	if some {
		for _, k := range blockAt {
			b.block(r.luma[k][1:], around(m.nzY[:], e.nzY, e.mbw, 4, mx, my, k%4, k/4))
		}
	}
	e.writeChroma(mx, my, chroma, &r, m)
}

// cost is what a way to encode a macroblock costs: how far what the
// decoder makes of it is from the picture, and the bits that it takes,
// weighed as is usual for the quantiser. The way with the lowest cost is
// the one to take: fewer bits are no gain when they leave a smear of what
// was there before.
func (e *encoder) cost(mx, my int, m *macro) float64 {
	w, cw := e.mbw*16, e.mbw*8
	off := 0
	for y := 0; y < 16; y++ {
		row := e.y[(my*16+y)*w+mx*16:]
		for x := 0; x < 16; x++ {
			d := int(row[x]) - int(m.y[y*16+x])
			off += d * d
		}
	}
	for y := 0; y < 8; y++ {
		at := (my*8+y)*cw + mx*8
		for x := 0; x < 8; x++ {
			d := int(e.cb[at+x]) - int(m.cb[y*8+x])
			off += d * d
			d = int(e.cr[at+x]) - int(m.cr[y*8+x])
			off += d * d
		}
	}
	return float64(off) + 0.85*math.Pow(2, float64(e.q-12)/3)*float64(m.size())
}

// quantiser returns the quantiser for a macroblock. Text and the lines of
// windows are a few shades of grey that are far apart, and need precision
// to stay sharp. A macroblock of many shades is part of a photo, and one of
// shades that are close together is a soft part of a picture: both can do
// with less.
func (e *encoder) quantiser(mx, my int) int {
	var seen [256]bool
	shades, low, high := 0, byte(255), byte(0)
	w := e.mbw * 16
	for y := 0; y < 16; y++ {
		for _, v := range e.y[(my*16+y)*w+mx*16 : (my*16+y)*w+mx*16+16] {
			if !seen[v] {
				seen[v] = true
				shades++
				low, high = min(low, v), max(high, v)
			}
		}
	}
	if shades > photoShades || int(high)-int(low) <= softRange {
		return qpPhoto
	}
	return qpText
}

// keep makes a macroblock that was encoded part of the picture: what the
// decoder makes of it, and what the macroblocks after it go by.
func (e *encoder) keep(mx, my int, m *macro) {
	w, cw := e.mbw*16, e.mbw*8
	for y := 0; y < 16; y++ {
		copy(e.ry[(my*16+y)*w+mx*16:], m.y[y*16:y*16+16])
	}
	for y := 0; y < 8; y++ {
		copy(e.rcb[(my*8+y)*cw+mx*8:], m.cb[y*8:y*8+8])
		copy(e.rcr[(my*8+y)*cw+mx*8:], m.cr[y*8:y*8+8])
	}
	for y := 0; y < 4; y++ {
		copy(e.nzY[(my*4+y)*e.mbw*4+mx*4:], m.nzY[y*4:y*4+4])
		copy(e.modes[(my*4+y)*e.mbw*4+mx*4:], m.modes[y*4:y*4+4])
	}
	for y := 0; y < 2; y++ {
		copy(e.nzCb[(my*2+y)*e.mbw*2+mx*2:], m.nzC[0][y*2:y*2+2])
		copy(e.nzCr[(my*2+y)*e.mbw*2+mx*2:], m.nzC[1][y*2:y*2+2])
	}
	i := my*e.mbw + mx
	e.moved[i], e.mvx[i], e.mvy[i] = m.moved, int16(m.vx*4), int16(m.vy*4)
}

// scrolls finds how far what is in the picture has moved up or down since
// the picture before, as a page that is scrolled does: the one or two
// distances, in pixels, at which most of the macroblocks that changed are
// found again. A macroblock can then be taken from there, which costs next
// to nothing.
func (e *encoder) scrolls() []int {
	w, h := e.mbw*16, e.mbh*16
	// How far a macroblock may come from, by the level of the video.
	reach := 511
	if e.level() <= 30 {
		reach = 255
	}
	votes := map[int]int{}
	tried := 0
	step := max(1, e.mbw*e.mbh/4000) // not all of a large picture
	for i := 0; i < e.mbw*e.mbh && tried < 400; i += step {
		mx, my := i%e.mbw, i/e.mbw
		if e.same(mx, my) {
			continue
		}
		// Only what has something to recognise it by: a flat macroblock is
		// found everywhere.
		at := my*16*w + mx*16
		low, high := byte(255), byte(0)
		for y := 0; y < 16; y++ {
			for _, v := range e.y[at+y*w : at+y*w+16] {
				low, high = min(low, v), max(high, v)
			}
		}
		if high-low < 48 {
			continue
		}
		tried++
		for dy := -reach; dy <= reach; dy++ {
			from := my*16 + dy
			if dy == 0 || from < 0 || from+16 > h {
				continue
			}
			found := true
			for y := 0; y < 16 && found; y++ {
				found = string(e.y[at+y*w:at+y*w+16]) == string(e.py[(from+y)*w+mx*16:(from+y)*w+mx*16+16])
			}
			if found {
				votes[dy]++
			}
		}
	}
	var out []int
	for len(out) < 2 {
		best := 0
		for dy, n := range votes {
			if n >= 3 && (best == 0 || n > votes[best] || n == votes[best] && dy < best) {
				best = dy
			}
		}
		if best == 0 {
			break
		}
		out = append(out, best)
		delete(votes, best)
	}
	return out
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
		b.u(1, 0) // no_output_of_prior_pics_flag
		b.u(1, 0) // long_term_reference_flag
	} else {
		b.u(1, 0) // num_ref_idx_active_override_flag
		b.u(1, 0) // ref_pic_list_modification_flag_l0
		b.u(1, 0) // adaptive_ref_pic_marking_mode_flag
	}
	b.se(0) // slice_qp_delta
	b.ue(1) // disable_deblocking_filter_idc: nothing is smoothed

	offset := uint32(0)
	if !key {
		offset = 5 // the kinds of macroblock of a P slice come first
	}
	e.last = qpText
	var scrolls []int
	if !key {
		scrolls = e.scrolls()
	}
	skipped := uint32(0)
	w := e.mbw * 16
	for my := 0; my < e.mbh; my++ {
		for mx := 0; mx < e.mbw; mx++ {
			best, try, i4, i16 := &e.cand[0], &e.cand[1], &e.cand[2], &e.cand[3]
			least := 0.0
			same := false
			if key {
				best = nil
			} else {
				// Taken from the picture before: from where it is, from
				// where the decoder takes a skipped macroblock from, and
				// from where a page that was scrolled has gone.
				e.guess(mx, my)
				same = e.same(mx, my)
				e.q = e.quantiser(mx, my)
				e.inter(mx, my, 0, 0, best, same)
				least = e.cost(mx, my, best)
				places := scrolls
				if e.sx%4 == 0 && e.sy%4 == 0 && (e.sx != 0 || e.sy != 0) {
					places = append([]int{e.sy / 4}, places...)
				}
				for n, dy := range places {
					dx := 0
					if n == 0 && len(places) > len(scrolls) {
						dx = e.sx / 4
					}
					if same && !(dx*4 == e.sx && dy*4 == e.sy) {
						continue // it has not moved: only skipping can be better yet
					}
					e.inter(mx, my, dx, dy, try, false)
					if c := e.cost(mx, my, try); c < least {
						best, try, least = try, best, c
					}
				}
			}
			// Or predicted from its neighbours, unless it is as it was.
			if !same {
				if key {
					e.q = e.quantiser(mx, my)
				}
				e.intra16(mx, my, offset, i16)
				if c := e.cost(mx, my, i16); best == nil || c < least {
					best, least = i16, c
				}
				e.intra4(mx, my, offset, i4)
				if c := e.cost(mx, my, i4); c < least {
					best = i4
				}
			}
			if best.size() == 0 {
				skipped++
				e.keep(mx, my, best)
				continue
			}
			if !key {
				b.ue(skipped)
				skipped = 0
			}
			if best.size() <= 3072 {
				b.add(&best.bits)
				e.keep(mx, my, best)
				if best.quant {
					e.last = e.q
				}
				continue
			}
			// Noise: stored as it is, which is 3072 bits.
			m := try
			m.reset()
			b.ue(offset + 25) // mb_type: I_PCM
			b.align()
			for y := 0; y < 16; y++ {
				o := (my*16+y)*w + mx*16
				b.buf = append(b.buf, e.y[o:o+16]...)
				copy(m.y[y*16:], e.y[o:o+16])
			}
			for p, plane := range [][]byte{e.cb, e.cr} {
				for y := 0; y < 8; y++ {
					o := (my*8+y)*w/2 + mx*8
					b.buf = append(b.buf, plane[o:o+8]...)
					if p == 0 {
						copy(m.cb[y*8:], plane[o:o+8])
					} else {
						copy(m.cr[y*8:], plane[o:o+8])
					}
				}
			}
			for i := range m.nzY {
				m.nzY[i] = 16
			}
			m.nzC = [2][4]uint8{{16, 16, 16, 16}, {16, 16, 16, 16}}
			e.keep(mx, my, m)
		}
	}
	if skipped > 0 {
		b.ue(skipped)
	}
	b.trail()
	e.frames++
	e.sinceKey++
	e.frameNum = (e.frameNum + 1) & 15
	// What the decoder has now is what the next picture is predicted from.
	e.fy, e.ry = e.ry, e.fy
	e.fcb, e.rcb = e.rcb, e.fcb
	e.fcr, e.rcr = e.rcr, e.fcr
	if key {
		return nal(3, nalIDR, b.buf), true
	}
	return nal(2, nalSlice, b.buf), false
}
