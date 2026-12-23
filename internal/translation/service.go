// Package translation selects a target language and requests a translation.
package translation

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"golang.org/x/text/language"
)

var (
	ErrLayoutsUnavailable = errors.New("Unable to read configured keyboard layouts from KDE Plasma")
	ErrNoTarget           = errors.New("No different supported language in the configured keyboard layouts")
)

// Result contains translated text and its source and target language codes.
type Result struct {
	Text, Source, Target string
}

// LayoutLanguages returns the configured desktop layout languages in order.
type LayoutLanguages func(context.Context) ([]string, error)

// Service translates selections using a target chosen from the desktop layouts.
type Service struct {
	layouts LayoutLanguages
	google  googleClient
}

// NewService creates a service for the specified layout source and HTTP client.
// A nil client uses the installed curl command.
func NewService(layouts LayoutLanguages, client *http.Client) *Service {
	return &Service{layouts: layouts, google: newGoogleClient(client)}
}

// BrowserURL builds a Google Translate URL for the passage and its chosen languages.
func (s *Service) BrowserURL(ctx context.Context, text string) (string, error) {
	const website = "https://translate.google.com/"
	const maxQueryURL = 16 * 1024

	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	source, target, err := s.languages(ctx, text)
	if err != nil {
		return "", err
	}
	query := url.Values{"sl": {source}, "tl": {target}, "text": {text}, "op": {"translate"}}
	address := website + "?" + query.Encode()
	if len(address) < maxQueryURL {
		return address, nil
	}

	// Fragments stay in the browser, keeping the initial request below Google's limit.
	// Google's language/text fragment decodes the text twice.
	escaped := strings.ReplaceAll(url.QueryEscape(text), "+", "%20")
	return website + "#" + url.PathEscape(source) + "/" + target + "/" + url.QueryEscape(escaped), nil
}

func (s *Service) Translate(ctx context.Context, text string) (Result, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	source, target, err := s.languages(ctx, text)
	if err != nil {
		return Result{}, err
	}
	translated, err := s.google.translate(ctx, text, source, target)
	if err != nil {
		return Result{}, err
	}
	return Result{Text: translated, Source: source, Target: target}, nil
}

func (s *Service) languages(ctx context.Context, text string) (string, string, error) {
	layouts, err := s.layouts(ctx)
	if err != nil {
		return "", "", ErrLayoutsUnavailable
	}
	var candidates []string
	for _, layout := range layouts {
		if code := languageCode(layout); slices.Contains(googleLanguageCodes, code) {
			candidates = append(candidates, code)
		}
	}
	if len(candidates) == 0 {
		return "", "", ErrNoTarget
	}

	source, err := s.google.detect(ctx, text)
	if err != nil {
		return "", "", err
	}
	detected := languageCode(source)
	for _, target := range candidates {
		if target != detected {
			return source, target, nil
		}
	}
	return "", "", ErrNoTarget
}

func languageCode(code string) string {
	tag, err := language.Parse(code)
	if err != nil {
		return ""
	}
	base, _, _ := tag.Raw()
	code = base.String()
	switch code {
	case "und", "mul", "zxx":
		return ""
	case "nb":
		return "no"
	case "fil":
		return "tl"
	case "jv":
		return "jw"
	}
	return code
}

// The known Google neural translation languages, with provider aliases
// normalized. https://cloud.google.com/translate/docs/languages
var googleLanguageCodes = strings.Fields(`
	ab ace ach af ak alz am ar as awa ay az ba ban bbc be bem bew bg bho bik
	bm bn br bs btx bts bua ca ceb cgg chm ckb cnh co crh crs cs cv cy da de
	din doi dov dv dz ee el en eo es et eu fa ff fi fj fr fy ga gaa gd gl gn
	gom gu ha haw he hi hil hmn hr hrx ht hu hy id ig ilo is it ja jw ka kk
	km kn ko kri ktu ku ky la lb lg li lij lmo ln lo lt ltg luo lus lv mai
	mak mg mi min mk ml mn mni mr ms mt my ne new nl no nr nso nus ny oc om
	or pa pag pam pap pl ps pt qu ro rom ru rw sa scn sd sg shn si sk sl
	sm sn so sq sr ss st su sv sw szl ta te tet tg th ti tk tl tn tr ts tt
	ug uk ur uz vi xh yi yo yua yue zh zu
`)
