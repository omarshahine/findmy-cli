package findmy

import (
	"fmt"
	"testing"
)

func TestSidebarPageBudget(t *testing.T) {
	captures, scrolls := 0, 0
	err := scanSidebarPages(true, 4, func() ([]TextLine, error) { captures++; return nil, nil }, func([]TextLine, bool) ([]string, error) { return []string{"overlap", fmt.Sprint(captures)}, nil }, func(int) error { scrolls++; return nil }, func() {})
	if err == nil || captures != maxSidebarPages || scrolls != maxSidebarPages-1 {
		t.Fatalf("captures=%d scrolls=%d err=%v", captures, scrolls, err)
	}
}
func TestSidebarSettlesWithinBudget(t *testing.T) {
	captures := 0
	err := scanSidebarPages(true, 4, func() ([]TextLine, error) { captures++; return nil, nil }, func([]TextLine, bool) ([]string, error) { return []string{"same"}, nil }, func(int) error { return nil }, func() {})
	if err != nil || captures != 3 {
		t.Fatalf("captures=%d err=%v", captures, err)
	}
}
