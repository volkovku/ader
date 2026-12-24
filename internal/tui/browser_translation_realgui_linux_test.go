//go:build linux

package tui

import (
	"context"
	"errors"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	translationservice "ader/internal/translation"
	"ader/internal/tui/translation"
)

func TestBrowserTranslationFromReaderSelection(t *testing.T) {
	if os.Getenv(translationRealGUIEnv) != "1" {
		runRealGUITest(t, t.Name(), 80, 24, []string{translationRealGUIEnv + "=1"}, true)
		return
	}
	const first = "a 界&%+?#=/"
	const second = "second row"
	const want = first + "\n" + second
	detections := make(chan string, 8)
	opened := make(chan string, 8)
	client := &http.Client{Transport: browserTranslationTransport(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodPost || req.URL.Host != "translate.google.com" ||
			req.URL.Path != "/translate_a/single" || req.URL.Query().Get("dt") != "ld" || req.URL.Query().Get("sl") != "auto" {
			return nil, errors.New("unexpected request to Google")
		}
		if err := req.ParseForm(); err != nil {
			return nil, err
		}
		detections <- req.PostForm.Get("q")
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"src":"en-GB"}`))}, nil
	})}
	service := translationservice.NewService(func(context.Context) ([]string, error) {
		return []string{"zza", "eng-US", "ru", "fr"}, nil
	}, client)
	dialog := make(chan string, 2)
	r := newBrowserTranslationReader(t, StartupOptions{
		BrowserTranslationURL: service.BrowserURL,
		OpenBrowser: func(_ context.Context, address string) error {
			opened <- address
			return nil
		},
		Translate: func(_ context.Context, text string) (translation.Result, error) {
			dialog <- text
			return translation.Result{Text: "Result", Source: "en", Target: "ru"}, nil
		},
	}, first, second)
	gui := startChapterModalGUI(t, r)
	wait := func(label string, ready func() bool) { waitRealGUI(t, gui.g, gui.loop, label, ready) }
	wait("reader is focused", func() bool { return chapterCurrentViewName(gui.g) == "status" })

	gui.send(t, "TЕvT"+chapterModalRight+"\x1b[1;2CT", "ignore ordinary, empty and whitespace-only selections")
	checkNoTranslationRequest(t, detections)
	checkNoTranslationRequest(t, opened)
	gui.send(t, chapterModalEsc+"v}}", "select both paragraphs")
	before := realGUIUpdate(t, gui.g, gui.loop, "capture reading position, focus and selection", func() [3]any {
		return [3]any{r.Reading(), r.Selection(), chapterCurrentViewName(gui.g)}
	})
	for _, key := range []string{"T", "Е"} {
		gui.send(t, key, "open Google Translate with "+key)
		wait("browser receives the passage and the status clears", func() bool {
			return len(opened) == 1 && !strings.Contains(realGUIFrameText(gui.g, "book-status"), "Opening")
		})
		checkBrowserTranslationURL(t, <-opened, want, "en-GB", "ru")
		checkTranslationRequest(t, detections, want)
		after := realGUIUpdate(t, gui.g, gui.loop, "capture reader after browser handoff", func() [3]any {
			return [3]any{r.Reading(), r.Selection(), chapterCurrentViewName(gui.g)}
		})
		if after != before || !after[1].(SelectionState).Active {
			t.Fatalf("browser shortcut changed reader from %+v to %+v", before, after)
		}
	}

	for _, key := range []string{"t", "е"} {
		gui.send(t, key, "open the existing Translation dialog with "+key)
		wait("Translation dialog shows the result", func() bool {
			return chapterCurrentViewName(gui.g) == translation.TranslationPane &&
				strings.Contains(realGUIFrameText(gui.g, translation.TranslationPane), "Result")
		})
		checkTranslationRequest(t, dialog, want)
		gui.send(t, chapterModalEsc, "return to reader")
	}
	setRealGUITerminalSize(t, 17, 12)
	wait("reader at an undersized Translation dialog width", func() bool {
		width, _ := gui.g.Size()
		return width == 17 && !r.Selecting()
	})
	gui.send(t, "v\x1b[1;2Ct", "in-app translation cannot fit")
	wait("reader asks to widen terminal", func() bool {
		return strings.Contains(realGUIFrameText(gui.g, "book-status"), "Widen terminal")
	})
	gui.send(t, "T", "browser translation fits")
	wait("browser receives text from the narrow reader", func() bool { return len(opened) == 1 })
	checkBrowserTranslationURL(t, <-opened, "a", "en-GB", "ru")
	checkTranslationRequest(t, detections, "a")
	checkNoTranslationRequest(t, dialog)
}

func TestBrowserTranslationSelectionLength(t *testing.T) {
	if os.Getenv(translationRealGUIEnv) != "1" {
		runRealGUITest(t, t.Name(), 80, 24, []string{translationRealGUIEnv + "=1"}, true)
		return
	}
	want := "界" + strings.Repeat(" x", 2499) + "界"
	detections := make(chan string, 2)
	opened := make(chan string, 2)
	r := newBrowserTranslationReader(t, StartupOptions{
		BrowserTranslationURL: func(_ context.Context, text string) (string, error) {
			detections <- text
			return "https://translate.google.com/", nil
		},
		OpenBrowser: func(_ context.Context, address string) error {
			opened <- address
			return nil
		},
	}, want+"界")
	gui := startChapterModalGUI(t, r)
	gui.send(t, "v}T", "reject a selection of 5,001 Unicode code points")
	waitRealGUI(t, gui.g, gui.loop, "oversized selection remains active", func() bool {
		return r.Selecting() && gui.g.Cursor &&
			strings.Contains(realGUIFrameText(gui.g, "book-status"), "Shorten selection to 5,000")
	})
	checkNoTranslationRequest(t, detections)
	checkNoTranslationRequest(t, opened)

	gui.send(t, "\x1b[1;2DT", "open a selection of 5,000 Unicode code points")
	waitRealGUI(t, gui.g, gui.loop, "selected text at the limit reaches the opener", func() bool {
		return r.Selecting() && gui.g.Cursor && len(opened) == 1
	})
	checkTranslationRequest(t, detections, want)
}

func TestBrowserTranslationProgressAndRetry(t *testing.T) {
	if os.Getenv(translationRealGUIEnv) != "1" {
		runRealGUITest(t, t.Name(), 80, 24, []string{translationRealGUIEnv + "=1"}, true)
		return
	}
	r, detections, openers := newControlledBrowserTranslation(t)
	gui := startChapterModalGUI(t, r)
	status := func() string { return realGUIFrameText(gui.g, "book-status") }
	wait := func(label string, ready func() bool) { waitRealGUI(t, gui.g, gui.loop, label, ready) }

	gui.send(t, "v\x1b[1;2CTTЕ", "start detection and repeat the shortcut")
	first := nextBrowserTranslationAttempt(t, detections, "a")
	wait("detection progress while the selection owns focus", func() bool {
		return strings.Contains(status(), "Detecting language") && gui.g.Cursor && r.Selecting()
	})
	checkNoBrowserTranslationAttempt(t, detections)
	checkNoBrowserTranslationAttempt(t, openers)
	first.reply <- browserTranslationReply{err: translationservice.ErrNoTarget}
	wait("a language failure offers retry", func() bool {
		return strings.Contains(status(), "No different supported language") && strings.Contains(status(), "Shift+T")
	})
	checkNoBrowserTranslationAttempt(t, openers)

	gui.send(t, "Е", "retry language detection on the Russian layout")
	second := nextBrowserTranslationAttempt(t, detections, "a")
	second.reply <- browserTranslationReply{address: "https://translate.google.com/?text=a"}
	open := nextBrowserTranslationAttempt(t, openers, "https://translate.google.com/?text=a")
	wait("browser handoff remains responsive", func() bool {
		return strings.Contains(status(), "Opening Google Translate") && gui.g.Cursor && r.Selecting()
	})
	gui.send(t, "TTЕ", "repeat the shortcut during the browser handoff")
	checkNoBrowserTranslationAttempt(t, detections)
	checkNoBrowserTranslationAttempt(t, openers)
	open.reply <- browserTranslationReply{err: errors.New("desktop handler unavailable")}
	wait("browser launch failure offers retry", func() bool {
		return strings.Contains(status(), "desktop handler unavailable") && strings.Contains(status(), "Shift+T")
	})

	gui.send(t, "T", "retry after the browser launch failure")
	third := nextBrowserTranslationAttempt(t, detections, "a")
	third.reply <- browserTranslationReply{address: "https://translate.google.com/?text=a"}
	open = nextBrowserTranslationAttempt(t, openers, "https://translate.google.com/?text=a")
	open.reply <- browserTranslationReply{}
	wait("successful handoff returns to the selection status", func() bool {
		return strings.Contains(status(), "? - help") && gui.g.Cursor && r.Selection().Text == "a"
	})
}

func TestBrowserTranslationCancelsOnReaderChanges(t *testing.T) {
	if os.Getenv(translationRealGUIEnv) != "1" {
		runRealGUITest(t, t.Name(), 80, 24, []string{translationRealGUIEnv + "=1"}, true)
		return
	}
	r, detections, openers := newControlledBrowserTranslation(t)
	gui := startChapterModalGUI(t, r)
	wait := func(label string, ready func() bool) { waitRealGUI(t, gui.g, gui.loop, label, ready) }
	late := browserTranslationReply{address: "https://translate.google.com/?text=stale"}

	gui.send(t, "v\x1b[1;2CT"+chapterModalEsc, "cancel with Escape queued behind Shift+T")
	first := nextBrowserTranslationAttempt(t, detections, "a")
	checkBrowserTranslationCanceled(t, first)
	first.reply <- late
	wait("Escape restores reading focus", func() bool {
		return !r.Selecting() && !gui.g.Cursor && chapterCurrentViewName(gui.g) == "status"
	})

	gui.send(t, "v\x1b[1;2CT", "start detection before changing the selection")
	second := nextBrowserTranslationAttempt(t, detections, "a")
	gui.send(t, "\x1b[1;2CT", "extend the selected passage and immediately translate the new selection")
	checkBrowserTranslationCanceled(t, second)
	second.reply <- late
	third := nextBrowserTranslationAttempt(t, detections, "ab")

	setRealGUITerminalSize(t, 38, 12)
	wait("resize clears the selection", func() bool {
		width, _ := gui.g.Size()
		return width == 38 && !r.Selecting()
	})
	checkBrowserTranslationCanceled(t, third)
	third.reply <- late

	gui.send(t, "v\x1b[1;2CT", "start detection before opening the in-app Translation dialog")
	fourth := nextBrowserTranslationAttempt(t, detections, "a")
	gui.send(t, "t", "let the Translation dialog take focus while detection is pending")
	wait("Translation dialog owns focus while the selection survives", func() bool {
		return chapterCurrentViewName(gui.g) == translation.TranslationPane && r.Selecting()
	})
	checkBrowserTranslationCanceled(t, fourth)
	fourth.reply <- late
	gui.send(t, chapterModalEsc+"T", "return to the selection and start a fresh request")
	fifth := nextBrowserTranslationAttempt(t, detections, "a")
	fifth.reply <- browserTranslationReply{address: "https://translate.google.com/?text=fresh"}
	open := nextBrowserTranslationAttempt(t, openers, "https://translate.google.com/?text=fresh")
	gui.send(t, chapterModalEsc, "cancel a pending browser handoff with Escape")
	checkBrowserTranslationCanceled(t, open)
	open.reply <- late
	wait("the canceled handoff leaves reading mode active", func() bool {
		return !r.Selecting() && chapterCurrentViewName(gui.g) == "status"
	})
	checkNoBrowserTranslationAttempt(t, openers)
}

func TestBrowserTranslationSurvivesUnchangedSelection(t *testing.T) {
	if os.Getenv(translationRealGUIEnv) != "1" {
		runRealGUITest(t, t.Name(), 80, 24, []string{translationRealGUIEnv + "=1"}, true)
		return
	}
	r, detections, openers := newControlledBrowserTranslation(t)
	gui := startChapterModalGUI(t, r)
	gui.send(t, "vv]vT", "toggle off before starting detection for the entire selection")
	first := nextBrowserTranslationAttempt(t, detections, "abc")
	gui.send(t, "v"+chapterModalRight+"T", "toggle on, try to extend beyond the end and repeat the shortcut")
	if err := first.ctx.Err(); err != nil {
		t.Fatalf("moving beyond the end of the book canceled the unchanged selection: %v", err)
	}
	checkNoBrowserTranslationAttempt(t, detections)
	const address = "https://translate.google.com/?text=abc"
	first.reply <- browserTranslationReply{address: address}
	nextBrowserTranslationAttempt(t, openers, address).reply <- browserTranslationReply{}
	waitRealGUI(t, gui.g, gui.loop, "successful handoff keeps the entire selection", func() bool {
		return r.Selection().Text == "abc" && strings.Contains(realGUIFrameText(gui.g, "book-status"), "? - help")
	})

	gui.send(t, "T", "start another request for the entire selection")
	second := nextBrowserTranslationAttempt(t, detections, "abc")
	gui.send(t, chapterModalLeft, "shorten the range with Shift toggled on")
	checkBrowserTranslationCanceled(t, second)
	second.reply <- browserTranslationReply{address: address}
	waitRealGUI(t, gui.g, gui.loop, "the shortened selection survives cancellation", func() bool {
		return r.Selection().Text == "ab"
	})
	checkNoBrowserTranslationAttempt(t, openers)
}

type browserTranslationReply struct {
	address string
	err     error
}

type browserTranslationAttempt struct {
	ctx   context.Context
	value string
	reply chan browserTranslationReply
}

func newControlledBrowserTranslation(t *testing.T) (*AppPresenter, <-chan browserTranslationAttempt, <-chan browserTranslationAttempt) {
	t.Helper()
	detections := make(chan browserTranslationAttempt, 8)
	openers := make(chan browserTranslationAttempt, 8)
	controlled := func(ctx context.Context, calls chan<- browserTranslationAttempt, value string) browserTranslationReply {
		attempt := browserTranslationAttempt{ctx: ctx, value: value, reply: make(chan browserTranslationReply, 1)}
		calls <- attempt
		// Hold the dependency even if canceled so tests can deliver a stale result.
		select {
		case result := <-attempt.reply:
			return result
		case <-time.After(3 * time.Second):
			return browserTranslationReply{err: errors.New("test dependency timed out")}
		}
	}
	r := newBrowserTranslationReader(t, StartupOptions{
		BrowserTranslationURL: func(ctx context.Context, text string) (string, error) {
			result := controlled(ctx, detections, text)
			return result.address, result.err
		},
		OpenBrowser: func(ctx context.Context, address string) error {
			return controlled(ctx, openers, address).err
		},
		Translate: func(context.Context, string) (translation.Result, error) {
			return translation.Result{Text: "Result", Source: "en", Target: "ru"}, nil
		},
	}, "abc")
	return r, detections, openers
}

func nextBrowserTranslationAttempt(t *testing.T, calls <-chan browserTranslationAttempt, want string) browserTranslationAttempt {
	t.Helper()
	select {
	case attempt := <-calls:
		if attempt.value != want {
			t.Fatalf("browser translation dependency got %q, want %q", attempt.value, want)
		}
		return attempt
	case <-time.After(2 * time.Second):
		t.Fatalf("browser translation dependency did not receive %q", want)
		return browserTranslationAttempt{}
	}
}

func checkNoBrowserTranslationAttempt(t *testing.T, calls <-chan browserTranslationAttempt) {
	t.Helper()
	select {
	case attempt := <-calls:
		t.Fatalf("unexpected browser translation attempt for %q", attempt.value)
	default:
	}
}

func checkBrowserTranslationCanceled(t *testing.T, attempt browserTranslationAttempt) {
	t.Helper()
	select {
	case <-attempt.ctx.Done():
	case <-time.After(2 * time.Second):
		t.Fatalf("browser translation for %q was not canceled", attempt.value)
	}
}

func newBrowserTranslationReader(t *testing.T, options StartupOptions, paragraphs ...string) *AppPresenter {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	var book strings.Builder
	book.WriteString("<FictionBook><body><section>")
	for _, paragraph := range paragraphs {
		book.WriteString("<p>" + html.EscapeString(paragraph) + "</p>")
	}
	book.WriteString("</section></body></FictionBook>")
	options.Path = filepath.Join(dir, "browser-translation.fb2")
	if err := os.WriteFile(options.Path, []byte(book.String()), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := NewAppPresenter(options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Close)
	return r
}

type browserTranslationTransport func(*http.Request) (*http.Response, error)

func (transport browserTranslationTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return transport(req)
}

func checkBrowserTranslationURL(t *testing.T, address, text, source, target string) {
	t.Helper()
	parsed, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	query := parsed.Query()
	if parsed.Scheme != "https" || parsed.Host != "translate.google.com" || parsed.Path != "/" ||
		query.Get("sl") != source || query.Get("tl") != target || query.Get("text") != text || query.Get("op") != "translate" {
		t.Fatalf("browser opened %q, want a Google Translate URL with source %q, target %q and text %q", address, source, target, text)
	}
}
