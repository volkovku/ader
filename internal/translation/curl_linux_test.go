//go:build linux

package translation_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ader/internal/translation"
)

const curlFixtureScript = `#!/bin/sh
[ "$1" = '--disable' ] || exit 90
for arg do
    case "$arg" in
        '--location'|'--location-trusted'|'-L'|'--retry'|'--user-agent'|'-A') exit 91 ;;
        'q@-') form=yes ;;
        https://translate.google.com/translate_a/single\?*) endpoint=$arg ;;
    esac
done
[ "$form" = 'yes' ] && [ -n "$endpoint" ] || exit 92
case "$endpoint" in
    *'dt=ld'*) phase=detect ;;
    *'dt=t'*) phase=translate ;;
    *) exit 93 ;;
esac
/bin/cat > "$ADER_TRANSLATION_FIXTURE_DIR/$phase"
case "$ADER_TRANSLATION_FIXTURE_MODE" in
    redirect) printf '\n307'; exit ;;
    rate-limit) printf '\n429'; exit ;;
    oversized) exec /usr/bin/head -c 1100000 /dev/zero ;;
    timeout) exit 28 ;;
    pending) exec /bin/sleep 30 ;;
esac
if [ "$phase" = 'detect' ]; then
    case "$endpoint" in *'sl=auto'*) ;; *) exit 94 ;; esac
    printf '{"src":"en"}\n200'
else
    case "$endpoint" in *'sl=en&tl=ru'*) ;; *) exit 95 ;; esac
    printf '{"sentences":[{"trans":"Первая строка.\\n"},{"trans":"Вторая строка."}]}\n200'
fi
`

func TestDefaultGoogleClientUsesCurlAndStdin(t *testing.T) {
	dir := curlFixture(t, "")
	text := "  Plus +, percent %, and Unicode 界.\n\nSecond line.\n"
	service := translation.NewService(onlyRussianLayout, nil)
	got, err := service.Translate(context.Background(), text)
	want := translation.Result{Text: "Первая строка.\nВторая строка.", Source: "en", Target: "ru"}
	if err != nil || got != want {
		t.Fatalf("Translate = %+v, %v, want %+v", got, err, want)
	}
	for _, phase := range []string{"detect", "translate"} {
		input, err := os.ReadFile(filepath.Join(dir, phase))
		if err != nil || string(input) != text {
			t.Fatalf("%s stdin = %q, %v, want %q", phase, input, err, text)
		}
	}
}

func TestDefaultGoogleClientHandlesCurlFailures(t *testing.T) {
	tests := []struct {
		mode, want string
	}{
		{"redirect", "307"},
		{"rate-limit", "429"},
		{"oversized", "response"},
		{"timeout", "deadline exceeded"},
	}
	for _, tc := range tests {
		t.Run(tc.mode, func(t *testing.T) {
			dir := curlFixture(t, tc.mode)
			service := translation.NewService(onlyRussianLayout, nil)
			_, err := service.Translate(context.Background(), "Good morning.")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Translate error = %v, want %q", err, tc.want)
			}
			if _, err := os.Stat(filepath.Join(dir, "translate")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("translation ran after the detection request failed: %v", err)
			}
		})
	}
}

func TestDefaultGoogleClientCancelsCurl(t *testing.T) {
	dir := curlFixture(t, "pending")
	service := translation.NewService(onlyRussianLayout, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	finished := make(chan error, 1)
	go func() {
		_, err := service.Translate(ctx, "Good morning.")
		finished <- err
	}()

	deadline := time.After(5 * time.Second)
	check := time.NewTicker(5 * time.Millisecond)
	defer check.Stop()
	for {
		select {
		case err := <-finished:
			t.Fatalf("curl exited before cancellation: %v", err)
		case <-check.C:
			if _, err := os.Stat(filepath.Join(dir, "detect")); err == nil {
				cancel()
				select {
				case err := <-finished:
					if !errors.Is(err, context.Canceled) {
						t.Fatalf("Translate error = %v, want context cancellation", err)
					}
				case <-deadline:
					t.Fatal("cancellation did not stop curl")
				}
				return
			}
		case <-deadline:
			t.Fatal("curl did not start")
		}
	}
}

func curlFixture(t *testing.T, mode string) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("PATH", root)
	t.Setenv("ADER_TRANSLATION_FIXTURE_DIR", root)
	t.Setenv("ADER_TRANSLATION_FIXTURE_MODE", mode)
	writeFixtureFile(t, root, "curl", curlFixtureScript, 0o700)
	return root
}

func onlyRussianLayout(context.Context) ([]string, error) { return []string{"ru"}, nil }
