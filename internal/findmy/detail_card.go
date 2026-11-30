package findmy

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type deviceCardAXResult struct {
	Available bool
	Opened    bool
	Text      []string
}

type DetailCardKind int

const (
	DeviceDetailCard DetailCardKind = iota
	PersonDetailCard
)

type DetailAddress struct {
	PreciseAddress string
	City           string
	Region         string
	PostalCode     string
}

var detailCardNameReplacer = strings.NewReplacer("’", "'", "‘", "'")

// SameDetailCardName compares the complete title. AppKit and Vision can use
// different apostrophes, but partial names cannot identify a detail card.
func SameDetailCardName(a, b string) bool {
	a = detailCardNameReplacer.Replace(normalizeDetailPaneText(a))
	b = detailCardNameReplacer.Replace(normalizeDetailPaneText(b))
	return a != "" && strings.EqualFold(a, b)
}

// ReadDetailCard uses each screenshot to locate either the selected card's
// header or the More Info control next to its map callout.
func ReadDetailCard(w *Window, kind DetailCardKind, name string, row TextLine, initial []TextLine, scale float64, sidebarRight int) (DetailAddress, error) {
	if header := detailCardHeader(kind, initial, name, scale, sidebarRight); !header.Empty() {
		if address, ok := readCardHeader(w, initial, header, scale); ok {
			return address, nil
		}
		return DetailAddress{}, errors.New("the verified card did not expose a street address")
	}
	dir, err := os.MkdirTemp("", "findmy-detail-card-*")
	if err != nil {
		return DetailAddress{}, errors.New("could not create a temporary capture directory")
	}
	defer os.RemoveAll(dir)
	toScreen := func(p int, offset int) int { return offset + int(float64(p)/scale) }
	if err := Click(toScreen(row.X+row.Width/2, w.X), toScreen(row.Y+row.Height/2, w.Y)); err != nil {
		return DetailAddress{}, errors.New("could not select the sidebar row")
	}
	shot := filepath.Join(dir, "detail-card.png")
	deadline := time.Now().Add(7 * time.Second)
	pressed, axAvailable := false, true
	status := "could not verify the selected map callout"
	for time.Now().Before(deadline) {
		time.Sleep(350 * time.Millisecond)
		if err := Capture(w, shot); err != nil {
			return DetailAddress{}, errors.New("could not capture the Find My window")
		}
		lines, err := OCR(shot)
		if err != nil {
			return DetailAddress{}, errors.New("could not read the Find My window")
		}
		if header := detailCardHeader(kind, lines, name, scale, sidebarRight); !header.Empty() {
			if address, ok := readCardHeader(w, lines, header, scale); ok {
				return address, nil
			}
			status = "the verified card did not expose a street address"
			continue
		}
		if pressed {
			continue
		}
		title, ok := uniqueMapTitle(lines, name, sidebarRight)
		if !ok || (kind == DeviceDetailCard && findPlaySoundButton(lines) != nil) {
			continue
		}
		status = "could not locate or activate the Info button"
		// Search only beside the verified callout title. AXPress is limited
		// to one recognized More Info button within these bounds.
		right, top := title.X+title.Width, title.Y
		region := image.Rect(right, top-int(22*scale), right+int(90*scale), top+title.Height+int(36*scale))
		if axAvailable {
			result := deviceCardAX(w, "open", region, scale)
			pressed, axAvailable = result.Opened, result.Available
		}
		if !pressed {
			if point, ok := deviceInfoIcon(shot, title, scale); ok {
				target := image.Rectangle{Min: point, Max: point.Add(image.Pt(2, 2))}
				pressed = deviceCardAX(w, "click-info", target, scale).Opened
			}
		}
		if pressed {
			status = "activated Info but could not verify the resulting card"
		}
	}
	return DetailAddress{}, errors.New(status)
}

func uniqueMapTitle(lines []TextLine, name string, sidebarRight int) (TextLine, bool) {
	var title TextLine
	found := false
	for _, line := range lines {
		if line.X <= sidebarRight || !SameDetailCardName(line.Text, name) {
			continue
		}
		if found {
			return TextLine{}, false
		}
		title, found = line, true
	}
	return title, found
}

func detailCardHeader(kind DetailCardKind, lines []TextLine, name string, scale float64, sidebarRight int) image.Rectangle {
	title, ok := uniqueMapTitle(lines, name, sidebarRight)
	if !ok {
		return image.Rectangle{}
	}
	// A map callout can also contain the exact name. The card has a primary
	// action below the header. People cards can place Directions in a second column.
	actionY := 0
	for _, line := range lines {
		gap := line.Y - (title.Y + title.Height)
		if gap < int(28*scale) || gap > int(160*scale) || !isCardAction(kind, line, title, scale) {
			continue
		}
		if actionY == 0 || line.Y < actionY {
			actionY = line.Y
		}
	}
	if actionY == 0 {
		return image.Rectangle{}
	}
	return image.Rect(title.X-int(10*scale), title.Y+title.Height,
		title.X+int(300*scale), actionY-int(14*scale))
}

func isCardAction(kind DetailCardKind, line, title TextLine, scale float64) bool {
	dx := line.X - title.X
	if kind == DeviceDetailCard {
		return abs(dx) <= int(18*scale) && isPlaySoundLabel(line.Text)
	}
	label := strings.TrimSpace(line.Text)
	return (abs(dx) <= int(24*scale) && strings.EqualFold(label, "Contact")) ||
		(dx >= -int(24*scale) && dx <= int(225*scale) && strings.EqualFold(label, "Directions"))
}

func deviceCardAX(w *Window, action string, region image.Rectangle, scale float64) deviceCardAXResult {
	// AX coordinates are global screen points. The screenshot uses local pixels.
	window := image.Rect(0, 0, int(float64(w.Width)*scale), int(float64(w.Height)*scale))
	region = region.Intersect(window)
	if region.Empty() {
		return deviceCardAXResult{}
	}
	screenArg := func(px int, offset int) string {
		return strconv.FormatFloat(float64(offset)+float64(px)/scale, 'f', 3, 64)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, helper(), "device-card", action, strconv.Itoa(w.PID),
		screenArg(region.Min.X, w.X), screenArg(region.Min.Y, w.Y),
		screenArg(region.Dx(), 0), screenArg(region.Dy(), 0)).Output()
	var result deviceCardAXResult
	if err != nil || json.Unmarshal(out, &result) != nil {
		return deviceCardAXResult{}
	}
	return result
}

func readCardHeader(w *Window, lines []TextLine, header image.Rectangle, scale float64) (DetailAddress, bool) {
	read := deviceCardAX(w, "read", header, scale)
	if precise, city, region, postal, ok := cardAddress(read.Text); ok {
		return DetailAddress{precise, city, region, postal}, true
	}

	// The OCR frame was already needed to verify the title and card. Use
	// only lines entirely inside the verified address area as a fallback.
	var headerLines []TextLine
	for _, l := range lines {
		if abs(l.X-header.Min.X-int(10*scale)) <= int(18*scale) &&
			image.Rect(l.X, l.Y, l.X+l.Width, l.Y+l.Height).In(header) {
			headerLines = append(headerLines, l)
		}
	}
	sort.SliceStable(headerLines, func(i, j int) bool { return headerLines[i].Y < headerLines[j].Y })
	var candidate, precise, city, region, postal string
	for _, l := range headerLines {
		if skipDetailPaneText(l.Text) || strings.ContainsAny(l.Text, "•·%") {
			break
		}
		candidate = strings.TrimSpace(candidate + " " + l.Text)
		if address, locality, state, code, ok := cardAddress([]string{candidate}); ok {
			if precise == "" || state != "" {
				precise, city, region, postal = address, locality, state, code
			}
			if postal != "" {
				break
			}
		}
	}
	if precise != "" {
		return DetailAddress{precise, city, region, postal}, true
	}
	return DetailAddress{}, false
}

var cardHouseNumber = regexp.MustCompile(`(^|[ ,])\p{Nd}{1,6}[\p{L}]?[- ]+\p{L}`)

func cardAddress(texts []string) (precise, city, region, postal string, ok bool) {
	for _, value := range texts {
		value = normalizeDetailPaneText(value)
		if strings.ContainsAny(value, "•·%") || skipDetailPaneText(value) {
			continue
		}
		parts := strings.Split(value, ",")
		if len(parts) >= 3 {
			prefix := strings.TrimRight(strings.TrimSpace(strings.Join(parts[:len(parts)-2], ",")), ",")
			suffix := strings.TrimSpace(strings.Join(parts[len(parts)-2:], ","))
			if city, region, postal, ok := parseCityRegionPostal(suffix); ok && cardHouseNumber.MatchString(prefix) {
				return prefix, city, region, postal, true
			}
		}
		if cardHouseNumber.MatchString(value) {
			for _, word := range strings.Fields(strings.ToLower(value)) {
				if streetWords[strings.Trim(word, ".,")] {
					return value, "", "", "", true
				}
			}
		}
	}
	return "", "", "", "", false
}
