package signinlook

import (
	"bytes"
	"fmt"
	"math"
	"strconv"
	"strings"
)

const (
	DefaultColour     = "#14213d"
	DefaultBackground = "#faf8f3"
	DefaultText       = "#14213d"
)

const (
	Light = "#ffffff"
	Dark  = "#111111"
)

const MinContrast = 4.5

const MaxLogo = 100 << 10

const (
	PNG  = "image/png"
	JPEG = "image/jpeg"
)

type RGB struct{ R, G, B uint8 }

func Parse(hex string) (RGB, bool) {
	digits, ok := strings.CutPrefix(strings.TrimSpace(hex), "#")
	h := sixDigits(digits)
	if !ok || len(h) != 6 {
		return RGB{}, false
	}
	n, err := strconv.ParseUint(h, 16, 32)
	if err != nil {
		return RGB{}, false
	}
	return RGB{uint8(n >> 16), uint8(n >> 8), uint8(n)}, true
}

func sixDigits(h string) string {
	if len(h) != 3 {
		return h
	}
	return string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
}

func (c RGB) Hex() string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

func Normal(hex, fallback string) string {
	if c, ok := Parse(hex); ok {
		return c.Hex()
	}
	return fallback
}

func (c RGB) luminance() float64 {
	ch := func(v uint8) float64 {
		s := float64(v) / 255
		if s <= 0.03928 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(c.R) + 0.7152*ch(c.G) + 0.0722*ch(c.B)
}

func Contrast(a, b string) float64 {
	x, ok1 := Parse(a)
	y, ok2 := Parse(b)
	if !ok1 || !ok2 {
		return 0
	}
	l1, l2 := x.luminance(), y.luminance()
	return (max(l1, l2) + 0.05) / (min(l1, l2) + 0.05)
}

func OnColour(colour string) string {
	if Contrast(colour, Dark) > Contrast(colour, Light) {
		return Dark
	}
	return Light
}

func Mix(a, b string, share float64) string {
	x, ok1 := Parse(a)
	y, ok2 := Parse(b)
	if !ok1 || !ok2 {
		return Normal(b, b)
	}
	m := func(p, q uint8) uint8 { return uint8(math.Round(float64(p)*share + float64(q)*(1-share))) }
	return RGB{m(x.R, y.R), m(x.G, y.G), m(x.B, y.B)}.Hex()
}

func LogoType(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")):
		return PNG
	case bytes.HasPrefix(b, []byte{0xff, 0xd8, 0xff}):
		return JPEG
	}
	return ""
}

func Extension(typ string) string {
	if typ == JPEG {
		return "jpg"
	}
	return "png"
}

func LogoProblem(name string, b []byte) string {
	switch {
	case len(b) > MaxLogo:
		return fmt.Sprintf("%s is %d KB; a sign-in logo is at most %d KB", name, (len(b)+1023)/1024, MaxLogo>>10)
	case LogoType(b) == "":
		return name + " is not a PNG or JPEG"
	}
	return ""
}
