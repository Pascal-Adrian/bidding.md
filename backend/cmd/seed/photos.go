package main

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"math"
)

// Placeholder photos, drawn with the standard library: the repo has no real car photos to ship.
// Each lot gets photoCount pictures of a car-shaped silhouette in its colour and body type:
// side views from both sides, a close-up, a far shot, a wheel and the interior.

const (
	photoW, photoH = 1200, 800 // the listing photo minimum is 480 px on the short side
	photoCount     = 6
)

// paint is the RGB of each car colour.
var paint = map[string]color.RGBA{
	"black": {28, 30, 34, 255}, "white": {236, 238, 240, 255}, "silver": {176, 182, 190, 255},
	"grey": {110, 116, 124, 255}, "blue": {32, 72, 160, 255}, "red": {176, 30, 36, 255},
	"green": {40, 110, 64, 255}, "brown": {110, 74, 48, 255}, "beige": {206, 190, 160, 255},
	"yellow": {236, 196, 40, 255}, "orange": {226, 110, 30, 255}, "other": {120, 90, 140, 255},
}

// shape is a body type's silhouette, in units of the car's length.
type shape struct {
	height float64 // body height
	roof   float64 // cabin height above the body
	front  float64 // where the cabin starts (bonnet length)
	back   float64 // where the cabin ends
	slope  float64 // windscreen and rear window slope
}

var shapes = map[string]shape{
	"sedan":       {0.13, 0.12, 0.30, 0.78, 0.08},
	"hatchback":   {0.14, 0.13, 0.28, 0.92, 0.07},
	"wagon":       {0.14, 0.13, 0.28, 0.96, 0.05},
	"coupe":       {0.12, 0.10, 0.32, 0.80, 0.12},
	"convertible": {0.12, 0.06, 0.34, 0.70, 0.06},
	"suv":         {0.19, 0.14, 0.24, 0.95, 0.05},
	"minivan":     {0.19, 0.17, 0.16, 0.97, 0.06},
	"van":         {0.24, 0.20, 0.12, 0.99, 0.03},
	"pickup":      {0.18, 0.14, 0.26, 0.62, 0.04},
}

// photo draws picture n (0 … photoCount-1) of the lot and returns it as a JPEG.
func photo(l lot, n int) ([]byte, error) {
	img := image.NewRGBA(image.Rect(0, 0, photoW, photoH))
	body, ok := paint[l.color]
	if !ok {
		body = paint["other"]
	}
	sh, ok := shapes[l.body]
	if !ok {
		sh = shapes["sedan"]
	}
	switch n {
	case 0:
		background(img, n)
		car(img, sh, body, 150, 520, 900, false)
	case 1:
		background(img, n)
		car(img, sh, body, 150, 520, 900, true)
	case 2: // close-up: the front of the car fills the picture
		background(img, n)
		car(img, sh, body, -350, 640, 1700, false)
	case 3: // far away
		background(img, n)
		car(img, sh, body, 380, 470, 440, true)
	case 4: // a wheel
		background(img, n)
		fill(img, 0, 0, photoW, photoH, shade(body, 0.9))
		wheel(img, photoW/2, photoH/2, 300)
	default: // the interior: dashboard and steering wheel
		vertical(img, color.RGBA{40, 42, 48, 255}, color.RGBA{16, 17, 20, 255})
		fill(img, 0, 520, photoW, photoH, color.RGBA{58, 60, 66, 255})
		fill(img, 120, 140, 1080, 300, color.RGBA{140, 170, 200, 255}) // windscreen
		ring(img, 420, 560, 210, 34, color.RGBA{24, 24, 26, 255})
		disc(img, 420, 560, 60, color.RGBA{30, 30, 34, 255})
		fill(img, 760, 380, 1000, 520, shade(body, 0.6)) // centre console in the body colour
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// background paints a sky over a road; n varies the sky so the pictures differ.
func background(img *image.RGBA, n int) {
	skies := []color.RGBA{{150, 190, 230, 255}, {190, 205, 220, 255}, {240, 200, 160, 255}, {170, 200, 210, 255}, {200, 210, 225, 255}}
	sky := skies[n%len(skies)]
	horizon := photoH * 3 / 5
	for y := range horizon {
		t := float64(y) / float64(horizon)
		row(img, y, blend(sky, color.RGBA{250, 250, 250, 255}, t*0.6))
	}
	for y := horizon; y < photoH; y++ {
		t := float64(y-horizon) / float64(photoH-horizon)
		row(img, y, blend(color.RGBA{120, 124, 128, 255}, color.RGBA{70, 72, 76, 255}, t))
	}
}

// car draws a side view: x0 and the length in pixels, ground the y of the road under the wheels.
// mirror draws it facing left.
func car(img *image.RGBA, sh shape, body color.RGBA, x0, ground, length int, mirror bool) {
	L := float64(length)
	at := func(f float64) float64 { // a position along the car, from the front
		if mirror {
			f = 1 - f
		}
		return float64(x0) + f*L
	}
	r := int(0.085 * L)                                               // wheel radius
	bottom := float64(ground) - 0.6*float64(r)                        // underside of the body
	top := bottom - sh.height*L                                       // top of the body
	roof := top - sh.roof*L                                           // top of the cabin
	box(img, at(0.01), top, at(0.99), bottom, body)                   // body
	box(img, at(0.0), bottom-0.04*L, at(1), bottom, shade(body, 0.7)) // sill and bumpers
	quad(img, [4][2]float64{                                          // cabin
		{at(sh.front), top}, {at(sh.front + sh.slope), roof},
		{at(sh.back - sh.slope*0.6), roof}, {at(sh.back), top},
	}, shade(body, 0.95))
	glass := color.RGBA{60, 80, 100, 255}
	inset := 0.012
	quad(img, [4][2]float64{ // windows
		{at(sh.front + inset*2), top - 0.01*L}, {at(sh.front + sh.slope + inset), roof + 0.012*L},
		{at(sh.back - sh.slope*0.6 - inset), roof + 0.012*L}, {at(sh.back - inset*2), top - 0.01*L},
	}, glass)
	box(img, at(0.005), top+0.02*L, at(0.03), top+0.05*L, color.RGBA{250, 240, 200, 255}) // headlight
	box(img, at(0.975), top+0.02*L, at(0.995), top+0.045*L, color.RGBA{200, 30, 30, 255}) // tail light
	wheel(img, int(at(0.2)), ground-r, r)
	wheel(img, int(at(0.8)), ground-r, r)
}

// wheel draws a tyre with a silver rim.
func wheel(img *image.RGBA, cx, cy, r int) {
	disc(img, cx, cy, r, color.RGBA{22, 22, 24, 255})
	disc(img, cx, cy, r*62/100, color.RGBA{190, 194, 200, 255})
	disc(img, cx, cy, r*18/100, color.RGBA{90, 94, 100, 255})
}

// shade darkens (f < 1) or keeps (f = 1) a colour.
func shade(c color.RGBA, f float64) color.RGBA {
	return color.RGBA{uint8(float64(c.R) * f), uint8(float64(c.G) * f), uint8(float64(c.B) * f), 255}
}

// blend mixes a and b: t = 0 is a, t = 1 is b.
func blend(a, b color.RGBA, t float64) color.RGBA {
	mix := func(x, y uint8) uint8 { return uint8(float64(x) + (float64(y)-float64(x))*t) }
	return color.RGBA{mix(a.R, b.R), mix(a.G, b.G), mix(a.B, b.B), 255}
}

func vertical(img *image.RGBA, a, b color.RGBA) {
	for y := range photoH {
		row(img, y, blend(a, b, float64(y)/photoH))
	}
}

func row(img *image.RGBA, y int, c color.RGBA) { fill(img, 0, y, photoW, y+1, c) }

// fill paints the rectangle [x0, x1) × [y0, y1), clipped to the picture.
func fill(img *image.RGBA, x0, y0, x1, y1 int, c color.RGBA) {
	r := image.Rect(x0, y0, x1, y1).Intersect(img.Bounds())
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			img.SetRGBA(x, y, c)
		}
	}
}

// box is fill with float corners in any order (a mirrored car swaps left and right).
func box(img *image.RGBA, xa, ya, xb, yb float64, c color.RGBA) {
	fill(img, int(math.Min(xa, xb)), int(math.Min(ya, yb)), int(math.Max(xa, xb)), int(math.Max(ya, yb)), c)
}

// quad fills a convex quadrilateral: for each row, the span between its edges.
func quad(img *image.RGBA, p [4][2]float64, c color.RGBA) {
	minY, maxY := p[0][1], p[0][1]
	for _, v := range p {
		minY, maxY = math.Min(minY, v[1]), math.Max(maxY, v[1])
	}
	for y := int(minY); y <= int(maxY); y++ {
		fy := float64(y) + 0.5
		lo, hi := math.Inf(1), math.Inf(-1)
		for i := range p {
			a, b := p[i], p[(i+1)%4]
			if (fy < a[1]) == (fy < b[1]) { // the edge doesn't cross this row
				continue
			}
			x := a[0] + (fy-a[1])*(b[0]-a[0])/(b[1]-a[1])
			lo, hi = math.Min(lo, x), math.Max(hi, x)
		}
		if lo <= hi {
			fill(img, int(lo), y, int(hi)+1, y+1, c)
		}
	}
}

func disc(img *image.RGBA, cx, cy, r int, c color.RGBA) { ring(img, cx, cy, r, r, c) }

// ring fills the points between r-width and r from the centre.
func ring(img *image.RGBA, cx, cy, r, width int, c color.RGBA) {
	inner := (r - width) * (r - width)
	for y := -r; y <= r; y++ {
		for x := -r; x <= r; x++ {
			if d := x*x + y*y; d <= r*r && d >= inner {
				if p := image.Pt(cx+x, cy+y); p.In(img.Bounds()) {
					img.SetRGBA(p.X, p.Y, c)
				}
			}
		}
	}
}
