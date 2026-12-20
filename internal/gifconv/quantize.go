package gifconv

import (
	"slices"
)

// Pure-Go approximation of Pillow MEDIANCUT quantisation: pixels are bucketed
// into a 5-bit-per-channel RGB histogram, the histogram bins are median-cut
// into at most N boxes, each box becomes its weighted mean colour, and the
// reported error is the count-weighted mean absolute RGB error when every bin
// is mapped to its nearest palette colour.
const (
	quantBits   = 5
	quantLevels = 1 << quantBits
	quantBins   = 1 << (3 * quantBits)
)

type colorEntry struct {
	r, g, b uint8
	count   uint32
}

func buildColorHistogram(frame []byte) ([]colorEntry, uint64) {
	var counts [quantBins]uint32
	var sr, sg, sb [quantBins]uint32
	var total uint64
	for i := 0; i+2 < len(frame); i += 3 {
		r, g, b := uint32(frame[i]), uint32(frame[i+1]), uint32(frame[i+2])
		idx := ((r >> (8 - quantBits)) << (2 * quantBits)) | ((g >> (8 - quantBits)) << quantBits) | (b >> (8 - quantBits))
		counts[idx]++
		sr[idx] += r
		sg[idx] += g
		sb[idx] += b
		total++
	}
	entries := make([]colorEntry, 0, 1024)
	for i := 0; i < quantBins; i++ {
		c := counts[i]
		if c == 0 {
			continue
		}
		entries = append(entries, colorEntry{
			r:     uint8((sr[i] + c/2) / c),
			g:     uint8((sg[i] + c/2) / c),
			b:     uint8((sb[i] + c/2) / c),
			count: c,
		})
	}
	return entries, total
}

type colorBox struct {
	entries                            []colorEntry
	total                              uint64
	rMin, rMax, gMin, gMax, bMin, bMax uint8
}

func newColorBox(entries []colorEntry) colorBox {
	b := colorBox{entries: entries}
	for i, e := range entries {
		if i == 0 {
			b.rMin, b.rMax = e.r, e.r
			b.gMin, b.gMax = e.g, e.g
			b.bMin, b.bMax = e.b, e.b
		} else {
			if e.r < b.rMin {
				b.rMin = e.r
			}
			if e.r > b.rMax {
				b.rMax = e.r
			}
			if e.g < b.gMin {
				b.gMin = e.g
			}
			if e.g > b.gMax {
				b.gMax = e.g
			}
			if e.b < b.bMin {
				b.bMin = e.b
			}
			if e.b > b.bMax {
				b.bMax = e.b
			}
		}
		b.total += uint64(e.count)
	}
	return b
}

func (b *colorBox) ranges() (int, int, int) {
	return int(b.rMax) - int(b.rMin), int(b.gMax) - int(b.gMin), int(b.bMax) - int(b.bMin)
}

func (b *colorBox) maxRange() int {
	r, g, bl := b.ranges()
	if g > r {
		r = g
	}
	if bl > r {
		r = bl
	}
	return r
}

func (b *colorBox) splitChannel() int {
	r, g, bl := b.ranges()
	switch {
	case r >= g && r >= bl:
		return 0
	case g >= bl:
		return 1
	default:
		return 2
	}
}

func channelValue(e colorEntry, ch int) uint8 {
	switch ch {
	case 0:
		return e.r
	case 1:
		return e.g
	default:
		return e.b
	}
}

func compareEntries(a, c colorEntry, ch int) int {
	av, cv := channelValue(a, ch), channelValue(c, ch)
	if av != cv {
		if av < cv {
			return -1
		}
		return 1
	}
	if a.r != c.r {
		if a.r < c.r {
			return -1
		}
		return 1
	}
	if a.g != c.g {
		if a.g < c.g {
			return -1
		}
		return 1
	}
	if a.b != c.b {
		if a.b < c.b {
			return -1
		}
		return 1
	}
	return 0
}

// split sorts the box along its longest channel and cuts at the weighted median.
func (b *colorBox) split() (colorBox, colorBox) {
	ch := b.splitChannel()
	slices.SortFunc(b.entries, func(a, c colorEntry) int { return compareEntries(a, c, ch) })
	half := b.total / 2
	if half == 0 {
		half = 1
	}
	var acc uint64
	split := len(b.entries) - 1
	if split < 1 {
		split = 1
	}
	for i := 0; i < len(b.entries)-1; i++ {
		acc += uint64(b.entries[i].count)
		if acc >= half {
			split = i + 1
			break
		}
	}
	if split > len(b.entries)-1 {
		split = len(b.entries) - 1
	}
	return newColorBox(b.entries[:split]), newColorBox(b.entries[split:])
}

func (b *colorBox) mean() [3]uint8 {
	var sr, sg, sb, n uint64
	for _, e := range b.entries {
		c := uint64(e.count)
		n += c
		sr += uint64(e.r) * c
		sg += uint64(e.g) * c
		sb += uint64(e.b) * c
	}
	if n == 0 {
		return [3]uint8{}
	}
	return [3]uint8{uint8((sr + n/2) / n), uint8((sg + n/2) / n), uint8((sb + n/2) / n)}
}

// medianCutPalette builds at most maxColors representative colours. The input
// slice is copied because splitting sorts boxes in place.
func medianCutPalette(entries []colorEntry, maxColors int) [][3]uint8 {
	if len(entries) == 0 {
		return nil
	}
	if maxColors < 1 {
		maxColors = 1
	}
	work := append([]colorEntry(nil), entries...)
	boxes := []colorBox{newColorBox(work)}
	for len(boxes) < maxColors {
		pick := -1
		pickRange := 0
		var pickTotal uint64
		for i := range boxes {
			r := boxes[i].maxRange()
			if r == 0 {
				continue
			}
			if pick < 0 || r > pickRange || (r == pickRange && boxes[i].total > pickTotal) {
				pick, pickRange, pickTotal = i, r, boxes[i].total
			}
		}
		if pick < 0 {
			break
		}
		left, right := boxes[pick].split()
		if len(left.entries) == 0 || len(right.entries) == 0 {
			break
		}
		boxes[pick] = left
		boxes = append(boxes, right)
	}
	palette := make([][3]uint8, 0, len(boxes))
	seen := make(map[uint32]bool, len(boxes))
	for i := range boxes {
		p := boxes[i].mean()
		key := uint32(p[0])<<16 | uint32(p[1])<<8 | uint32(p[2])
		if seen[key] {
			continue
		}
		seen[key] = true
		palette = append(palette, p)
	}
	return palette
}

// quantizationMAE is the mean absolute RGB error over all pixels, weighting
// each histogram bin by its pixel count and mapping it to the nearest palette
// colour (squared Euclidean distance, like a palette lookup).
func quantizationMAE(entries []colorEntry, total uint64, palette [][3]uint8) float64 {
	if total == 0 || len(entries) == 0 || len(palette) == 0 {
		return 0
	}
	var diffSum float64
	for _, e := range entries {
		bestDist := int32(1 << 30)
		bestAbs := int32(0)
		for _, p := range palette {
			dr := int32(e.r) - int32(p[0])
			dg := int32(e.g) - int32(p[1])
			db := int32(e.b) - int32(p[2])
			dist := dr*dr + dg*dg + db*db
			if dist < bestDist {
				bestDist = dist
				ar, ag, ab := dr, dg, db
				if ar < 0 {
					ar = -ar
				}
				if ag < 0 {
					ag = -ag
				}
				if ab < 0 {
					ab = -ab
				}
				bestAbs = ar + ag + ab
			}
		}
		diffSum += float64(e.count) * float64(bestAbs)
	}
	return diffSum / (float64(total) * 3.0)
}

type colorRow struct {
	Colors int
	MAE    float64
}

// sampleIndexes reproduces numpy.linspace(0, n-1, count).astype(int):
// truncating, de-duplicated and sorted. count is capped to n by the caller.
func sampleIndexes(n, count int) []int {
	if n <= 0 || count <= 0 {
		return nil
	}
	if count > n {
		count = n
	}
	if count == 1 {
		return []int{0}
	}
	step := float64(n-1) / float64(count-1)
	seen := make(map[int]bool, count)
	out := make([]int, 0, count)
	for i := 0; i < count; i++ {
		idx := int(float64(i) * step)
		if idx >= n {
			idx = n - 1
		}
		if !seen[idx] {
			seen[idx] = true
			out = append(out, idx)
		}
	}
	slices.Sort(out)
	return out
}

// decideColors is the pure-Go counterpart of _decide_colors. It measures the
// mean quantisation MAE over up to SampleFrames evenly spaced frames for each
// candidate at or above minColors and chooses the first candidate at or below
// hi, falling back to 256. The full table is returned for the legacy logs.
func decideColors(frames [][]byte, hi float64, minColors int) (int, []colorRow) {
	if len(frames) == 0 {
		return FinalColors, []colorRow{}
	}
	count := SampleFrames
	if count > len(frames) {
		count = len(frames)
	}
	idxs := sampleIndexes(len(frames), count)
	type frameHist struct {
		entries []colorEntry
		total   uint64
	}
	hists := make([]frameHist, 0, len(idxs))
	for _, idx := range idxs {
		entries, total := buildColorHistogram(frames[idx])
		hists = append(hists, frameHist{entries: entries, total: total})
	}
	table := make([]colorRow, 0, len(ColorCandidates))
	for _, c := range ColorCandidates {
		if c < minColors {
			continue
		}
		var sum float64
		for _, h := range hists {
			var mae float64
			if len(h.entries) > c {
				palette := medianCutPalette(h.entries, c)
				mae = quantizationMAE(h.entries, h.total, palette)
			}
			sum += mae
		}
		avg := 0.0
		if len(hists) > 0 {
			avg = sum / float64(len(hists))
		}
		table = append(table, colorRow{Colors: c, MAE: avg})
	}
	chosen := FinalColors
	for _, row := range table {
		if row.MAE <= hi {
			chosen = row.Colors
			if chosen < minColors {
				chosen = minColors
			}
			break
		}
	}
	return chosen, table
}
