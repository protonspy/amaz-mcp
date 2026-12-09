package exdb

import (
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"os"
	"sort"
)

func decodeJPEG(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return jpeg.Decode(f)
}

func writeFile(path string, write func(*os.File) error) error {
	tmp := path + ".part"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if err := write(f); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// sideBySide puts the start and end photos next to each other, with a gap.
func sideBySide(a, b, dst string) error {
	ia, err := decodeJPEG(a)
	if err != nil {
		return err
	}
	ib, err := decodeJPEG(b)
	if err != nil {
		return err
	}
	const gap = 12
	ra, rb := ia.Bounds(), ib.Bounds()
	h := max(ra.Dy(), rb.Dy())
	out := image.NewRGBA(image.Rect(0, 0, ra.Dx()+gap+rb.Dx(), h))
	draw.Draw(out, out.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(out, image.Rect(0, 0, ra.Dx(), ra.Dy()), ia, ra.Min, draw.Src)
	draw.Draw(out, image.Rect(ra.Dx()+gap, 0, ra.Dx()+gap+rb.Dx(), rb.Dy()), ib, rb.Min, draw.Src)
	return writeFile(dst, func(f *os.File) error { return jpeg.Encode(f, out, &jpeg.Options{Quality: 85}) })
}

// halve downsamples by 2 with a box filter (850 px -> 425 px keeps GIFs small).
func halve(src image.Image) *image.RGBA {
	b := src.Bounds()
	w, h := b.Dx()/2, b.Dy()/2
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var r, g, bl uint32
			for dy := 0; dy < 2; dy++ {
				for dx := 0; dx < 2; dx++ {
					cr, cg, cb, _ := src.At(b.Min.X+2*x+dx, b.Min.Y+2*y+dy).RGBA()
					r, g, bl = r+cr, g+cg, bl+cb
				}
			}
			out.SetRGBA(x, y, color.RGBA{uint8(r / 4 >> 8), uint8(g / 4 >> 8), uint8(bl / 4 >> 8), 255})
		}
	}
	return out
}

// animation alternates the frames (1 s each, looping) with one shared
// median-cut palette, so photos do not band like a fixed web palette.
func animation(frames []string, dst string) error {
	var imgs []*image.RGBA
	for _, p := range frames {
		im, err := decodeJPEG(p)
		if err != nil {
			return err
		}
		imgs = append(imgs, halve(im))
	}
	pal := medianCut(imgs, 256)
	g := &gif.GIF{LoopCount: 0}
	bounds := imgs[0].Bounds()
	for _, im := range imgs {
		pm := image.NewPaletted(bounds, pal)
		draw.FloydSteinberg.Draw(pm, bounds, im, im.Bounds().Min)
		g.Image = append(g.Image, pm)
		g.Delay = append(g.Delay, 100)
	}
	return writeFile(dst, func(f *os.File) error { return gif.EncodeAll(f, g) })
}

type box struct{ px [][3]uint8 }

func (b box) span() (int, int) {
	var lo, hi [3]uint8
	lo = [3]uint8{255, 255, 255}
	for _, p := range b.px {
		for c := 0; c < 3; c++ {
			lo[c] = min(lo[c], p[c])
			hi[c] = max(hi[c], p[c])
		}
	}
	best, rng := 0, -1
	for c := 0; c < 3; c++ {
		if d := int(hi[c]) - int(lo[c]); d > rng {
			best, rng = c, d
		}
	}
	return best, rng
}

func medianCut(imgs []*image.RGBA, n int) color.Palette {
	var px [][3]uint8
	for _, im := range imgs {
		b := im.Bounds()
		for y := b.Min.Y; y < b.Max.Y; y += 2 {
			for x := b.Min.X; x < b.Max.X; x += 2 {
				c := im.RGBAAt(x, y)
				px = append(px, [3]uint8{c.R, c.G, c.B})
			}
		}
	}
	boxes := []box{{px}}
	for len(boxes) < n {
		idx, ch, best := -1, 0, 0
		for i, b := range boxes {
			if len(b.px) < 2 {
				continue
			}
			c, r := b.span()
			if r*len(b.px) > best {
				idx, ch, best = i, c, r*len(b.px)
			}
		}
		if idx < 0 {
			break
		}
		b := boxes[idx].px
		sort.Slice(b, func(i, j int) bool { return b[i][ch] < b[j][ch] })
		mid := len(b) / 2
		boxes[idx] = box{b[:mid]}
		boxes = append(boxes, box{b[mid:]})
	}
	pal := make(color.Palette, 0, len(boxes))
	for _, b := range boxes {
		var r, g, bl int
		for _, p := range b.px {
			r, g, bl = r+int(p[0]), g+int(p[1]), bl+int(p[2])
		}
		k := max(len(b.px), 1)
		pal = append(pal, color.RGBA{uint8(r / k), uint8(g / k), uint8(bl / k), 255})
	}
	return pal
}
