package translation_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"ader/internal/translation"
)

func TestServiceChoosesTargetAfterDetection(t *testing.T) {
	tests := []struct {
		name, text, detected, target string
		layouts                      []string
	}{
		{"English to Russian", "  Good morning + 50%.\n\nSee you soon!\n", "en", "ru", []string{"ru", "en"}},
		{"Russian to English", "Доброе утро!\nДо завтра.", "ru", "en", []string{"ru", "en"}},
		{"ordered candidates", "Good morning.", "en", "fr", []string{"en", "fr", "ru"}},
		{"source absent", "おはようございます。", "ja", "ru", []string{"ru", "en"}},
		{"regional and ISO equivalence", "Good morning.", "en-GB", "ru", []string{"en-US", "eng", "ru"}},
		{"deprecated code equivalence", "שלום", "iw", "en", []string{"he", "en"}},
		{"unsupported language skipped", "Good morning.", "en", "ru", []string{"zza", "ru"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			client := googleFixture(t, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				checkGoogleRequest(t, req, tc.text)
				switch calls.Add(1) {
				case 1:
					if q := req.URL.Query(); q.Get("dt") != "ld" || q.Get("sl") != "auto" {
						t.Errorf("detection query = %s", req.URL.RawQuery)
					}
					_ = json.NewEncoder(w).Encode(map[string]string{"src": tc.detected})
				case 2:
					if q := req.URL.Query(); q.Get("dt") != "t" || q.Get("sl") != tc.detected || q.Get("tl") != tc.target {
						t.Errorf("translation query = %s, want source %q and target %q", req.URL.RawQuery, tc.detected, tc.target)
					}
					fmt.Fprint(w, `{"sentences":[{"trans":"First line.\n\n"},{"trans":"Second line.\n"}],"src":"en"}`)
				default:
					t.Errorf("unexpected extra request to %s", req.URL.Path)
				}
			}))
			service := translation.NewService(func(context.Context) ([]string, error) { return tc.layouts, nil }, client)
			got, err := service.Translate(context.Background(), tc.text)
			want := translation.Result{Text: "First line.\n\nSecond line.\n", Source: tc.detected, Target: tc.target}
			if err != nil || got != want || calls.Load() != 2 {
				t.Fatalf("Translate = %+v, %v, %d requests, want %+v and two requests", got, err, calls.Load(), want)
			}
		})
	}
}

func TestServiceReportsUnavailableLayoutsAndNoTarget(t *testing.T) {
	tests := []struct {
		name     string
		layouts  []string
		inputErr error
		wantErr  error
		calls    int32
	}{
		{"unavailable layouts", nil, errors.New("session bus unavailable"), translation.ErrLayoutsUnavailable, 0},
		{"no supported layouts", []string{"zza"}, nil, translation.ErrNoTarget, 0},
		{"same language only", []string{"en", "en-US", "eng"}, nil, translation.ErrNoTarget, 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			client := googleFixture(t, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				calls.Add(1)
				if req.URL.Query().Get("dt") != "ld" {
					t.Errorf("request for translation without an eligible target")
				}
				fmt.Fprint(w, `{"src":"en"}`)
			}))
			service := translation.NewService(func(context.Context) ([]string, error) { return tc.layouts, tc.inputErr }, client)
			_, err := service.Translate(context.Background(), "Good morning.")
			if !errors.Is(err, tc.wantErr) || calls.Load() != tc.calls {
				t.Fatalf("Translate error = %v, %d requests, want %v and %d requests", err, calls.Load(), tc.wantErr, tc.calls)
			}
		})
	}
}

func TestServiceRejectsGoogleResponseFailures(t *testing.T) {
	tests := []struct {
		name       string
		status     int
		phase      string
		response   string
		wantDetail string
	}{
		{"rate limit", 429, "t", "", "429"},
		{"service failure", 503, "ld", "", "503"},
		{"redirect", 307, "ld", "", "307"},
		{"malformed JSON", 200, "ld", "{", "response"},
		{"invalid detection", 200, "ld", `{"src":"und"}`, "source language"},
		{"missing translated text", 200, "t", `{"sentences":[{"orig":"Good morning."}]}`, "translated text"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			client := googleFixture(t, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				calls.Add(1)
				if req.URL.Query().Get("dt") != tc.phase {
					fmt.Fprint(w, `{"src":"en"}`)
					return
				}
				w.Header().Set("Location", "https://example.net/redirect")
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.response)
			}))
			service := translation.NewService(func(context.Context) ([]string, error) { return []string{"ru"}, nil }, client)
			_, err := service.Translate(context.Background(), "Good morning.")
			if err == nil || !strings.Contains(err.Error(), tc.wantDetail) {
				t.Fatalf("Translate error = %v, want %q", err, tc.wantDetail)
			}
			wantCalls := int32(1)
			if tc.phase == "t" {
				wantCalls++
			}
			if got := calls.Load(); got != wantCalls {
				t.Fatalf("sent %d requests, want %d", got, wantCalls)
			}
		})
	}
}

func checkGoogleRequest(t *testing.T, req *http.Request, text string) {
	t.Helper()
	q := req.URL.Query()
	if req.Method != http.MethodPost || req.URL.Path != "/translate_a/single" ||
		q.Get("client") != "gtx" || q.Get("dj") != "1" || q.Has("q") {
		t.Errorf("unexpected Google request: %s %s", req.Method, req.URL)
	}
	if err := req.ParseForm(); err != nil {
		t.Errorf("parse Google request body: %v", err)
	} else if values := req.PostForm["q"]; len(values) != 1 || values[0] != text {
		t.Errorf("Google request body = %q, want %q", values, text)
	}
}

type fixtureTransport func(*http.Request) (*http.Response, error)

func (f fixtureTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func googleFixture(t *testing.T, handler http.Handler) *http.Client {
	t.Helper()
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	endpoint, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	client := server.Client()
	transport := client.Transport
	client.Transport = fixtureTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Scheme != "https" || req.URL.Host != "translate.google.com" {
			t.Errorf("Google request sent to an unexpected host: %s", req.URL)
			return nil, errors.New("unexpected host")
		}
		local := req.Clone(req.Context())
		local.URL.Host = endpoint.Host
		return transport.RoundTrip(local)
	})
	return client
}
