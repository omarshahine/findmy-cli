package findmy

import (
	"image"
	"math"
	"os"
)

func deviceInfoIcon(path string, title TextLine, scale float64) (image.Point, bool) {
	file, err := os.Open(path)
	if err != nil {
		return image.Point{}, false
	}
	defer file.Close()
	img, _, err := image.Decode(file)
	if err != nil {
		return image.Point{}, false
	}
	return findDeviceInfoIcon(img, title, scale)
}

// Find the circled i to the right of the device title. Both the ring and the
// glyph must stand out from the callout background, in either appearance.
func findDeviceInfoIcon(img image.Image, title TextLine, scale float64) (image.Point, bool) {
	right := title.X + title.Width
	search := image.Rect(right+int(8*scale), title.Y-int(5*scale),
		right+int(98*scale), title.Y+title.Height+int(23*scale))
	margin := int(math.Ceil(14 * scale))
	area := search.Inset(-margin).Intersect(img.Bounds())
	search = search.Intersect(area.Inset(margin))
	if search.Empty() {
		return image.Point{}, false
	}
	pixels := make([]int, area.Dx()*area.Dy())
	for y := area.Min.Y; y < area.Max.Y; y++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			r, g, b, _ := img.At(x, y).RGBA()
			pixels[(y-area.Min.Y)*area.Dx()+x-area.Min.X] = int((54*r + 183*g + 19*b) >> 16)
		}
	}
	pixel := func(p image.Point) int {
		return pixels[(p.Y-area.Min.Y)*area.Dx()+p.X-area.Min.X]
	}

	type ringSample struct{ rim, inner, outer image.Point }
	type match struct {
		center image.Point
		score  int
	}
	var best match
	var candidates []match
	for radius := 6.5 * scale; radius <= 10.5*scale; radius += 0.5 * scale {
		var ring [16]ringSample
		for i := range ring {
			// Start with the four cardinal samples for a quick rejection.
			angle := math.Pi * float64((i%4)*4+i/4) / 8
			offset := func(r float64) image.Point {
				return image.Pt(int(math.Round(r*math.Cos(angle))), int(math.Round(r*math.Sin(angle))))
			}
			ring[i] = ringSample{offset(radius), offset(radius - scale), offset(radius + 1.3*scale)}
		}
		for y := search.Min.Y; y < search.Max.Y; y++ {
			for x := search.Min.X; x < search.Max.X; x++ {
				center := image.Pt(x, y)
				for _, polarity := range []int{1, -1} {
					count, score := 0, 0
					for i, sample := range ring {
						rim := pixel(center.Add(sample.rim)) * polarity
						inner := pixel(center.Add(sample.inner)) * polarity
						outer := pixel(center.Add(sample.outer)) * polarity
						contrast := rim - max(inner, outer)
						if contrast >= 24 {
							count++
							score += contrast
						}
						if i == 3 && count < 2 {
							break
						}
					}
					if count < 12 {
						continue
					}
					// Check the dot and stem against blank space beside them.
					// The i dot sits slightly left of the optical center.
					flank := int(math.Round(radius * 0.5))
					glyphContrast := func(dy int) int {
						left := pixel(center.Add(image.Pt(-flank, dy))) * polarity
						right := pixel(center.Add(image.Pt(flank, dy))) * polarity
						stroke := pixel(center.Add(image.Pt(0, dy))) * polarity
						for dx := 1; dx <= int(math.Ceil(scale)); dx++ {
							stroke = max(stroke, pixel(center.Add(image.Pt(-dx, dy)))*polarity)
							stroke = max(stroke, pixel(center.Add(image.Pt(dx, dy)))*polarity)
						}
						return stroke - max(left, right)
					}
					dot := glyphContrast(-int(math.Round(radius * 0.48)))
					stem := glyphContrast(int(math.Round(radius * 0.31)))
					if dot < 24 || stem < 24 {
						continue
					}
					candidate := match{center: center, score: score + dot + stem}
					candidates = append(candidates, candidate)
					if candidate.score > best.score {
						best = candidate
					}
				}
			}
		}
	}
	if best.score == 0 {
		return image.Point{}, false
	}
	for _, candidate := range candidates {
		d := candidate.center.Sub(best.center)
		if math.Hypot(float64(d.X), float64(d.Y)) > 7*scale && candidate.score*4 >= best.score*3 {
			return image.Point{}, false
		}
	}
	return best.center, true
}
