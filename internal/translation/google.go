package translation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

const (
	googleEndpoint    = "https://translate.google.com/translate_a/single"
	maxGoogleResponse = 1 << 20
)

type googleClient struct{ http *http.Client }

func newGoogleClient(client *http.Client) googleClient {
	if client == nil {
		return googleClient{}
	}
	requestClient := *client
	// A 307 or 308 redirect can resend the passage to a different host.
	requestClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return googleClient{http: &requestClient}
}

type googleResponse struct {
	Source    string `json:"src"`
	Sentences []struct {
		Text *string `json:"trans"`
	} `json:"sentences"`
}

func (g googleClient) detect(ctx context.Context, text string) (string, error) {
	response, err := g.request(ctx, text, "auto", "en", "ld")
	if err != nil {
		return "", err
	}
	if languageCode(response.Source) == "" {
		return "", errors.New("Google Translate did not identify a source language")
	}
	return response.Source, nil
}

func (g googleClient) translate(ctx context.Context, text, source, target string) (string, error) {
	response, err := g.request(ctx, text, source, target, "t")
	if err != nil {
		return "", err
	}
	var result strings.Builder
	for _, sentence := range response.Sentences {
		if sentence.Text == nil {
			return "", errors.New("Google Translate returned missing translated text")
		}
		result.WriteString(*sentence.Text)
	}
	if strings.TrimSpace(result.String()) == "" {
		return "", errors.New("Google Translate returned no translated text")
	}
	return result.String(), nil
}

func (g googleClient) request(ctx context.Context, text, source, target, action string) (googleResponse, error) {
	query := url.Values{"client": {"gtx"}, "dj": {"1"}, "sl": {source}, "tl": {target}, "dt": {action}}
	endpoint := googleEndpoint + "?" + query.Encode()
	request := curlGoogleRequest
	if g.http != nil {
		request = g.requestHTTP
	}
	status, data, err := request(ctx, endpoint, text)
	if err != nil {
		return googleResponse{}, fmt.Errorf("Google Translate request failed: %w", err)
	}
	if status != http.StatusOK {
		return googleResponse{}, fmt.Errorf("Google Translate returned HTTP %d", status)
	}
	var result googleResponse
	if len(data) > maxGoogleResponse || json.Unmarshal(data, &result) != nil {
		return googleResponse{}, errors.New("Invalid Google Translate response")
	}
	return result, nil
}

func (g googleClient) requestHTTP(ctx context.Context, endpoint, text string) (int, []byte, error) {
	body := url.Values{"q": {text}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(body.Encode()))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response, err := g.http.Do(req)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return 0, nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return response.StatusCode, nil, nil
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxGoogleResponse+1))
	return response.StatusCode, data, err
}
