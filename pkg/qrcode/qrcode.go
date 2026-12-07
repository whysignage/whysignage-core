package qrcode

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Matrix represents a rendered QR Code grid (true = dark module).
type Matrix struct {
	Version int
	Size    int
	Modules [][]bool
}

type versionSpec struct {
	version    int
	dataBytes  int
	ecPerBlock int
	g1Blocks   int
	g1Data     int
	g2Blocks   int
	g2Data     int
	remainder  int
	align      []int
}

// ISO/IEC 18004 Error Correction Level M specifications for Versions 1..10.
var ecMSpecs = []versionSpec{
	{version: 1, dataBytes: 16, ecPerBlock: 10, g1Blocks: 1, g1Data: 16, remainder: 0, align: nil},
	{version: 2, dataBytes: 28, ecPerBlock: 16, g1Blocks: 1, g1Data: 28, remainder: 7, align: []int{6, 18}},
	{version: 3, dataBytes: 44, ecPerBlock: 26, g1Blocks: 1, g1Data: 44, remainder: 7, align: []int{6, 22}},
	{version: 4, dataBytes: 64, ecPerBlock: 18, g1Blocks: 2, g1Data: 32, remainder: 7, align: []int{6, 26}},
	{version: 5, dataBytes: 86, ecPerBlock: 24, g1Blocks: 2, g1Data: 43, remainder: 7, align: []int{6, 30}},
	{version: 6, dataBytes: 108, ecPerBlock: 16, g1Blocks: 4, g1Data: 27, remainder: 7, align: []int{6, 34}},
	{version: 7, dataBytes: 124, ecPerBlock: 18, g1Blocks: 4, g1Data: 31, remainder: 0, align: []int{6, 22, 38}},
	{version: 8, dataBytes: 154, ecPerBlock: 22, g1Blocks: 2, g1Data: 38, g2Blocks: 2, g2Data: 39, remainder: 0, align: []int{6, 24, 42}},
	{version: 9, dataBytes: 182, ecPerBlock: 22, g1Blocks: 3, g1Data: 36, g2Blocks: 2, g2Data: 37, remainder: 0, align: []int{6, 26, 46}},
	{version: 10, dataBytes: 216, ecPerBlock: 26, g1Blocks: 4, g1Data: 43, g2Blocks: 1, g2Data: 44, remainder: 0, align: []int{6, 28, 50}},
}

var gfExp [512]byte
var gfLog [256]byte

func init() {
	x := 1
	for i := 0; i < 255; i++ {
		gfExp[i] = byte(x)
		gfLog[x] = byte(i)
		x <<= 1
		if x&0x100 != 0 {
			x ^= 0x11d
		}
	}
	for i := 255; i < 512; i++ {
		gfExp[i] = gfExp[i-255]
	}
}

func gfMul(a, b byte) byte {
	if a == 0 || b == 0 {
		return 0
	}
	return gfExp[int(gfLog[a])+int(gfLog[b])]
}

func rsGeneratorPoly(degree int) []byte {
	poly := []byte{1}
	for i := 0; i < degree; i++ {
		next := make([]byte, len(poly)+1)
		factor := gfExp[i]
		for j, coef := range poly {
			next[j] ^= coef
			next[j+1] ^= gfMul(coef, factor)
		}
		poly = next
	}
	return poly
}

func rsRemainder(data []byte, ecCount int) []byte {
	gen := rsGeneratorPoly(ecCount)
	rem := make([]byte, ecCount)
	for _, b := range data {
		factor := b ^ rem[0]
		copy(rem, rem[1:])
		rem[ecCount-1] = 0
		for j := 0; j < ecCount; j++ {
			rem[j] ^= gfMul(gen[j+1], factor)
		}
	}
	return rem
}

type bitBuffer struct {
	bytes  []byte
	bitLen int
}

func (b *bitBuffer) appendBits(val uint32, length int) {
	for i := length - 1; i >= 0; i-- {
		bit := byte((val >> uint(i)) & 1)
		if b.bitLen%8 == 0 {
			b.bytes = append(b.bytes, 0)
		}
		if bit == 1 {
			b.bytes[len(b.bytes)-1] |= 1 << uint(7-(b.bitLen%8))
		}
		b.bitLen++
	}
}

func chooseSpec(payloadLen int) (versionSpec, error) {
	for _, spec := range ecMSpecs {
		countBits := 8
		if spec.version >= 10 {
			countBits = 16
		}
		neededBits := 4 + countBits + payloadLen*8
		if neededBits <= spec.dataBytes*8 {
			return spec, nil
		}
	}
	return versionSpec{}, errors.New("qr payload exceeds maximum supported version 10 capacity (213 bytes)")
}

func buildCodewords(raw []byte, spec versionSpec) []byte {
	var bb bitBuffer
	// Byte mode indicator (0100)
	bb.appendBits(0b0100, 4)
	countBits := 8
	if spec.version >= 10 {
		countBits = 16
	}
	bb.appendBits(uint32(len(raw)), countBits)
	for _, ch := range raw {
		bb.appendBits(uint32(ch), 8)
	}
	capBits := spec.dataBytes * 8
	term := min(4, capBits-bb.bitLen)
	bb.appendBits(0, term)
	if bb.bitLen%8 != 0 {
		bb.appendBits(0, 8-(bb.bitLen%8))
	}
	padToggle := false
	for len(bb.bytes) < spec.dataBytes {
		if !padToggle {
			bb.bytes = append(bb.bytes, 0xec)
		} else {
			bb.bytes = append(bb.bytes, 0x11)
		}
		padToggle = !padToggle
	}

	totalBlocks := spec.g1Blocks + spec.g2Blocks
	dataBlocks := make([][]byte, totalBlocks)
	ecBlocks := make([][]byte, totalBlocks)
	offset := 0
	for i := 0; i < totalBlocks; i++ {
		sz := spec.g1Data
		if i >= spec.g1Blocks {
			sz = spec.g2Data
		}
		blk := append([]byte(nil), bb.bytes[offset:offset+sz]...)
		dataBlocks[i] = blk
		ecBlocks[i] = rsRemainder(blk, spec.ecPerBlock)
		offset += sz
	}

	maxDataLen := max(spec.g1Data, spec.g2Data)
	out := make([]byte, 0, spec.dataBytes+totalBlocks*spec.ecPerBlock)
	for col := 0; col < maxDataLen; col++ {
		for b := 0; b < totalBlocks; b++ {
			if col < len(dataBlocks[b]) {
				out = append(out, dataBlocks[b][col])
			}
		}
	}
	for col := 0; col < spec.ecPerBlock; col++ {
		for b := 0; b < totalBlocks; b++ {
			out = append(out, ecBlocks[b][col])
		}
	}
	return out
}

func formatBitsECM(mask int) uint16 {
	// EC Level M = 00
	data := uint32(mask & 0x7)
	rem := data << 10
	const gen = uint32(0x537)
	for i := 14; i >= 10; i-- {
		if (rem>>uint(i))&1 != 0 {
			rem ^= gen << uint(i-10)
		}
	}
	return uint16(((data << 10) | rem) ^ 0x5412)
}

func versionBits(version int) uint32 {
	data := uint32(version)
	rem := data << 12
	const gen = uint32(0x1f25)
	for i := 17; i >= 12; i-- {
		if (rem>>uint(i))&1 != 0 {
			rem ^= gen << uint(i-12)
		}
	}
	return (data << 12) | rem
}

type builder struct {
	size int
	dark [][]bool
	fn   [][]bool
}

func newBuilder(size int) *builder {
	dark := make([][]bool, size)
	fn := make([][]bool, size)
	for i := 0; i < size; i++ {
		dark[i] = make([]bool, size)
		fn[i] = make([]bool, size)
	}
	return &builder{size: size, dark: dark, fn: fn}
}

func (b *builder) setFn(r, c int, val bool) {
	if r < 0 || c < 0 || r >= b.size || c >= b.size {
		return
	}
	b.dark[r][c] = val
	b.fn[r][c] = true
}

func (b *builder) drawFinder(top, left int) {
	for dr := -1; dr <= 7; dr++ {
		for dc := -1; dc <= 7; dc++ {
			r, c := top+dr, left+dc
			if r < 0 || c < 0 || r >= b.size || c >= b.size {
				continue
			}
			isBorder := dr == -1 || dr == 7 || dc == -1 || dc == 7
			if isBorder {
				b.setFn(r, c, false)
				continue
			}
			ring := dr == 0 || dr == 6 || dc == 0 || dc == 6
			center := dr >= 2 && dr <= 4 && dc >= 2 && dc <= 4
			b.setFn(r, c, ring || center)
		}
	}
}

func (b *builder) drawAlignment(cr, cc int) {
	for dr := -2; dr <= 2; dr++ {
		for dc := -2; dc <= 2; dc++ {
			val := dr == -2 || dr == 2 || dc == -2 || dc == 2 || (dr == 0 && dc == 0)
			b.setFn(cr+dr, cc+dc, val)
		}
	}
}

func (b *builder) drawFunctions(spec versionSpec) {
	b.drawFinder(0, 0)
	b.drawFinder(0, b.size-7)
	b.drawFinder(b.size-7, 0)

	// Alignment patterns
	for _, r := range spec.align {
		for _, c := range spec.align {
			if (r < 9 && c < 9) || (r < 9 && c >= b.size-8) || (r >= b.size-8 && c < 9) {
				continue
			}
			b.drawAlignment(r, c)
		}
	}

	// Timing patterns
	for i := 8; i < b.size-8; i++ {
		val := i%2 == 0
		if !b.fn[6][i] {
			b.setFn(6, i, val)
		}
		if !b.fn[i][6] {
			b.setFn(i, 6, val)
		}
	}

	// Dark module
	b.setFn(b.size-8, 8, true)

	// Reserve format info cells
	for i := 0; i < 9; i++ {
		if i != 6 {
			b.setFn(8, i, false)
			b.setFn(i, 8, false)
		}
	}
	for i := 0; i < 8; i++ {
		b.setFn(8, b.size-1-i, false)
		if i < 7 {
			b.setFn(b.size-1-i, 8, false)
		}
	}

	// Version info for Version >= 7
	if spec.version >= 7 {
		vBits := versionBits(spec.version)
		for i := 0; i < 18; i++ {
			bit := ((vBits >> uint(i)) & 1) != 0
			r := i / 3
			c := b.size - 11 + (i % 3)
			b.setFn(r, c, bit)
			b.setFn(c, r, bit)
		}
	}
}

func (b *builder) drawFormat(mask int) {
	bits := formatBitsECM(mask)
	for i := 0; i < 15; i++ {
		val := ((bits >> uint(i)) & 1) != 0
		// Copy 1: top-left corner
		if i < 6 {
			b.dark[i][8] = val
		} else if i < 8 {
			b.dark[i+1][8] = val
		} else {
			b.dark[8][14-i] = val
		}
		// Copy 2: top-right and bottom-left
		if i < 8 {
			b.dark[8][b.size-1-i] = val
		} else {
			b.dark[b.size-15+i][8] = val
		}
	}
}

func maskBit(mask, r, c int) bool {
	switch mask {
	case 0:
		return (r+c)%2 == 0
	case 1:
		return r%2 == 0
	case 2:
		return c%3 == 0
	case 3:
		return (r+c)%3 == 0
	case 4:
		return (r/2+c/3)%2 == 0
	case 5:
		return (r*c)%2+(r*c)%3 == 0
	case 6:
		return ((r*c)%2+(r*c)%3)%2 == 0
	case 7:
		return ((r+c)%2+(r*c)%3)%2 == 0
	default:
		return false
	}
}

func (b *builder) placeData(codewords []byte, remainder int, mask int) {
	totalBits := len(codewords)*8 + remainder
	bitIdx := 0
	upward := true
	for col := b.size - 1; col >= 1; col -= 2 {
		if col == 6 {
			col--
		}
		for step := 0; step < b.size; step++ {
			row := step
			if upward {
				row = b.size - 1 - step
			}
			for dx := 0; dx < 2; dx++ {
				c := col - dx
				if b.fn[row][c] {
					continue
				}
				var bit bool
				if bitIdx < len(codewords)*8 {
					bit = ((codewords[bitIdx/8] >> uint(7-(bitIdx%8))) & 1) != 0
				}
				bitIdx++
				if maskBit(mask, row, c) {
					bit = !bit
				}
				b.dark[row][c] = bit
			}
		}
		upward = !upward
	}
	_ = totalBits
}

func penaltyScore(grid [][]bool) int {
	n := len(grid)
	score := 0

	// N1: 5+ consecutive same-color modules in row/col
	for r := 0; r < n; r++ {
		runColor := grid[r][0]
		runLen := 1
		for c := 1; c < n; c++ {
			if grid[r][c] == runColor {
				runLen++
			} else {
				if runLen >= 5 {
					score += 3 + (runLen - 5)
				}
				runColor = grid[r][c]
				runLen = 1
			}
		}
		if runLen >= 5 {
			score += 3 + (runLen - 5)
		}
	}
	for c := 0; c < n; c++ {
		runColor := grid[0][c]
		runLen := 1
		for r := 1; r < n; r++ {
			if grid[r][c] == runColor {
				runLen++
			} else {
				if runLen >= 5 {
					score += 3 + (runLen - 5)
				}
				runColor = grid[r][c]
				runLen = 1
			}
		}
		if runLen >= 5 {
			score += 3 + (runLen - 5)
		}
	}

	// N2: 2x2 blocks of same color
	for r := 0; r < n-1; r++ {
		for c := 0; c < n-1; c++ {
			v := grid[r][c]
			if grid[r][c+1] == v && grid[r+1][c] == v && grid[r+1][c+1] == v {
				score += 3
			}
		}
	}

	// N3: 1:1:3:1:1 finder-like ratio preceded or followed by 4 light modules
	matchPattern := func(line []bool, start int) bool {
		// 1011101 with 4 zeros on left or right (11 modules)
		p1 := [11]bool{true, false, true, true, true, false, true, false, false, false, false}
		p2 := [11]bool{false, false, false, false, true, false, true, true, true, false, true}
		m1, m2 := true, true
		for i := 0; i < 11; i++ {
			if line[start+i] != p1[i] {
				m1 = false
			}
			if line[start+i] != p2[i] {
				m2 = false
			}
		}
		return m1 || m2
	}
	colBuf := make([]bool, n)
	for r := 0; r < n; r++ {
		for c := 0; c <= n-11; c++ {
			if matchPattern(grid[r], c) {
				score += 40
			}
		}
	}
	for c := 0; c < n; c++ {
		for r := 0; r < n; r++ {
			colBuf[r] = grid[r][c]
		}
		for r := 0; r <= n-11; r++ {
			if matchPattern(colBuf, r) {
				score += 40
			}
		}
	}

	// N4: dark module ratio deviation from 50%
	darkCount := 0
	for r := 0; r < n; r++ {
		for c := 0; c < n; c++ {
			if grid[r][c] {
				darkCount++
			}
		}
	}
	pct := (darkCount * 100) / (n * n)
	prev5 := (pct / 5) * 5
	next5 := prev5 + 5
	dev := min(absInt(prev5-50)/5, absInt(next5-50)/5)
	score += dev * 10
	return score
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// Encode encodes data into an ISO/IEC 18004 QR Code matrix using Error Correction Level M.
func Encode(data string) (*Matrix, error) {
	raw := []byte(data)
	spec, err := chooseSpec(len(raw))
	if err != nil {
		return nil, err
	}
	codewords := buildCodewords(raw, spec)
	size := 17 + 4*spec.version

	bestMask := 0
	bestScore := int(^uint(0) >> 1)
	var bestGrid [][]bool

	for mask := 0; mask < 8; mask++ {
		b := newBuilder(size)
		b.drawFunctions(spec)
		b.placeData(codewords, spec.remainder, mask)
		b.drawFormat(mask)
		s := penaltyScore(b.dark)
		if s < bestScore {
			bestScore = s
			bestMask = mask
			bestGrid = b.dark
		}
	}
	_ = bestMask
	return &Matrix{
		Version: spec.version,
		Size:    size,
		Modules: bestGrid,
	}, nil
}

// RenderSVG encodes data into a crisp, dependency-free SVG QR Code image.
func RenderSVG(data string, quietZone int) (string, error) {
	if quietZone < 0 {
		quietZone = 4
	}
	m, err := Encode(data)
	if err != nil {
		return "", err
	}
	total := m.Size + quietZone*2
	var pathBuf strings.Builder
	pathBuf.Grow(m.Size * m.Size * 8)
	for r := 0; r < m.Size; r++ {
		for c := 0; c < m.Size; c++ {
			if m.Modules[r][c] {
				pathBuf.WriteByte('M')
				pathBuf.WriteString(strconv.Itoa(c + quietZone))
				pathBuf.WriteByte(',')
				pathBuf.WriteString(strconv.Itoa(r + quietZone))
				pathBuf.WriteString("h1v1h-1z")
			}
		}
	}
	return fmt.Sprintf(
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges" role="img" aria-label="QR Code"><rect width="%d" height="%d" fill="#ffffff"/><path fill="#000000" d="%s"/></svg>`,
		total, total, total, total, pathBuf.String(),
	), nil
}
