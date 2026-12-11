package tui

import "testing"

func TestPaginateAndResize(t *testing.T) {
	r := reader{text: "раз два\nтри четыре\n\nпять"}
	r.paginate(4, 2, 2)
	if r.pageText(1) != "раз\nдва" || r.pageText(2) != "три\nчеты" || r.pageText(3) != "ре\n" || r.pageText(4) != "пять" {
		t.Fatalf("unexpected wrapped lines: %+v", r.lines)
	}
	r.currentPage = 2
	r.paginate(10, 1, 1)
	if r.pageText(r.currentPage) != "три четыре" {
		t.Fatalf("lost reading position on resize: %q", r.pageText(r.currentPage))
	}
}
