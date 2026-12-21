package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"ader/internal/book"
	"ader/internal/bookfile"
	"ader/internal/history"
	"ader/internal/library"
	"ader/internal/piper"
	"ader/internal/tts"

	"github.com/jroimartin/gocui"
)

type reader struct {
	bookPath, workingDir, startDir  string
	bookLabel, version              string
	bookLanguage                    string
	narration                       narration
	session                         *history.Session
	opener                          bookDialog
	libraryScreen                   *libraryScreen
	libraryDirectories              map[string]*library.Directory
	chapters                        []chapterEntry
	chapterModal                    *chapterDialog
	subheadingColor, quotationColor gocui.Attribute
	pageForeground                  gocui.Attribute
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
	selection                       *textSelection
	helpOpen                        bool
	helpTop                         int
	textLength                      int
	position                        history.Position
	savePosition                    func(history.Position, float64) error
	currentPage                     int
	totalPages                      int
}

func Run(path, workingDir, startDir string, resume bool, engine piper.Engine, speech tts.Options) error {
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
		narration:  narration{engine: engine, options: speech},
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
	location := book.Location{Path: path}
	if resume {
		location = book.Location{Path: startup.BookPath, Member: startup.BookMember}
	}
	if !resume || location.Path != "" {
		if err := r.loadBook(location); err != nil && !(resume && errors.Is(err, os.ErrNotExist)) {
			return err
		}
	}

	g, err := gocui.NewGui(gocui.Output256)
	if err != nil {
		return err
	}
	defer g.Close()
	defer func() {
		r.narration.stop()
		r.narration.workers.Wait()
	}()
	if r.graphics != nil {
		defer r.graphics.clear()
	}
	defer r.opener.stopFileScroll()
	defer r.opener.cancelLibraryAdd()
	defer func() {
		if r.libraryScreen != nil {
			r.libraryScreen.cancelSearch()
			r.libraryScreen.cancelIndex()
		}
	}()
	if err := r.bindKeys(g); err != nil {
		return err
	}
	if err := g.MainLoop(); err != gocui.ErrQuit {
		return err
	}
	return nil
}

func (r *reader) bindKeys(g *gocui.Gui) error {
	g.InputEsc = true

	g.SetManagerFunc(r.layout)
	if err := r.bindBookDialog(g); err != nil {
		return err
	}
	if err := r.bindChapterDialog(g); err != nil {
		return err
	}
	if err := r.bindLibraryAdd(g); err != nil {
		return err
	}
	if err := r.bindLibraryScreen(g); err != nil {
		return err
	}
	if err := r.bindThemePicker(g); err != nil {
		return err
	}
	if err := r.bindHelp(g); err != nil {
		return err
	}
	if err := r.bindTextSelection(g); err != nil {
		return err
	}
	if r.narration.engine.Available() {
		if err := g.SetKeybinding("", 's', gocui.ModNone, r.withoutTextSelection(func(g *gocui.Gui, v *gocui.View) error {
			if r.libraryScreen != nil {
				return nil
			}
			return r.withoutNarrationModal(r.readerKey('s', r.toggleNarration))(g, v)
		})); err != nil {
			return err
		}
		if err := r.bindNarrationDialog(g); err != nil {
			return err
		}
		if err := g.SetKeybinding("", gocui.KeySpace, gocui.ModNone, r.withoutTextSelection(r.toggleNarrationPause)); err != nil {
			return err
		}
		if err := g.SetKeybinding("", gocui.KeyTab, gocui.ModNone, r.withoutTextSelection(func(g *gocui.Gui, _ *gocui.View) error {
			if r.libraryScreen != nil {
				return nil
			}
			return r.seekNarration(g, 1)
		})); err != nil {
			return err
		}
		if err := g.SetKeybinding("", gocui.KeyBacktab, gocui.ModNone, r.withoutTextSelection(func(g *gocui.Gui, _ *gocui.View) error {
			if r.libraryScreen != nil {
				return nil
			}
			return r.seekNarration(g, -1)
		})); err != nil {
			return err
		}
	}
	for _, binding := range []struct {
		key     any
		handler func(*gocui.Gui, *gocui.View) error
	}{
		{gocui.KeyCtrlC, quit},
		{'o', r.readerKey('o', r.showBookDialog)},
		{'c', r.readerKey('c', r.openChapterDialog)},
		{'q', r.readerKey('q', quit)},
		{'l', r.readerKey('l', r.toggleLayout)},
		{'t', r.readerKey('t', r.openThemePicker)},
		{'?', r.toggleHelp},
	} {
		handler := r.withoutNarrationModal(binding.handler)
		if binding.key != gocui.KeyCtrlC {
			handler = r.withoutTextSelection(handler)
		}
		if err := g.SetKeybinding("", binding.key, gocui.ModNone, handler); err != nil {
			return err
		}
	}
	for _, key := range []any{gocui.KeyArrowRight, gocui.KeyPgdn, 'j', gocui.KeyArrowLeft, gocui.KeyPgup, 'k'} {
		arrow, _ := key.(gocui.Key)
		step := 1
		if key == gocui.KeyArrowLeft || key == gocui.KeyPgup || key == 'k' {
			step = -1
		}
		turn := func(*gocui.Gui, *gocui.View) error {
			if s := r.selection; s != nil {
				if arrow == gocui.KeyArrowLeft || arrow == gocui.KeyArrowRight {
					s.move(arrow, false)
				}
				return nil
			}
			if r.libraryScreen == nil && !r.opener.active && r.themePicker == nil && !r.helpOpen && r.chapterModal == nil && r.currentPage > 0 {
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
		if err := g.SetKeybinding("", key, gocui.ModNone, r.withoutNarrationModal(turn)); err != nil {
			return err
		}
	}
	return nil
}

func (r *reader) loadBook(location book.Location) error {
	b, err := bookfile.OpenLocation(context.Background(), location)
	if err != nil {
		if location.Member != "" {
			return err
		}
		return fmt.Errorf("%s: %w", location.Path, err)
	}
	return r.useBook(location, b)
}

func (r *reader) useBook(location book.Location, b *book.Book) error {
	path, err := filepath.Abs(location.Path)
	if err != nil {
		return err
	}
	location.Path = path
	author := strings.Join(b.Authors, ", ")
	session, position, err := history.OpenBook(location, author, b.Title)
	if err != nil {
		return err
	}
	if r.session != nil {
		r.session.Close()
	}
	r.session, r.position, r.savePosition = session, position, session.SavePosition
	r.narration.stop()
	r.bookPath, r.loaded = path, true
	if r.narration.engine.Available() {
		r.bookLanguage = tts.BookLanguage(b)
	}
	r.bookLabel = bookStatusLabel(author, b.Title, locationFallbackTitle(location))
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

func (r *reader) goToPage(page int, position history.Position) error {
	if err := r.setReadingPage(page, position); err != nil {
		return err
	}
	r.narration.stop()
	return nil
}

func (r *reader) setReadingPage(page int, position history.Position) error {
	if r.savePosition != nil {
		if err := r.savePosition(position, progressPercent(r.readingFraction(page, position.Offset))); err != nil {
			return err
		}
	}
	r.position, r.currentPage = position, page
	r.imageArt = nil
	return nil
}

func quit(*gocui.Gui, *gocui.View) error { return gocui.ErrQuit }

func (r *reader) toggleLayout(*gocui.Gui, *gocui.View) error {
	r.narration.stop()
	r.spread = !r.spread
	return nil
}

func (r *reader) readingViewport(w, h int) (pages, pageHeight, progressBottom int) {
	progressBottom = h
	if h > 1 {
		progressBottom--
	}
	pageHeight = progressBottom - 1
	switch {
	case w < 5 || pageHeight < 3:
		pages = 0
	case r.spread && w >= 12:
		pages = 2
	default:
		pages = 1
	}
	return
}

func (r *reader) layout(g *gocui.Gui) error {
	w, h := g.Size()
	var placements []imagePlacement
	if r.libraryScreen != nil && (w < libraryScreenMinWidth || h < libraryScreenMinHeight) {
		if err := r.closeLibraryScreen(g); err != nil {
			return err
		}
	}
	if r.opener.active && (w < bookDialogMinWidth || h < bookDialogMinHeight) {
		if err := r.closeBookDialog(g); err != nil {
			return err
		}
	}
	if r.chapterModal != nil && (w < chapterDialogMinWidth || h < chapterDialogMinHeight) {
		if err := r.closeChapterDialog(g); err != nil {
			return err
		}
	}
	if r.themePicker != nil && (w < themePickerMinWidth || h < themePickerMinHeight) {
		if err := r.closeThemePicker(g); err != nil {
			return err
		}
	}
	if r.helpOpen && !r.helpFitsFor(w, h) {
		if err := r.closeHelp(g, nil); err != nil {
			return err
		}
	}
	if job := r.narration.job; job != nil {
		r.attemptNarrationPreview(g, job)
	}
	if s := r.selection; s != nil && (w != s.width || h != s.height || r.currentPage != s.page || r.narration.modal()) {
		if err := r.stopTextSelection(g, nil); err != nil {
			return err
		}
	}
	theme := r.activeTheme()
	g.FgColor, g.BgColor = theme.PageText, theme.Background

	pages, pageHeight, progressBottom := r.readingViewport(w, h)
	pageWidth := min(72, w-2)
	if pages == 2 {
		pageWidth = w / 2
	}
	for i, name := range readingPageViews {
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
			text := r.pageText(r.currentPage+i, textWidth)
			if strings.HasPrefix(text, "\n") {
				// gocui needs an initial cell to retain the first blank row.
				fmt.Fprint(v, " ")
			}
			fmt.Fprint(v, text)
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

	if err := r.drawTextCaret(g); err != nil {
		return err
	}

	status, err := g.SetView("status", -1, pageHeight-1, w, progressBottom)
	if err != nil && err != gocui.ErrUnknownView {
		return err
	}
	status.Frame = false
	status.FgColor, status.BgColor = theme.FooterText, theme.Background
	status.Clear()
	if pages > 0 {
		fmt.Fprint(status, r.progressLine(w, theme))
	}
	if err := r.drawBookStatus(g, theme, progressBottom < h); err != nil {
		return err
	}
	if err := r.drawBookDialog(g, theme); err != nil {
		return err
	}
	if err := r.drawChapterDialog(g, theme); err != nil {
		return err
	}
	if err := r.drawThemePicker(g, theme); err != nil {
		return err
	}
	if err := r.drawHelp(g, theme); err != nil {
		return err
	}
	if err := r.drawNarrationDialog(g, theme); err != nil {
		return err
	}
	if err := r.drawLibraryAdd(g, theme); err != nil {
		return err
	}
	if err := r.drawLibraryScreen(g, theme); err != nil {
		return err
	}
	if err := r.drawLibrarySort(g, theme); err != nil {
		return err
	}
	if r.graphics != nil {
		if r.opener.active || r.chapterModal != nil || r.libraryScreen != nil || r.themePicker != nil || r.helpOpen || r.narration.modal() {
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
