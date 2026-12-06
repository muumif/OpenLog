package worldmap

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/binary"
	"image"
	"image/color"
	"io"
	"math"
	"sync"

	"golang.org/x/image/vector"
)

// earthData is the coastline, lake and country border outline from
// Natural Earth (public domain, naturalearthdata.com), 1:50m, packed by
// scripts/mkearth.
//
//go:embed earth.bin.gz
var earthData []byte

// Outline kinds, painted in file order.
const (
	kindLand   = 1
	kindWater  = 2
	kindBorder = 3
)

// shape is one ring (land, water) or line (border) in degrees, with its
// bounding box.
type shape struct {
	kind                           byte
	lon                            []float32
	lat                            []float32
	minLon, maxLon, minLat, maxLat float32
}

var shapes = sync.OnceValue(func() []shape {
	zr, err := gzip.NewReader(bytes.NewReader(earthData))
	if err != nil {
		panic("worldmap: earth outline: " + err.Error())
	}
	raw, err := io.ReadAll(zr)
	if err != nil {
		panic("worldmap: earth outline: " + err.Error())
	}
	r := bytes.NewReader(raw)
	var out []shape
	for {
		kind, err := r.ReadByte()
		if err != nil {
			return out
		}
		n, _ := binary.ReadUvarint(r)
		s := shape{kind: kind, lon: make([]float32, n), lat: make([]float32, n)}
		var x, y int64
		s.minLon, s.maxLon, s.minLat, s.maxLat = 180, -180, 90, -90
		for i := range s.lon {
			dx, _ := binary.ReadVarint(r)
			dy, _ := binary.ReadVarint(r)
			x, y = x+dx, y+dy
			s.lon[i], s.lat[i] = float32(x)/100, float32(y)/100
			s.minLon, s.maxLon = min(s.minLon, s.lon[i]), max(s.maxLon, s.lon[i])
			s.minLat, s.maxLat = min(s.minLat, s.lat[i]), max(s.maxLat, s.lat[i])
		}
		out = append(out, s)
	}
})

// Day colours of the map; the gray line and night layers are darker
// shades of them.
var (
	oceanColor  = color.RGBA{0x2e, 0x62, 0x94, 0xff}
	gridColor   = color.RGBA{0x3f, 0x74, 0xa6, 0xff}
	landColor   = color.RGBA{0x76, 0x9e, 0x54, 0xff}
	borderColor = color.RGBA{0x4a, 0x63, 0x36, 0xff}
)

// Layers are the equirectangular earth by day, in the gray line and at
// night, all of one size.
type Layers struct{ Day, Gray, Night *image.RGBA }

// drawEarth paints the three layers of view v: ocean with a graticule,
// land and lakes, country borders. Shapes outside the view are skipped;
// a view across 180° draws the shapes near it once on each side.
func drawEarth(v view) *Layers {
	w, h := v.w, v.h
	day := image.NewRGBA(image.Rect(0, 0, w, h))
	fill(day, oceanColor)
	west, east := v.west, v.west+v.lonSpan()
	south := v.north - float64(h)/v.sy
	xy := func(lon, lat, off float64) pt {
		return pt{float32((lon + off - west) * v.sx), float32((v.north - lat) * v.sy)}
	}
	width := float32(max(1, (w+h)/1500))

	grid := vector.NewRasterizer(w, h)
	step := v.gridStep()
	for lon := math.Ceil(west/step) * step; lon <= east; lon += step {
		strokeLine(grid, []pt{xy(lon, v.north, 0), xy(lon, south, 0)}, width)
	}
	for lat := math.Ceil(south/step) * step; lat <= v.north; lat += step {
		if lat > -90 && lat < 90 {
			strokeLine(grid, []pt{xy(west, lat, 0), xy(east, lat, 0)}, width)
		}
	}
	grid.Draw(day, day.Bounds(), image.NewUniform(gridColor), image.Point{})

	all := shapes()
	for i := 0; i < len(all); {
		// Consecutive shapes of one kind are painted as one layer.
		j := i
		r := vector.NewRasterizer(w, h)
		for ; j < len(all) && all[j].kind == all[i].kind; j++ {
			s := all[j]
			if float64(s.maxLat) < south || float64(s.minLat) > v.north {
				continue
			}
			for _, off := range []float64{-360, 0, 360} {
				if float64(s.maxLon)+off < west || float64(s.minLon)+off > east {
					continue
				}
				pts := make([]pt, len(s.lon))
				for k := range pts {
					pts[k] = xy(float64(s.lon[k]), float64(s.lat[k]), off)
				}
				if s.kind == kindBorder {
					strokeLine(r, pts, width)
				} else {
					fillPath(r, pts)
				}
			}
		}
		c := landColor
		switch all[i].kind {
		case kindWater:
			c = oceanColor
		case kindBorder:
			c = borderColor
		}
		r.Draw(day, day.Bounds(), image.NewUniform(c), image.Point{})
		i = j
	}
	return &Layers{
		Day:   day,
		Gray:  shade(day, 0.62, 0.62, 0.68, 6, 8, 18),
		Night: shade(day, 0.26, 0.28, 0.36, 4, 6, 26),
	}
}

// shade scales each channel and adds an offset: the gray line and night
// versions of the day picture.
func shade(src *image.RGBA, fr, fg, fb float64, ar, ag, ab uint8) *image.RGBA {
	out := image.NewRGBA(src.Bounds())
	for i := 0; i < len(src.Pix); i += 4 {
		out.Pix[i] = uint8(float64(src.Pix[i])*fr) + ar
		out.Pix[i+1] = uint8(float64(src.Pix[i+1])*fg) + ag
		out.Pix[i+2] = uint8(float64(src.Pix[i+2])*fb) + ab
		out.Pix[i+3] = 0xff
	}
	return out
}

func fill(img *image.RGBA, c color.RGBA) {
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = c.R, c.G, c.B, c.A
	}
}

// pt is a point in map pixels.
type pt struct{ X, Y float32 }

// fillPath adds a closed polygon to r.
func fillPath(r *vector.Rasterizer, pts []pt) {
	if len(pts) < 3 {
		return
	}
	r.MoveTo(pts[0].X, pts[0].Y)
	for _, p := range pts[1:] {
		r.LineTo(p.X, p.Y)
	}
	r.ClosePath()
}

// strokeLine adds a polyline width pixels wide to r, one quad per segment.
func strokeLine(r *vector.Rasterizer, pts []pt, width float32) {
	for i := 1; i < len(pts); i++ {
		a, b := pts[i-1], pts[i]
		dx, dy := b.X-a.X, b.Y-a.Y
		l := float32(math.Hypot(float64(dx), float64(dy)))
		if l == 0 {
			continue
		}
		nx, ny := -dy/l*width/2, dx/l*width/2
		r.MoveTo(a.X+nx, a.Y+ny)
		r.LineTo(b.X+nx, b.Y+ny)
		r.LineTo(b.X-nx, b.Y-ny)
		r.LineTo(a.X-nx, a.Y-ny)
		r.ClosePath()
	}
}

// disc adds a circle of radius rad around c to r.
func disc(r *vector.Rasterizer, c pt, rad float32) {
	const n = 32
	pts := make([]pt, n)
	for i := range pts {
		a := 2 * math.Pi * float64(i) / n
		pts[i] = pt{c.X + rad*float32(math.Cos(a)), c.Y + rad*float32(math.Sin(a))}
	}
	fillPath(r, pts)
}
