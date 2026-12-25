package llm_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/a-jay98/ledgerlens/internal/apperr"
)

func TestCallLogKeepsTextOfFailedCallsWithoutTheKey(t *testing.T) {
	e := newEnv(t)
	const key = "gsk_super-secret-key-1234"
	bad := newFake(t, func(int, map[string]any) (int, string) {
		return 400, `{"error":{"message":"bad request for key ` + key + `"}}`
	})
	e.set(t, "llm.groq_api_key", key)
	s := e.svc(map[string]string{"groq": bad.URL})
	if _, err := s.Test(adminCtx(t)); err != nil {
		t.Fatal(err)
	}
	calls, capturing, err := s.RecentCalls(adminCtx(t))
	// A 400 to the strict-schema request is retried once in JSON mode: two calls.
	if err != nil || !capturing || len(calls) != 2 {
		t.Fatalf("calls=%v capturing=%v err=%v", calls, capturing, err)
	}
	c, err := s.Call(adminCtx(t), calls[1].ID)
	if err != nil {
		t.Fatal(err)
	}
	if c.Status != 400 || !strings.HasPrefix(c.Error, "http_400") || c.Provider != "groq" || c.Purpose != "test" {
		t.Fatalf("call = %+v", c)
	}
	if !strings.Contains(c.Request, "BLUE DOOR COFFEE ROASTERS") || !strings.Contains(c.Response, "bad request") {
		t.Fatalf("text missing: %q / %q", c.Request, c.Response)
	}
	for _, text := range []string{c.Request, c.Response, c.URL, c.Failure} {
		if strings.Contains(text, key) {
			t.Fatalf("key leaked in %q", text)
		}
	}
	if !strings.Contains(c.Response, "[redacted]") {
		t.Fatalf("response = %q", c.Response)
	}
}

func TestCallLogIsBoundedAndSwitchedOff(t *testing.T) {
	e := newEnv(t)
	ok := newFake(t, answerAll("Food > Coffee"))
	e.set(t, "llm.gemini_api_key", "g")
	e.set(t, "llm.capture_max_calls", 2)
	e.set(t, "llm.capture_max_body_kb", 1)
	s := e.svc(map[string]string{"gemini": ok.URL})
	for range 3 {
		if _, err := s.Test(adminCtx(t)); err != nil {
			t.Fatal(err)
		}
	}
	calls, _, _ := s.RecentCalls(adminCtx(t))
	if len(calls) != 2 || calls[0].ID != 3 || calls[1].ID != 2 {
		t.Fatalf("kept = %+v", calls)
	}
	if _, err := s.Call(adminCtx(t), 1); err == nil {
		t.Fatal("dropped call still readable")
	} else if ae := new(apperr.Error); !errors.As(err, &ae) || ae.Status != 404 {
		t.Fatalf("err = %v", err)
	}

	e.set(t, "llm.capture_calls", false)
	if _, err := s.Test(adminCtx(t)); err != nil {
		t.Fatal(err)
	}
	calls, capturing, _ := s.RecentCalls(adminCtx(t))
	if capturing || len(calls) != 2 || calls[0].ID != 3 {
		t.Fatalf("after off: capturing=%v calls=%+v", capturing, calls)
	}
}

func TestCallLogNeedsAnAdmin(t *testing.T) {
	e := newEnv(t)
	s := e.svc(nil)
	if _, _, err := s.RecentCalls(t.Context()); err == nil {
		t.Fatal("listed without admin")
	}
	if _, err := s.Call(t.Context(), 1); err == nil {
		t.Fatal("read without admin")
	}
}

func TestCallLogClipsBeforeKeepingAndScrubsAcrossTheCut(t *testing.T) {
	e := newEnv(t)
	const key = "gsk_super-secret-key-1234"
	big := newFake(t, func(int, map[string]any) (int, string) {
		return 400, strings.Repeat("x", 1020) + key + strings.Repeat("y", 5000)
	})
	e.set(t, "llm.groq_api_key", key)
	e.set(t, "llm.capture_max_body_kb", 1)
	s := e.svc(map[string]string{"groq": strings.Replace(big.URL, "http://", "http://user:pw@", 1)})
	if _, err := s.Test(adminCtx(t)); err != nil {
		t.Fatal(err)
	}
	calls, _, _ := s.RecentCalls(adminCtx(t))
	c, err := s.Call(adminCtx(t), calls[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Response) > 1024 || !c.ResponseCut || strings.Contains(c.Response, "gsk_") || strings.Contains(c.URL, "pw@") {
		t.Fatalf("resp len=%d cut=%v url=%q", len(c.Response), c.ResponseCut, c.URL)
	}
}
