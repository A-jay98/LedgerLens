package llm

import (
	"net/url"

	"github.com/a-jay98/ledgerlens/internal/settings"
)

// Settings. They show up in Admin → Settings by themselves. Without a key
// nothing runs and nothing fails.
var (
	Enabled = settings.Define(settings.Def[bool]{
		Key: "llm.enabled", Default: true,
		Description: "Let a language model suggest categories for merchants it has not seen. Needs an API key below.",
	})
	GeminiAPIKey = settings.Define(settings.Def[string]{
		Key: "llm.gemini_api_key", Secret: true,
		Description: "Google AI Studio API key (free tier is enough). First provider tried.",
	})
	GroqAPIKey = settings.Define(settings.Def[string]{
		Key: "llm.groq_api_key", Secret: true,
		Description: "Groq API key. Second provider tried.",
	})
	CustomAPIKey = settings.Define(settings.Def[string]{
		Key: "llm.custom_api_key", Secret: true,
		Description: "API key for the custom provider (leave empty for Ollama and similar).",
	})
	GeminiModel = settings.Define(settings.Def[string]{
		Key: "llm.gemini_model", Default: DefaultGeminiModel,
		Description: "Gemini model id.",
	})
	GroqModel = settings.Define(settings.Def[string]{
		Key: "llm.groq_model", Default: DefaultGroqModel,
		Description: "Groq model id.",
	})
	CustomModel = settings.Define(settings.Def[string]{
		Key:         "llm.custom_model",
		Description: "Model id for the custom provider.",
	})
	CustomBaseURL = settings.Define(settings.Def[string]{
		Key:         "llm.custom_base_url",
		Description: "Base URL of any OpenAI-compatible server, e.g. http://ollama:11434/v1. Needs a model id too.",
		Validate: func(v string) error {
			if v == "" {
				return nil
			}
			u, err := url.Parse(v)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				return errBadBaseURL
			}
			return nil
		},
	})
	MaxCallsPerDay = settings.Define(settings.Def[int]{
		Key: "llm.max_calls_per_day", Default: 50, Validate: settings.Between(1, 100000),
		Description: "Most requests to language models per day (UTC), all providers together, including failed ones.",
	})
	BatchSize = settings.Define(settings.Def[int]{
		Key: "llm.batch_size", Default: 25, Validate: settings.Between(1, 200),
		Description: "Merchants per request.",
	})
	CaptureCalls = settings.Define(settings.Def[bool]{
		Key: "llm.capture_calls", Default: true,
		Description: "Keep the full text of recent language model requests and responses in memory, for debugging in Admin → LLM. Includes merchant names. Never includes API keys. Lost on restart.",
	})
	CaptureMaxCalls = settings.Define(settings.Def[int]{
		Key: "llm.capture_max_calls", Default: 50, Validate: settings.Between(1, 500),
		Description: "How many recent requests to keep the text of. Older ones are dropped.",
	})
	CaptureMaxBodyKB = settings.Define(settings.Def[int]{
		Key: "llm.capture_max_body_kb", Default: 64, Validate: settings.Between(1, 1024),
		Description: "Longest request or response text kept per call, in KB. Longer text is cut.",
	})
	RetentionLLMCallDays = settings.Define(settings.Def[int]{
		Key: "retention.llm_call_days", Default: 180, Validate: settings.Between(1, 3650),
		Description: "Days to keep the record of language model requests (never their text).",
	})
)

// Defaults checked against the providers' documentation on 2026-12-25; see
// docs/llm.md for the free-tier limits behind them. Both are small models with
// a usable free tier. Change them in settings when a provider retires one.
const (
	// DefaultGeminiModel is a stable Flash-Lite model
	// (ai.google.dev/gemini-api/docs/models).
	DefaultGeminiModel = "gemini-3.5-flash-lite"
	// DefaultGroqModel supports strict JSON-schema output on Groq
	// (console.groq.com/docs/structured-outputs) and is not scheduled for
	// retirement (console.groq.com/docs/deprecations).
	DefaultGroqModel = "openai/gpt-oss-20b"

	geminiBaseURL = "https://generativelanguage.googleapis.com/v1beta/openai/"
	groqBaseURL   = "https://api.groq.com/openai/v1"
)

// retiredModels are ids that were defaults or common choices and have been
// shut down (or are about to be) or lost their free tier. A saved setting that
// names one is replaced by the provider's default at run time.
var retiredModels = map[string]struct{}{
	"llama-3.1-8b-instant":                      {},
	"llama-3.3-70b-versatile":                   {},
	"qwen/qwen3-32b":                            {},
	"qwen/qwen3.6-27b":                          {},
	"meta-llama/llama-4-scout-17b-16e-instruct": {},
	"gemini-2.0-flash":                          {},
	"gemini-2.0-flash-lite":                     {},
	"gemini-2.5-flash-lite":                     {},
	"gemini-3.1-flash-lite-preview":             {},
}
