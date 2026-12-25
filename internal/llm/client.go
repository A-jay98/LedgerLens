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

// callError carries a short code and, for an HTTP failure, the provider's own
// error message after a clean-up (see providerMessage).
type callError struct{ code, detail string }

func (e *callError) Error() string {
	if e.detail == "" {
		return e.code
	}
	return e.code + ": " + e.detail
}

const maxDetailRunes = 240

// providerMessage extracts error.message from an OpenAI-style error body,
// flattens whitespace, removes the API key if the provider echoed it and cuts
// the result short. Anything that is not such a body gives "".
func providerMessage(body []byte, key string) string {
	var e struct {
		Error struct {
			Message string `json:"message"`
			Type    string `json:"type"`
			Code    any    `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &e) != nil || e.Error.Message == "" {
		return ""
	}
	msg := strings.Join(strings.Fields(e.Error.Message), " ")
	if c, ok := e.Error.Code.(string); ok && c != "" {
		msg = c + ": " + msg
	}
	if key != "" {
		msg = strings.ReplaceAll(msg, key, "[redacted]")
	}
	if r := []rune(msg); len(r) > maxDetailRunes {
		msg = string(r[:maxDetailRunes]) + "…"
	}
	return msg
}

const maxResponseBytes = 1 << 20

// exchange is what went over the wire, kept for the call log. The request
// body is the caller's; the API key is only ever in a header and is not here.
type exchange struct {
	URL      string
	Status   int    // 0 when no response arrived
	Response []byte // raw body, whatever the status
	Failure  string // transport error text when there was no response
}

// chat posts body to the provider and returns the first choice's text. Any
// failure is a callError so the caller falls through to the next provider.
func chat(ctx context.Context, hc *http.Client, p Provider, body []byte) (string, usage, exchange, error) {
	url := strings.TrimRight(p.BaseURL, "/") + "/chat/completions"
	ex := exchange{URL: url}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return "", usage{}, ex, &callError{code: "bad_request"}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if p.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+p.APIKey)
	}
	resp, err := hc.Do(req)
	if err != nil {
		ex.Failure = err.Error()
		var ne net.Error
		if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()) {
			return "", usage{}, ex, &callError{code: "timeout"}
		}
		return "", usage{}, ex, &callError{code: "network"}
	}
	defer func() { _ = resp.Body.Close() }()
	ex.Status = resp.StatusCode
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	ex.Response = data
	if err != nil {
		ex.Failure = err.Error()
		return "", usage{}, ex, &callError{code: "network"}
	}
	if resp.StatusCode != http.StatusOK {
		return "", usage{}, ex, &callError{"http_" + strconv.Itoa(resp.StatusCode), providerMessage(data, p.APIKey)}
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
		return "", usage{}, ex, &callError{code: "invalid_output"}
	}
	return out.Choices[0].Message.Content, usage{In: out.Usage.Prompt, Out: out.Usage.Completion}, ex, nil
}

// defaultHTTPClient never follows redirects: a 307 would re-send the body
// to wherever it points.
func defaultHTTPClient() *http.Client {
	return &http.Client{
		Timeout:       60 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}
