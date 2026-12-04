package findmy

import (
	"image"
	"sort"
	"strconv"
	"strings"
)

// Escape dismisses the detail sheet opened by --zoom.
func Escape(pid int) error {
	_, err := runHelper("escape", strconv.Itoa(pid))
	return err
}

// PopupOpened requires a new, larger heading than the selected sidebar row.
// Find My's modal detail sheet uses a prominent title (issue #29).
func PopupOpened(before, after []TextLine, name string) bool {
	largest := func(lines []TextLine) int {
		height := 0
		for _, l := range lines {
			if matchesEntityHeader(l.Text, name) {
				height = max(height, l.Height)
			}
		}
		return height
	}
	old := largest(before)
	return old > 0 && largest(after) > old*5/4
}

// FindDetailButton finds the three contrasting dots beside the selected
// sidebar heading. Coordinates come from the captured bitmap, so no OS version,
// display scale, localized button label, or fixed window position is assumed.
// An absent or ambiguous icon is deliberately not a click target.
func FindDetailButton(img image.Image, lines []TextLine, name string, sidebarRight int) (int, int, bool) {
	var hits []image.Point
	for _, h := range lines {
		if h.X >= sidebarRight || !matchesEntityHeader(h.Text, name) {
			continue
		}
		for r := max(1, h.Height/14); r <= max(1, h.Height/7); r++ {
			for spacing := 3 * r; spacing <= 5*r; spacing++ {
				for y := max(img.Bounds().Min.Y+r*3, h.Y); y < min(img.Bounds().Max.Y-r*3, h.Y+h.Height); y++ {
					for x := max(img.Bounds().Min.X+spacing+r*3, h.X+h.Width+spacing); x < min(img.Bounds().Max.X-spacing-r*3, sidebarRight-spacing-r*3); x++ {
						if !dotAt(img, x-spacing, y, r) || !dotAt(img, x, y, r) || !dotAt(img, x+spacing, y, r) {
							continue
						}
						p := image.Pt(x, y)
						if len(hits) == 0 || abs(hits[0].X-x)+abs(hits[0].Y-y) > h.Height/2 {
							hits = append(hits, p)
						}
					}
				}
			}
		}
	}
	if len(hits) != 1 {
		return 0, 0, false
	}
	return hits[0].X, hits[0].Y, true
}

func brightness(img image.Image, x, y int) int {
	r, g, b, _ := img.At(x, y).RGBA()
	return int((r*299 + g*587 + b*114) / 1000 / 257)
}

func dotAt(img image.Image, x, y, r int) bool {
	center := brightness(img, x, y)
	// Require a filled dot with a contrasting ring on all four sides.
	polarity := 0
	for _, d := range []image.Point{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
		inner := brightness(img, x+d.X*r/2, y+d.Y*r/2)
		outer := brightness(img, x+d.X*r*2, y+d.Y*r*2)
		if abs(center-inner) > 25 || abs(inner-outer) < 28 {
			return false
		}
		sign := 1
		if inner < outer {
			sign = -1
		}
		if polarity != 0 && polarity != sign {
			return false
		}
		polarity = sign
	}
	return true
}

// ExtractPopupAddress reads only the immediately adjacent address under the
// largest matching heading. The popup can overlap the sidebar, unlike a legacy
// detail pane. Stop at status text or controls rather than admitting map labels.
func ExtractPopupAddress(lines []TextLine, name string) string {
	var header TextLine
	for _, l := range lines {
		if matchesEntityHeader(l.Text, name) && l.Height > header.Height {
			header = l
		}
	}
	if header.Height == 0 {
		return ""
	}
	candidates := append([]TextLine(nil), lines...)
	sort.SliceStable(candidates, func(i, j int) bool { return candidates[i].Y < candidates[j].Y })
	var address []string
	bottom := header.Y + header.Height
	for _, l := range candidates {
		if l.Y < bottom || abs(l.X-header.X) > max(20, header.Height/2) {
			continue
		}
		if l.Y-bottom > header.Height*2 {
			break
		}
		txt := normalizeDetailPaneText(l.Text)
		if skipDetailPaneText(txt) || popupStatusText(txt) || !looksLikeAddressLine(txt) {
			break
		}
		address = append(address, txt)
		bottom = l.Y + l.Height
		if len(address) == 4 {
			break
		}
	}
	return strings.Join(address, ", ")
}

func popupStatusText(text string) bool {
	text = strings.ToLower(strings.TrimSpace(text))
	if isDistance(text) {
		return true
	}
	// Match whole time phrases, avoiding substring matches in street/city
	// names such as Chicago. Numeric ages are not street numbers.
	rest := strings.TrimSpace(strings.TrimLeft(text, "0123456789 "))
	if rest != text && strings.HasSuffix(rest, " ago") {
		return true
	}
	for _, pattern := range GetAppStrings().TimeSuffixes {
		if rest == pattern || (len([]rune(pattern)) > 2 && strings.HasPrefix(text, pattern+" ")) {
			return true
		}
	}
	return false
}
