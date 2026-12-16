package findmy

import (
	"fmt"
	"os"
	"time"
)

// maxSidebarPages bounds ScrollPages so a list that never settles (rows
// re-sorting while distances load) cannot keep it scrolling forever.
const maxSidebarPages = 25

// ScrollPages reads a sidebar that can be longer than the window. It scrolls
// to the top, then captures and OCRs page after page. visit returns the row
// names it parsed from a page.
//
// The helper's scroll is a trackpad-style gesture that macOS accelerates, so
// the distance a step travels varies. Steps are a third of the visible list,
// and a page that shares no row with the one before it means a step jumped
// past rows: ScrollPages backs up half a step and reads again. It stops after
// two pages in a row add nothing new (the bottom), and scrolls back to the top.
//
// Scrolling posts events, which needs Accessibility. Without it only the rows
// in the window are read, and a note on stderr says so.
func ScrollPages(w *Window, shot string, visit func(lines []TextLine, first bool) (names []string, err error)) error {
	canScroll := false
	if p, err := CheckPermissions(); err == nil {
		canScroll = p.Accessibility
	}
	x, y := w.X+SidebarRightPt/2, w.Y+w.Height/2
	if canScroll {
		scrollSidebarToTop(x, y)
		defer scrollSidebarToTop(x, y)
	}
	// The helper scrolls dy*30 points before acceleration; the list starts
	// ~150pt below the top of the window.
	step := (w.Height - 150) / 3 / 30
	if step < 2 {
		step = 2
	}

	return scanSidebarPages(canScroll, step, func() ([]TextLine, error) {
		if err := Capture(w, shot); err != nil {
			return nil, err
		}
		return OCR(shot)
	}, visit, func(dy int) error { return Scroll(x, y, dy) }, func() { time.Sleep(700 * time.Millisecond) })
}

func scanSidebarPages(canScroll bool, step int, capture func() ([]TextLine, error), visit func([]TextLine, bool) ([]string, error), scroll func(int) error, pause func()) error {
	seen := map[string]bool{}
	var prev map[string]bool
	idle, backedUp := 0, false
	for page := 0; page < maxSidebarPages; page++ {
		lines, err := capture()
		if err != nil {
			return err
		}
		names, err := visit(lines, page == 0)
		if err != nil {
			return err
		}
		if !canScroll {
			fmt.Fprintln(os.Stderr, "note: Accessibility is not granted, so only rows visible in the Find My window were read")
			return nil
		}
		cur := map[string]bool{}
		added, overlap := 0, false
		for _, n := range names {
			cur[n] = true
			if prev[n] {
				overlap = true
			}
			if !seen[n] {
				seen[n] = true
				added++
			}
		}
		if page == maxSidebarPages-1 {
			if added == 0 && idle >= 1 && !(prev != nil && !overlap && len(names) > 0 && !backedUp) {
				return nil
			}
			return fmt.Errorf("sidebar scan incomplete: reached %d-page capture limit", maxSidebarPages)
		}
		if prev != nil && !overlap && len(names) > 0 && !backedUp {
			// Jumped past at least one row: go back half a step, read again.
			backedUp = true
			if err := scroll(step/2 + 1); err != nil {
				return fmt.Errorf("scroll sidebar: %w", err)
			}
			pause()
			continue
		}
		backedUp = false
		if added == 0 {
			idle++
		} else {
			idle = 0
		}
		if page > 0 && idle >= 2 {
			return nil
		}
		prev = cur
		if err := scroll(-step); err != nil {
			return fmt.Errorf("scroll sidebar: %w", err)
		}
		pause()
	}
	return fmt.Errorf("sidebar scan incomplete: capture limit reached")
}

func scrollSidebarToTop(x, y int) {
	for i := 0; i < 3; i++ {
		_ = Scroll(x, y, 40)
	}
	time.Sleep(600 * time.Millisecond)
}
