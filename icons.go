package main

// Stroke icons for the pictures: Tabler's outlines (MIT) on their 24-unit grid, as SVG path data,
// flattened once into polylines (M L H V C A Z, either case).

import (
	"math"
	"strconv"
	"strings"
	"sync"
	"unicode"
)

func circlePath(cx, cy, r float64) string {
	f := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	return "M" + f(cx-r) + " " + f(cy) + "a" + f(r) + " " + f(r) + " 0 1 0 " + f(2*r) + " 0a" + f(r) + " " + f(r) +
		" 0 1 0 " + f(-2*r) + " 0"
}

func ellipsePath(cx, cy, rx, ry float64) string {
	f := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	return "M" + f(cx-rx) + " " + f(cy) + "a" + f(rx) + " " + f(ry) + " 0 1 0 " + f(2*rx) + " 0a" + f(rx) + " " + f(ry) +
		" 0 1 0 " + f(-2*rx) + " 0"
}

func rectPath(x, y, w, h, r float64) string {
	f := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	return "M" + f(x+r) + " " + f(y) + "H" + f(x+w-r) + "A" + f(r) + " " + f(r) + " 0 0 1 " + f(x+w) + " " + f(y+r) +
		"V" + f(y+h-r) + "A" + f(r) + " " + f(r) + " 0 0 1 " + f(x+w-r) + " " + f(y+h) + "H" + f(x+r) +
		"A" + f(r) + " " + f(r) + " 0 0 1 " + f(x) + " " + f(y+h-r) + "V" + f(y+r) + "A" + f(r) + " " + f(r) +
		" 0 0 1 " + f(x+r) + " " + f(y) + "Z"
}

var iconSrc = map[string]string{
	"pr":       circlePath(6, 6, 2) + " " + circlePath(6, 18, 2) + " " + circlePath(18, 18, 2) + " M6 8v8 M18 16V9a3 3 0 0 0-3-3h-4 M13 3l-2 3 2 3",
	"merged":   circlePath(6, 6, 2) + " " + circlePath(6, 18, 2) + " " + circlePath(18, 12, 2) + " M6 8v8 M6 8a6 6 0 0 0 6 4h4",
	"prclosed": circlePath(6, 6, 2) + " " + circlePath(6, 18, 2) + " " + circlePath(18, 18, 2) + " M6 8v8 M18 11v5 M16 4l4 4 M20 4l-4 4",
	"cmt":      "M4 5h16v11H9l-5 4z",
	"branch":   circlePath(6, 5, 2) + " " + circlePath(6, 19, 2) + " " + circlePath(18, 7, 2) + " M6 7v10 M18 9a6 6 0 0 1-6 6H6",
	"user":     circlePath(12, 8, 4) + " M4 21a8 8 0 0 1 16 0",
	"gh":       "M9 19c-4.3 1.4-4.3-2.5-6-3 M15 21v-3.5c0-1 .1-1.4-.5-2 2.8-.3 5.5-1.4 5.5-6a4.6 4.6 0 0 0-1.3-3.2 4.2 4.2 0 0 0-.1-3.2s-1.1-.3-3.5 1.3a12.3 12.3 0 0 0-6.2 0C6.5 2.8 5.4 3.1 5.4 3.1a4.2 4.2 0 0 0-.1 3.2A4.6 4.6 0 0 0 4 9.5c0 4.6 2.7 5.7 5.5 6-.6.6-.6 1.2-.5 2V21",
	"gl":       "M12 21l8.5-6.4-3.2-10.2-2 6.2H8.7l-2-6.2-3.2 10.2z",
	"clock":    circlePath(12, 12, 9) + " M12 7v5l3 2",
	"plus":     "M12 5v14 M5 12h14",
	"dots":     "M5 12h.01 M12 12h.01 M19 12h.01",
	"issue":    circlePath(12, 12, 9) + " M12 12h.01",
	"rocket":   "M5 15c-1 1-2 4-2 6 2 0 5-1 6-2 M9 15l-3-3c2-5 6-9 12-9 0 6-4 10-9 12z",
	"code":     "M8 8l-4 4 4 4 M16 8l4 4-4 4",
	"lock":     rectPath(5, 11, 14, 10, 2) + " M8 11V7a4 4 0 0 1 8 0v4",
	"reply":    "M9 14l-5-5 5-5 M4 9h11a5 5 0 0 1 5 5v5",
	"dot":      circlePath(12, 12, 4),
	"undo":     "M9 14l-5-5 5-5 M4 9h10.5a5.5 5.5 0 0 1 0 11H11",
	"box":      "M12 3l8 4.5v9L12 21l-8-4.5v-9z M12 12l8-4.5 M12 12v9 M12 12L4 7.5",
	"layers":   "M12 4L4 8l8 4 8-4z M4 12l8 4 8-4 M4 16l8 4 8-4",
	"db":       ellipsePath(12, 6, 8, 3) + " M4 6v6a8 3 0 0 0 16 0V6 M4 12v6a8 3 0 0 0 16 0v-6",
	"cloud":    "M6.66 18C4.09 18 2 15.95 2 13.43c0-2.52 2.09-4.57 4.66-4.57.39-1.73 1.79-3.15 3.66-3.71 1.86-.57 3.92-.21 5.38.94 1.47 1.14 2.13 2.9 1.74 4.63h.99c1.93 0 3.5 1.57 3.5 3.5S20.36 18 18.43 18H6.66z",
	"list":     "M9 6h11 M9 12h11 M9 18h11 M5 6v.01 M5 12v.01 M5 18v.01",
	"play":     "M7 4v16l13-8z",
	"stop":     rectPath(6, 6, 12, 12, 2),
	"pause":    "M7 5h3v14H7z M14 5h3v14h-3z",
	"restart":  "M20 11A8.1 8.1 0 0 0 4.5 9 M4 5v4h4 M4 13a8.1 8.1 0 0 0 15.5 2 M20 19v-4h-4",
	"logs":     "M12 8v4l2 2 M3.05 11a9 9 0 1 1 .5 4 M3.05 20v-5h5",
	"term":     "M5 7l5 5-5 5 M12 19h7",
	"trash":    "M4 7h16 M10 11v6 M14 11v6 M5 7l1 12a2 2 0 0 0 2 2h8a2 2 0 0 0 2-2l1-12 M9 7V4a1 1 0 0 1 1-1h4a1 1 0 0 1 1 1v3",
	"search":   circlePath(10, 10, 7) + " M21 21l-6-6",
	"chev":     "M6 9l6 6 6-6",
	"chevr":    "M9 6l6 6-6 6",
	"back":     "M15 6l-6 6 6 6",
	"star":     "M12 17.75l-6.17 3.25 1.18-6.88-5-4.87 6.9-1L12 2l3.09 6.25 6.9 1-5 4.87 1.18 6.88z",
	"down":     "M4 17v2a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-2 M7 11l5 5 5-5 M12 4v12",
	"eye":      circlePath(12, 12, 2) + " M21 12c-2.4 4-5.4 6-9 6s-6.6-2-9-6c2.4-4 5.4-6 9-6s6.6 2 9 6",
	"eyeoff":   "M10.6 10.6a2 2 0 0 0 2.8 2.8 M9.9 5.1A9 9 0 0 1 12 5c3.6 0 6.6 2 9 6-.7 1.2-1.5 2.2-2.3 3.1 M17.4 17.4C15.8 18.5 14 19 12 19c-3.6 0-6.6-2-9-6 1.2-2.1 2.6-3.6 4.2-4.6 M3 3l18 18",
	"copy":     rectPath(8, 8, 12, 12, 2) + " M16 8V6a2 2 0 0 0-2-2H6a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2h2",
	"refresh":  "M20 11A8.1 8.1 0 0 0 4.5 9 M4 5v4h4 M4 13a8.1 8.1 0 0 0 15.5 2 M20 19v-4h-4",
	"ext":      "M12 6H6a2 2 0 0 0-2 2v10a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2v-6 M11 13l9-9 M15 4h5v5",
	"folder":   "M5 4h4l3 3h7a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2",
	"check":    "M5 12l5 5L20 7",
	"x":        "M18 6L6 18 M6 6l12 12",
	"file":     "M14 3v4a1 1 0 0 0 1 1h4 M17 21H7a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h7l5 5v11a2 2 0 0 1-2 2z M9 9h1 M9 13h6 M9 17h6",
	"server":   rectPath(3, 4, 18, 7, 2) + " " + rectPath(3, 13, 18, 7, 2) + " M7 7.5v.01 M7 16.5v.01",
	"docker":   "M22 12.54c-1.8-.35-2.7-1.08-3.52-2.94-.49.7-1.1 1.57-.92 2.4.03.24-.32 1-.56 1H3c0 5.2 3.16 7 6.2 7 4.12.02 7.83-1.38 9.85-5 1.15-.1 2.3-1.5 2.95-2.46z M5 10h3v3H5z M8 10h3v3H8z M11 10h3v3h-3z M8 7h3v3H8z M11 7h3v3h-3z M11 4h3v3h-3z",
	"warn":     "M12 9v4 M12 16v.01 M10.24 3.96L2.1 18a2 2 0 0 0 1.75 3h16.3a2 2 0 0 0 1.75-3L13.76 3.96a2 2 0 0 0-3.52 0z",
}

var (
	iconMu    sync.Mutex
	iconCache = map[string][][][2]float64{}
)

// iconPolys: the icon's polylines on the 24-unit grid
func iconPolys(name string) [][][2]float64 {
	iconMu.Lock()
	defer iconMu.Unlock()
	if p, ok := iconCache[name]; ok {
		return p
	}
	p := parsePath(iconSrc[name])
	iconCache[name] = p
	return p
}

func parsePath(d string) [][][2]float64 {
	var out [][][2]float64
	var cur [][2]float64
	var x, y, sx, sy float64
	i := 0
	var cmd byte
	num := func() (float64, bool) {
		for i < len(d) && (d[i] == ' ' || d[i] == ',' || d[i] == '\n' || d[i] == '\t') {
			i++
		}
		if i >= len(d) {
			return 0, false
		}
		start := i
		if d[i] == '-' || d[i] == '+' {
			i++
		}
		dot := false
		for i < len(d) {
			c := d[i]
			if c >= '0' && c <= '9' {
				i++
			} else if c == '.' && !dot {
				dot = true
				i++
			} else if (c == 'e' || c == 'E') && i+1 < len(d) {
				i++
				if d[i] == '-' || d[i] == '+' {
					i++
				}
			} else {
				break
			}
		}
		if start == i {
			return 0, false
		}
		v, err := strconv.ParseFloat(d[start:i], 64)
		return v, err == nil
	}
	flag := func() (float64, bool) { // arc flags may be written without separators ("0 1 0" or "01")
		for i < len(d) && (d[i] == ' ' || d[i] == ',') {
			i++
		}
		if i < len(d) && (d[i] == '0' || d[i] == '1') {
			v := float64(d[i] - '0')
			i++
			return v, true
		}
		return 0, false
	}
	flush := func() {
		if len(cur) > 1 {
			out = append(out, cur)
		}
		cur = nil
	}
	lineTo := func(nx, ny float64) {
		if len(cur) == 0 {
			cur = append(cur, [2]float64{x, y})
		}
		x, y = nx, ny
		cur = append(cur, [2]float64{x, y})
	}
	for i < len(d) {
		for i < len(d) && (d[i] == ' ' || d[i] == ',') {
			i++
		}
		if i >= len(d) {
			break
		}
		c := d[i]
		if unicode.IsLetter(rune(c)) && c != 'e' && c != 'E' {
			cmd = c
			i++
			if cmd == 'Z' || cmd == 'z' {
				if len(cur) > 0 {
					lineTo(sx, sy)
				}
				flush()
				x, y = sx, sy
				continue
			}
		}
		rel := cmd >= 'a'
		switch strings.ToUpper(string(cmd)) {
		case "M":
			nx, ok1 := num()
			ny, ok2 := num()
			if !ok1 || !ok2 {
				return out
			}
			if rel {
				nx, ny = x+nx, y+ny
			}
			flush()
			x, y, sx, sy = nx, ny, nx, ny
			cur = [][2]float64{{x, y}}
			if rel {
				cmd = 'l'
			} else {
				cmd = 'L'
			}
		case "L":
			nx, ok1 := num()
			ny, ok2 := num()
			if !ok1 || !ok2 {
				return out
			}
			if rel {
				nx, ny = x+nx, y+ny
			}
			lineTo(nx, ny)
		case "H":
			nx, ok := num()
			if !ok {
				return out
			}
			if rel {
				nx += x
			}
			lineTo(nx, y)
		case "V":
			ny, ok := num()
			if !ok {
				return out
			}
			if rel {
				ny += y
			}
			lineTo(x, ny)
		case "C", "S":
			var v [6]float64
			n := 6
			if strings.ToUpper(string(cmd)) == "S" {
				n = 4
			}
			for k := 0; k < n; k++ {
				f, ok := num()
				if !ok {
					return out
				}
				v[k] = f
			}
			x1, y1 := x, y
			var c1x, c1y, c2x, c2y, ex, ey float64
			if n == 6 {
				c1x, c1y, c2x, c2y, ex, ey = v[0], v[1], v[2], v[3], v[4], v[5]
			} else {
				c1x, c1y, c2x, c2y, ex, ey = 0, 0, v[0], v[1], v[2], v[3]
			}
			if rel {
				c1x, c1y, c2x, c2y, ex, ey = x+c1x, y+c1y, x+c2x, y+c2y, x+ex, y+ey
			}
			if n == 4 {
				c1x, c1y = x1, y1
			}
			for k := 1; k <= 8; k++ {
				t := float64(k) / 8
				mt := 1 - t
				px := mt*mt*mt*x1 + 3*mt*mt*t*c1x + 3*mt*t*t*c2x + t*t*t*ex
				py := mt*mt*mt*y1 + 3*mt*mt*t*c1y + 3*mt*t*t*c2y + t*t*t*ey
				lineTo(px, py)
			}
		case "A":
			rx, ok1 := num()
			ry, ok2 := num()
			rot, ok3 := num()
			large, ok4 := flag()
			sweep, ok5 := flag()
			ex, ok6 := num()
			ey, ok7 := num()
			if !(ok1 && ok2 && ok3 && ok4 && ok5 && ok6 && ok7) {
				return out
			}
			if rel {
				ex, ey = x+ex, y+ey
			}
			for _, pt := range arcPoints(x, y, rx, ry, rot, large == 1, sweep == 1, ex, ey) {
				lineTo(pt[0], pt[1])
			}
		default:
			i++
		}
	}
	flush()
	return out
}

// arcPoints: SVG's endpoint arc as points after the start
func arcPoints(x1, y1, rx, ry, rotDeg float64, large, sweep bool, x2, y2 float64) [][2]float64 {
	if rx == 0 || ry == 0 || (x1 == x2 && y1 == y2) {
		return [][2]float64{{x2, y2}}
	}
	rx, ry = math.Abs(rx), math.Abs(ry)
	phi := rotDeg * math.Pi / 180
	cos, sin := math.Cos(phi), math.Sin(phi)
	dx, dy := (x1-x2)/2, (y1-y2)/2
	x1p := cos*dx + sin*dy
	y1p := -sin*dx + cos*dy
	lam := x1p*x1p/(rx*rx) + y1p*y1p/(ry*ry)
	if lam > 1 {
		s := math.Sqrt(lam)
		rx, ry = rx*s, ry*s
	}
	num := rx*rx*ry*ry - rx*rx*y1p*y1p - ry*ry*x1p*x1p
	den := rx*rx*y1p*y1p + ry*ry*x1p*x1p
	co := 0.0
	if den != 0 && num > 0 {
		co = math.Sqrt(num / den)
	}
	if large == sweep {
		co = -co
	}
	cxp := co * rx * y1p / ry
	cyp := -co * ry * x1p / rx
	cx := cos*cxp - sin*cyp + (x1+x2)/2
	cy := sin*cxp + cos*cyp + (y1+y2)/2
	ang := func(ux, uy, vx, vy float64) float64 {
		a := math.Atan2(ux*vy-uy*vx, ux*vx+uy*vy)
		return a
	}
	t1 := ang(1, 0, (x1p-cxp)/rx, (y1p-cyp)/ry)
	dt := ang((x1p-cxp)/rx, (y1p-cyp)/ry, (-x1p-cxp)/rx, (-y1p-cyp)/ry)
	if !sweep && dt > 0 {
		dt -= 2 * math.Pi
	} else if sweep && dt < 0 {
		dt += 2 * math.Pi
	}
	n := int(math.Ceil(math.Abs(dt) / (math.Pi / 8)))
	if n < 2 {
		n = 2
	}
	var pts [][2]float64
	for k := 1; k <= n; k++ {
		t := t1 + dt*float64(k)/float64(n)
		px := rx * math.Cos(t)
		py := ry * math.Sin(t)
		pts = append(pts, [2]float64{cos*px - sin*py + cx, sin*px + cos*py + cy})
	}
	pts[len(pts)-1] = [2]float64{x2, y2}
	return pts
}
