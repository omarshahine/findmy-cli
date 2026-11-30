package findmy

import (
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestDeviceCardHeaderRequiresMatchingTitleAndAction(t *testing.T) {
	title := TextLine{Text: "Sample’s Mac", X: 800, Y: 60, Width: 220, Height: 42}
	button := TextLine{Text: "Play Sound", X: 800, Y: 290, Width: 120, Height: 25}
	sidebar := TextLine{Text: "Sample's Mac", X: 120, Y: 80, Width: 200, Height: 30}
	expected := image.Rect(780, 102, 1400, 262)
	tests := []struct {
		name  string
		title string
		lines []TextLine
		want  image.Rectangle
	}{
		{"verified card", "Sample's Mac", []TextLine{sidebar, title, button}, expected},
		{"only callout", "Sample's Mac", []TextLine{sidebar, title}, image.Rectangle{}},
		{"only sidebar title", "Sample's Mac", []TextLine{sidebar, button}, image.Rectangle{}},
		{"different device", "Sample's Mac Pro", []TextLine{sidebar, title, button}, image.Rectangle{}},
		{"two possible cards", "Sample's Mac", []TextLine{title, title, button}, image.Rectangle{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := detailCardHeader(DeviceDetailCard, tt.lines, tt.title, 2, 680); got != tt.want {
				t.Fatalf("detailCardHeader() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestPersonDetailCardUsesPeopleActions(t *testing.T) {
	title := TextLine{Text: "Sample Person", X: 800, Y: 60, Width: 220, Height: 42}
	contact := TextLine{Text: "Contact", X: 816, Y: 280, Width: 90, Height: 25}
	directions := TextLine{Text: "Directions", X: 1100, Y: 290, Width: 120, Height: 25}
	const scale = 2
	const sidebar = 680
	for _, lines := range [][]TextLine{{title, contact}, {title, directions}, {title, directions, contact}} {
		if header := detailCardHeader(PersonDetailCard, lines, title.Text, scale, sidebar); header.Empty() ||
			header.Max.Y > directions.Y-28 {
			t.Fatalf("unexpected People header %v", header)
		}
		if header := detailCardHeader(DeviceDetailCard, lines, title.Text, scale, sidebar); !header.Empty() {
			t.Fatalf("People actions verified a device card: %v", header)
		}
	}
	for _, lines := range [][]TextLine{
		{title, {Text: "Example, NY · Now", X: 800, Y: 110}},
		{title, {Text: "Directions", X: 1550, Y: 280}},
		{title, {Text: "Directions", X: 1100, Y: 480}},
		{title, {Text: "Play Sound", X: 800, Y: 280}},
	} {
		if header := detailCardHeader(PersonDetailCard, lines, title.Text, scale, sidebar); !header.Empty() {
			t.Fatalf("unverified People header %v", header)
		}
	}
}

func TestReadDeviceCardPrefersAXAndScopesOCRFallback(t *testing.T) {
	helperPath := filepath.Join(t.TempDir(), "helper")
	t.Setenv("FINDMY_HELPER", helperPath)
	w := &Window{X: -100, Y: 20, Width: 1000, Height: 600, PID: 123}
	header := image.Rect(780, 102, 1400, 262)
	lines := []TextLine{
		{Text: "11 Outside Rd, Example, NY 10001", X: 700, Y: 125, Width: 500, Height: 20},
		{Text: "52 Sample Rd,", X: 800, Y: 142, Width: 210, Height: 20},
		{Text: "Example, NY 10001", X: 800, Y: 170, Width: 240, Height: 20},
		{Text: "This Mac", X: 800, Y: 198, Width: 120, Height: 20},
	}
	writeHelper := func(response string) {
		t.Helper()
		body := "#!/bin/sh\n" +
			"[ \"$*\" = 'device-card read 123 290.000 71.000 310.000 80.000' ] || exit 1\n" +
			"printf '%s\\n' '" + response + "'\n"
		if err := os.WriteFile(helperPath, []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	writeHelper(`{"available":true,"text":["Battery charge is 91 percent.","Example College, 22 Fixture St, Example, NY  10001"]}`)
	device, ok := readCardHeader(w, lines, header, 2)
	if !ok || device.PreciseAddress != "Example College, 22 Fixture St" ||
		device.City != "Example" || device.Region != "NY" || device.PostalCode != "10001" {
		t.Fatalf("unexpected AX result: %+v", device)
	}
	writeHelper(`{"available":false,"text":[]}`)
	device, ok = readCardHeader(w, lines, header, 2)
	if !ok || device.PreciseAddress != "52 Sample Rd" ||
		device.City != "Example" || device.Region != "NY" || device.PostalCode != "10001" {
		t.Fatalf("unexpected OCR result: %+v", device)
	}
	device, ok = readCardHeader(w, lines[:1], header, 2)
	if ok || device != (DetailAddress{}) {
		t.Fatalf("unexpected result for outside text: %+v", device)
	}
}

func TestCardAddressRejectsStatusAndCoarseLocation(t *testing.T) {
	for _, text := range []string{"Battery charge is 91 percent.", "Example, NY 10001", "Now · 42 mi", "This Mac", "12 minutes ago"} {
		if address, _, _, _, ok := cardAddress([]string{text}); ok {
			t.Errorf("status or coarse location %q yielded address %q", text, address)
		}
	}
}

func TestDeviceInfoIconRequiresGlyphAndUniqueCircle(t *testing.T) {
	title := TextLine{X: 20, Y: 32, Width: 112, Height: 28}
	img := image.NewGray(image.Rect(0, 0, 400, 140))
	paintIcon := func(center image.Point, glyph bool) {
		for y := -18; y <= 18; y++ {
			for x := -18; x <= 18; x++ {
				radius := math.Hypot(float64(x), float64(y))
				dot := abs(x) <= 2 && y >= -9 && y <= -6
				stem := abs(x) <= 2 && y >= -3 && y <= 8
				if (radius >= 14.5 && radius <= 17.5) || (glyph && (dot || stem)) {
					img.SetGray(center.X+x, center.Y+y, color.Gray{Y: 170})
				}
			}
		}
	}
	center := image.Pt(176, 66)
	paintIcon(center, false)
	if p, ok := findDeviceInfoIcon(img, title, 2); ok {
		t.Fatalf("plain circle identified as Info at %v", p)
	}
	paintIcon(center, true)
	if p, ok := findDeviceInfoIcon(img, title, 2); !ok || abs(p.X-center.X) > 2 || abs(p.Y-center.Y) > 2 {
		t.Fatalf("Info icon at %v, found %v (%t)", center, p, ok)
	}
	paintIcon(image.Pt(260, 66), true)
	if p, ok := findDeviceInfoIcon(img, title, 2); ok {
		t.Fatalf("ambiguous Info icon picked at %v", p)
	}
}
