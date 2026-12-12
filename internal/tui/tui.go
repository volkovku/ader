package tui

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"ader/internal/bookfile"
	"ader/internal/history"

	"github.com/jroimartin/gocui"
)

type reader struct {
	bookPath, workingDir, startDir  string
	bookLabel, version              string
	session                         *history.Session
	opener                          bookDialog
	chapters                        []chapterEntry
	subheadingColor, quotationColor gocui.Attribute
	loaded                          bool
	sourceLines                     []sourceLine
	images                          bookImages
	imageArt                        map[pageImage][]string
	imageBackground                 gocui.Attribute
	graphics                        *terminalGraphics
	paragraphSpacing                int
	paragraphIndent                 int
	authorStyle, bookTitleStyle     TitleStyle
	chapterStyle                    ChapterStyle
	paragraphStyle                  ParagraphStyle
	wrapped                         []line
	lines                           []line
	pageWidth                       int
	pageRows                        int
	pageStarts                      []int
	visible                         int
	spread                          bool
	themeIndex                      int
	themePicker                     *themePicker
	helpOpen                        bool
	helpTop                         int
	textLength                      int
	position                        int
	savePosition                    func(int, float64) error
	currentPage                     int
	totalPages                      int
}

func Run(path, workingDir, startDir string, resume bool) error {
	var themeIDs [len(themes)]string
	for i, theme := range themes {
		themeIDs[i] = theme.ID
	}
	startup, err := history.ReadStartup(themeIDs[:])
	if err != nil {
		return err
	}
	if startup.ThemeID == "" {
		startup.ThemeID = defaultThemeID
	}
	r := &reader{
		spread: true, workingDir: workingDir, startDir: startDir,
		version:    buildVersion(),
		themeIndex: themeIndexForID(startup.ThemeID),
		opener:     bookDialog{showFilename: startup.ShowFilename},
	}
	defer func() {
		if r.session != nil {
			r.session.Close()
		}
	}()
	tty := openGraphicsTTY()
	if tty != nil {
		defer tty.Close()
		r.graphics = &terminalGraphics{out: tty}
	}
	if resume {
		path = startup.BookPath
	}
	if !resume || path != "" {
		if err := r.loadBook(path); err != nil && !(resume && errors.Is(err, os.ErrNotExist)) {
			return err
		}
	}

	g, err := gocui.NewGui(gocui.Output256)
	if err != nil {
		return err
	}
	defer g.Close()
	if r.graphics != nil {
		defer r.graphics.clear()
	}
	defer r.opener.stopFileScroll()
	g.InputEsc = true

	g.SetManagerFunc(r.layout)
	if err := r.bindBookDialog(g); err != nil {
		return err
	}
	if err := r.bindThemePicker(g); err != nil {
		return err
	}
	if err := r.bindHelp(g); err != nil {
		return err
	}
	for _, binding := range []struct {
		key     any
		handler func(*gocui.Gui, *gocui.View) error
	}{
		{gocui.KeyCtrlC, quit},
		{'o', r.readerKey('o', r.showBookDialog)},
		{'q', r.readerKey('q', quit)},
		{'l', r.readerKey('l', r.toggleLayout)},
		{'t', r.readerKey('t', r.openThemePicker)},
		{'?', r.toggleHelp},
	} {
		if err := g.SetKeybinding("", binding.key, gocui.ModNone, binding.handler); err != nil {
			return err
		}
	}
	for _, key := range []any{gocui.KeyArrowRight, gocui.KeyPgdn, 'j', gocui.KeyArrowLeft, gocui.KeyPgup, 'k'} {
		step := 1
		if key == gocui.KeyArrowLeft || key == gocui.KeyPgup || key == 'k' {
			step = -1
		}
		turn := func(*gocui.Gui, *gocui.View) error {
			if !r.opener.active && r.themePicker == nil && !r.helpOpen && r.currentPage > 0 {
				next := max(1, r.currentPage+step*r.visible)
				if next <= r.totalPages && next != r.currentPage {
					return r.goToPage(next, r.pagePosition(next))
				}
			}
			return nil
		}
		if ch, ok := key.(rune); ok {
			turn = r.readerKey(ch, turn)
		}
		if err := g.SetKeybinding("", key, gocui.ModNone, turn); err != nil {
			return err
		}
	}
	if err := g.MainLoop(); err != gocui.ErrQuit {
		return err
	}
	return nil
}

func (r *reader) loadBook(path string) error {
	b, err := bookfile.Open(path)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return err
	}
	author := strings.Join(b.Authors, ", ")
	session, position, err := history.OpenBook(path, author, b.Title)
	if err != nil {
		return err
	}
	if r.session != nil {
		r.session.Close()
	}
	r.session, r.position, r.savePosition = session, position, session.SavePosition
	r.bookPath, r.loaded = path, true
	r.bookLabel = bookStatusLabel(author, b.Title, filepath.Base(path))
	r.sourceLines = readingLines(b)
	r.images = readImageSizes(b.Resources)
	r.imageArt = nil
	if r.graphics != nil {
		r.graphics.clear()
	}
	r.chapters = tocChapters(r.sourceLines, b.TOC)
	r.textLength = 0
	for _, row := range r.sourceLines {
		r.textLength += row.span()
	}
	r.textLength = max(0, r.textLength-1)
	r.pageWidth, r.currentPage, r.totalPages = 0, 0, 0
	return nil
}

func (r *reader) goToPage(page, position int) error {
	if r.savePosition != nil {
		progress := 0.0
		if r.textLength > 0 {
			fraction := float64(min(max(0, position), r.textLength)) / float64(r.textLength)
			progress = math.Round(fraction*10000) / 100
		}
		if err := r.savePosition(position, progress); err != nil {
			return err
		}
	}
	r.position, r.currentPage = position, page
	r.imageArt = nil
	return nil
}

func quit(*gocui.Gui, *gocui.View) error { return gocui.ErrQuit }

func (r *reader) toggleLayout(*gocui.Gui, *gocui.View) error {
	r.spread = !r.spread
	return nil
}

func (r *reader) layout(g *gocui.Gui) error {
	w, h := g.Size()
	var placements []imagePlacement
	if r.opener.active && (w < bookDialogMinWidth || h < bookDialogMinHeight) {
		if err := r.closeBookDialog(g); err != nil {
			return err
		}
	}
	if r.themePicker != nil && (w < themePickerMinWidth || h < themePickerMinHeight) {
		if err := r.closeThemePicker(g); err != nil {
			return err
		}
	}
	if r.helpOpen && !helpFits(w, h) {
		if err := r.closeHelp(g, nil); err != nil {
			return err
		}
	}
	theme := r.activeTheme()
	g.FgColor, g.BgColor = theme.PageText, theme.Background

	const footerHeight = 3
	footerBottom := h
	if h > footerHeight {
		footerBottom--
	}
	pageHeight := footerBottom - footerHeight
	pages := 1
	if r.spread && w >= 12 {
		pages = 2
	}
	if w < 5 || pageHeight < 3 {
		pages = 0
	}
	pageWidth := min(72, w-2)
	if pages == 2 {
		pageWidth = w / 2
	}
	names := []string{"left", "right"}
	for i, name := range names {
		if i >= pages {
			for _, view := range []string{name, name + "-frame", name + "-number"} {
				if err := g.DeleteView(view); err != nil && err != gocui.ErrUnknownView {
					return err
				}
			}
			continue
		}
		width := pageWidth
		x := (w - width) / 2
		if pages == 2 {
			x = i * w / 2
			width = (i+1)*w/2 - x
		}
		if err := drawPageFrame(g, name+"-frame", x, width, pageHeight, theme); err != nil {
			return err
		}
		textBottom := pageHeight - 1
		showNumber := theme.ShowPageNumbers && r.loaded && pageHeight >= 4
		if showNumber {
			textBottom--
		}
		padding := theme.PagePadding.fit(width-2, textBottom-1)
		left, right := x+padding.Left, x+width-1-padding.Right
		v, err := g.SetView(name, left, padding.Top, right, textBottom-padding.Bottom)
		if err != nil && err != gocui.ErrUnknownView {
			return err
		}
		v.Frame = false
		v.FgColor, v.BgColor = theme.PageText, theme.PageBackground
		if r.loaded {
			textWidth, textHeight := v.Size()
			if i == 0 {
				r.paginate(textWidth, textHeight, pages, theme)
			}
			v.Clear()
			fmt.Fprint(v, r.pageText(r.currentPage+i, textWidth))
			if r.graphics != nil {
				placements = r.pageImages(placements, r.currentPage+i, left+1, padding.Top+1, textWidth)
			}
		} else if i == 0 && err == gocui.ErrUnknownView {
			fmt.Fprint(v, "No book open")
		}
		page := r.currentPage + i
		numberView := name + "-number"
		if !showNumber || page > r.totalPages {
			if err := g.DeleteView(numberView); err != nil && err != gocui.ErrUnknownView {
				return err
			}
			continue
		}
		number, err := g.SetView(numberView, left, pageHeight-3, right, pageHeight-1)
		if err != nil && err != gocui.ErrUnknownView {
			return err
		}
		number.Frame = false
		number.FgColor, number.BgColor = theme.PageNumberColor, theme.PageBackground
		number.Clear()
		numberWidth, _ := number.Size()
		label := strconv.Itoa(page)
		if len(label) <= numberWidth {
			if pages == 1 || i == 1 {
				fmt.Fprintf(number, "%*s", numberWidth, label)
			} else {
				fmt.Fprint(number, label)
			}
		}
	}

	status, err := g.SetView("status", -1, max(0, pageHeight)-1, w, footerBottom)
	if err != nil && err != gocui.ErrUnknownView {
		return err
	}
	status.Frame = false
	status.FgColor, status.BgColor = theme.FooterText, theme.FooterBackground
	status.Clear()
	if err := r.drawBookStatus(g, theme, footerBottom < h); err != nil {
		return err
	}
	if w < 3 || h < footerHeight {
		fmt.Fprint(status, r.footerLine(w))
		if r.graphics != nil {
			r.graphics.clear()
		}
		return r.closeBookDialog(g)
	}
	innerWidth := w - 2
	edge := strings.Repeat("─", innerWidth)
	fmt.Fprintf(status, "╭%s╮\n│%s│\n╰%s╯", edge, r.footerLine(innerWidth), edge)
	if err := r.drawBookDialog(g, theme); err != nil {
		return err
	}
	if err := r.drawThemePicker(g, theme); err != nil {
		return err
	}
	if err := r.drawHelp(g, theme); err != nil {
		return err
	}
	if r.graphics != nil {
		if r.opener.active || r.themePicker != nil || r.helpOpen {
			placements = nil
		}
		r.graphics.show(r.bookPath, w, h, placements, r.images, func(draw func()) {
			// The queued update runs after gocui flushes this text layout.
			g.Update(func(*gocui.Gui) error {
				draw()
				return nil
			})
		})
	}
	return nil
}

func (r *reader) footerLine(width int) string {
	controls := "l Layout  t Theme  q Quit"
	if r.loaded {
		controls = "j/k PgUp/PgDn Turn  " + controls
	}
	controls = "o Open  " + controls
	progress := ""
	if r.totalPages > 0 {
		progress = fmt.Sprintf("[%d/%d]", r.currentPage, r.totalPages)
		if len(progress) > width {
			progress = ""
		}
	}
	leftWidth := width - len(progress)
	labelWidth := leftWidth
	if progress != "" {
		labelWidth = max(0, leftWidth-1)
	}
	return fmt.Sprintf("%-*.*s%s", leftWidth, labelWidth, controls, progress)
}

func drawPageFrame(g *gocui.Gui, name string, x, width, height int, theme Theme) error {
	v, err := g.SetView(name, x-1, -1, x+width, height)
	if err != nil && err != gocui.ErrUnknownView {
		return err
	}
	v.Frame = false
	v.FgColor, v.BgColor = theme.PageBorder, theme.PageBackground
	v.Clear()
	edge := strings.Repeat("─", width-2)
	middle := "│" + strings.Repeat(" ", width-2) + "│\n"
	fmt.Fprintf(v, "╭%s╮\n%s╰%s╯", edge, strings.Repeat(middle, height-2), edge)
	return nil
}
