package tui

type xtermRGB [3]int

// The fixed portion of the xterm-256 palette. The first 16 slots can be
// customized by the terminal, so derived colors use the cube and grayscale ramp.
var xtermPalette = func() [256]xtermRGB {
	var colors [256]xtermRGB
	levels := [...]int{0, 95, 135, 175, 215, 255}
	for i := 16; i < 232; i++ {
		n := i - 16
		colors[i] = xtermRGB{levels[n/36], levels[n/6%6], levels[n%6]}
	}
	for i := 232; i < len(colors); i++ {
		v := 8 + (i-232)*10
		colors[i] = xtermRGB{v, v, v}
	}
	return colors
}()

func nearestXtermColor(rgb xtermRGB) int {
	best, bestDistance := 16, 10*256*256
	for i := 16; i < len(xtermPalette); i++ {
		p := xtermPalette[i]
		r, g, b := rgb[0]-p[0], rgb[1]-p[1], rgb[2]-p[2]
		distance := 2*r*r + 4*g*g + 3*b*b
		if distance < bestDistance {
			best, bestDistance = i, distance
		}
	}
	return best
}
