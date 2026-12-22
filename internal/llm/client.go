package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Provider is one OpenAI-compatible endpoint.
type Provider struct {
	ID      string // gemini, groq, custom
	BaseURL string
	APIKey  string
	Model   string
}

type usage struct{ In, Out int }

// callError carries a short code, never the provider's text: error bodies can
// echo the request.
type callError struct{ code string }

func (e *callError) Error() string { return e.code }

const maxResponseBytes = 1 << 20

// chat posts body to the provider and returns the first choice's text. Any
// failure is a callError so the caller falls through to the next provider.
func chat(ctx context.Context, hc *http.Client, p Provider, body []byte) (string, usage, error) {
	url := strings.TrimRight(p.BaseURL, "/") + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return "", usage{}, &callError{"bad_request"}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if p.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+p.APIKey)
	}
	resp, err := hc.Do(req)
	if err != nil {
		var ne net.Error
		if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()) {
			return "", usage{}, &callError{"timeout"}
		}
		return "", usage{}, &callError{"network"}
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return "", usage{}, &callError{"network"}
	}
	if resp.StatusCode != http.StatusOK {
		return "", usage{}, &callError{"http_" + strconv.Itoa(resp.StatusCode)}
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			Prompt     int `json:"prompt_tokens"`
			Completion int `json:"completion_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(data, &out); err != nil || len(out.Choices) == 0 {
		return "", usage{}, &callError{"invalid_output"}
	}
	return out.Choices[0].Message.Content, usage{In: out.Usage.Prompt, Out: out.Usage.Completion}, nil
}

// defaultHTTPClient never follows redirects: a 307 would re-send the body
// to wherever it points.
func defaultHTTPClient() *http.Client {
	return &http.Client{
		Timeout:       60 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}
