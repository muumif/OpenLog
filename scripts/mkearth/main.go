// Command mkearth packs Natural Earth (public domain, naturalearthdata.com)
// land, lakes and country borders into the world map's embedded outline
// file, internal/worldmap/earth.bin.gz:
//
//	base=https://raw.githubusercontent.com/nvkelso/natural-earth-vector/master/geojson
//	curl -O $base/ne_50m_land.geojson -O $base/ne_50m_lakes.geojson -O $base/ne_50m_admin_0_boundary_lines_land.geojson
//	go run ./scripts/mkearth ne_50m_land.geojson ne_50m_lakes.geojson ne_50m_admin_0_boundary_lines_land.geojson internal/worldmap/earth.bin.gz
//
// The file is gzip of records: a kind byte (1 land, 2 water, 3 border
// line), the point count as uvarint, then the points as zigzag varint
// deltas of longitude and latitude in 1/100 degree. Records are in
// painting order: land, holes in land, lakes, islands in lakes, borders.
package main

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"log"
	"math"
	"os"
)

const (
	kindLand   = 1
	kindWater  = 2
	kindBorder = 3
)

type ring [][2]float64

type collection struct {
	Features []struct {
		Geometry struct {
			Type        string          `json:"type"`
			Coordinates json.RawMessage `json:"coordinates"`
		} `json:"geometry"`
	} `json:"features"`
}

// polygons returns every polygon of a land or lakes file as rings,
// exterior first.
func polygons(path string) [][]ring {
	var out [][]ring
	for _, f := range load(path).Features {
		g := f.Geometry
		switch g.Type {
		case "Polygon":
			var p []ring
			must(json.Unmarshal(g.Coordinates, &p))
			out = append(out, p)
		case "MultiPolygon":
			var mp [][]ring
			must(json.Unmarshal(g.Coordinates, &mp))
			out = append(out, mp...)
		}
	}
	return out
}

// lines returns every line of a borders file.
func lines(path string) []ring {
	var out []ring
	for _, f := range load(path).Features {
		g := f.Geometry
		switch g.Type {
		case "LineString":
			var l ring
			must(json.Unmarshal(g.Coordinates, &l))
			out = append(out, l)
		case "MultiLineString":
			var ml []ring
			must(json.Unmarshal(g.Coordinates, &ml))
			out = append(out, ml...)
		}
	}
	return out
}

func load(path string) collection {
	b, err := os.ReadFile(path)
	must(err)
	var c collection
	must(json.Unmarshal(b, &c))
	return c
}

func main() {
	if len(os.Args) != 5 {
		log.Fatal("usage: mkearth land.geojson lakes.geojson borders.geojson out.bin.gz")
	}
	land, lakes, borders := polygons(os.Args[1]), polygons(os.Args[2]), lines(os.Args[3])
	var raw bytes.Buffer
	put := func(kind byte, r ring) {
		raw.WriteByte(kind)
		raw.Write(binary.AppendUvarint(nil, uint64(len(r))))
		var px, py int64
		for _, p := range r {
			x, y := int64(math.Round(p[0]*100)), int64(math.Round(p[1]*100))
			raw.Write(binary.AppendVarint(nil, x-px))
			raw.Write(binary.AppendVarint(nil, y-py))
			px, py = x, y
		}
	}
	exteriors := func(polys [][]ring, kind byte) {
		for _, p := range polys {
			put(kind, p[0])
		}
	}
	holes := func(polys [][]ring, kind byte) {
		for _, p := range polys {
			for _, r := range p[1:] {
				put(kind, r)
			}
		}
	}
	exteriors(land, kindLand)
	holes(land, kindWater)
	exteriors(lakes, kindWater)
	holes(lakes, kindLand)
	for _, l := range borders {
		put(kindBorder, l)
	}
	var out bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&out, gzip.BestCompression)
	zw.Write(raw.Bytes())
	must(zw.Close())
	must(os.WriteFile(os.Args[4], out.Bytes(), 0o644))
	log.Printf("%d bytes (%d uncompressed)", out.Len(), raw.Len())
}

func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
