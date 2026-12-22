// Copyright 2026 Daniil Antoshin
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package config

import (
	"os"
	"strings"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/auth"
)

// Starter IDs are suggestions, not evidence of access. Never send ChatGPT
// OAuth tokens to /models or use API credits as a subscription fallback.
const openAIModels = "gpt-6.3-astra gpt-6.2-sol gpt-6.1-terra gpt-6-luna gpt-6.2-astra gpt-6.1-sol gpt-6-astra gpt-6-sol gpt-5.6-sol gpt-5.6-terra gpt-5.6-luna gpt-5.5 gpt-5.4 gpt-5.4-mini gpt-5.3-codex"

func compatible(base, key, ids string) Provider {
	return Provider{BaseURL: base, KeyEnv: key, Discovery: true, Starters: strings.Fields(ids)}
}

// Connection presets only. The agent loop does not depend on vendor names.
var builtins = map[string]Provider{
	"openai":           {Auth: "chatgpt"},
	"openai-codex":     {Auth: "codex"},
	"openai-api":       {API: responsesAPI, BaseURL: auth.OpenAI, KeyEnv: "OPENAI_API_KEY", Discovery: true, Starters: strings.Fields(openAIModels)},
	"anthropic":        compatible("https://api.anthropic.com/v1", "ANTHROPIC_API_KEY", "claude-sonnet-5-5 claude-opus-5-5 claude-haiku-5-5 claude-sonnet-4-6"),
	"anthropic-native": {API: anthropicAPI, BaseURL: "https://api.anthropic.com/v1", KeyEnv: "ANTHROPIC_API_KEY", Discovery: true, Starters: strings.Fields("claude-sonnet-5-5 claude-opus-5-5 claude-haiku-5-5 claude-sonnet-4-6")},
	"gemini":           compatible("https://generativelanguage.googleapis.com/v1beta/openai", "GEMINI_API_KEY", "gemini-flash-latest gemini-pro-latest gemini-4-argon gemini-4-neon"),
	"openrouter":       compatible("https://openrouter.ai/api/v1", "OPENROUTER_API_KEY", "anthropic/claude-sonnet-5.5 deepseek/deepseek-v4.1-flash google/gemini-3.5-flash"),
	"deepseek":         compatible("https://api.deepseek.com", "DEEPSEEK_API_KEY", "deepseek-flash deepseek-v4-pro"),
	"xai":              compatible("https://api.x.ai/v1", "XAI_API_KEY", "grok-4.7 grok-4.6"),
	"mistral":          compatible("https://api.mistral.ai/v1", "MISTRAL_API_KEY", "mistral-large-latest codestral-latest"),
	"groq":             compatible("https://api.groq.com/openai/v1", "GROQ_API_KEY", "openai/gpt-oss-120b openai/gpt-oss-20b"),
	"cerebras":         compatible("https://api.cerebras.ai/v1", "CEREBRAS_API_KEY", "gpt-oss-120b qwen-3.8-27b"),
	"together":         compatible("https://api.together.ai/v1", "TOGETHER_API_KEY", "deepseek-ai/DeepSeek-V4.1-Flash moonshotai/Kimi-K3"),
	"fireworks":        compatible("https://api.fireworks.ai/inference/v1", "FIREWORKS_API_KEY", "accounts/fireworks/models/deepseek-v4p1-flash"),
	"moonshot":         compatible("https://api.moonshot.ai/v1", "MOONSHOT_API_KEY", "kimi-k3.1-pro kimi-k2.7-code"),
	"zai":              compatible("https://api.z.ai/api/paas/v4", "ZAI_API_KEY", "glm-5.3 glm-5.3-flash"),
	"minimax":          compatible("https://api.minimax.io/v1", "MINIMAX_API_KEY", "MiniMax-M4 MiniMax-M3.1-Flash"),
	"nvidia":           compatible("https://integrate.api.nvidia.com/v1", "NVIDIA_API_KEY", "moonshotai/kimi-k3.1-pro z-ai/glm-5.3-flash"),
	"huggingface":      compatible("https://router.huggingface.co/v1", "HF_TOKEN", "Qwen/Qwen4-35B-A3B zai-org/GLM-5.3"),
	"vercel":           compatible("https://ai-gateway.vercel.sh/v1", "AI_GATEWAY_API_KEY", "anthropic/claude-sonnet-4.6"),
	"ollama":           {BaseURL: "http://127.0.0.1:11434/v1", Auth: "none", Discovery: true},
	"lmstudio":         {BaseURL: "http://127.0.0.1:1234/v1", Auth: "none", Discovery: true},
	"llamacpp":         {BaseURL: "http://127.0.0.1:8080/v1", Auth: "none", Discovery: true},
	"vllm":             {BaseURL: "http://127.0.0.1:8000/v1", Auth: "none", Discovery: true},
}

func (p Provider) Status(name string) string {
	if p.Auth == "none" {
		return "local"
	}

	if os.Getenv(p.KeyEnv) != "" {
		return "env"
	}

	if p.Profile(name).Saved() {
		return "saved"
	}

	return ""
}

// Reference windows for exact model IDs, never enforced as request limits.
// Pi 1.10.0 catalog, except ChatGPT's extended max_context_window from
// the Codex CLI 0.179 catalog. Nothing is read from other agents at runtime.
func ReferenceWindow(m agent.Model) (int, string) {
	if m.ChatGPT {
		switch m.ID {
		case "gpt-6.3-astra", "gpt-6.2-astra", "gpt-6.2-sol", "gpt-6.1-sol", "gpt-6.1-terra", "gpt-6-astra", "gpt-6-sol", "gpt-6-luna", "gpt-5.6-sol", "gpt-5.6-terra", "gpt-5.6-luna":
			return 872000, "Codex maximum, estimated"
		}
	}

	switch m.ID {
	case "gpt-5.3-codex", "gpt-5.4-mini":
		return 400000, "Pi preset"
	case "gpt-5.4", "gpt-5.5", "gpt-5.6-luna", "gpt-5.6-sol", "gpt-5.6-terra", "gpt-6-astra", "gpt-6-sol", "gpt-6-luna", "gpt-6.1-sol", "gpt-6.1-terra", "gpt-6.2-astra", "gpt-6.2-sol", "gpt-6.3-astra":
		return 272000, "Pi preset"
	case "claude-sonnet-5-5", "claude-opus-5-5", "claude-haiku-5-5", "claude-sonnet-4-6", "anthropic/claude-sonnet-5.5", "deepseek-flash", "deepseek-v4-pro", "glm-5.3", "glm-5.3-flash", "MiniMax-M4", "MiniMax-M3.1-Flash", "z-ai/glm-5.3-flash", "zai-org/GLM-5.3":
		return 1000000, "Pi preset"
	case "gemini-flash-latest", "gemini-pro-latest", "gemini-4-argon", "gemini-4-neon", "deepseek/deepseek-v4.1-flash", "google/gemini-3.5-flash", "mistral-large-latest", "deepseek-ai/DeepSeek-V4.1-Flash", "moonshotai/Kimi-K3", "accounts/fireworks/models/deepseek-v4p1-flash", "moonshotai/kimi-k3.1-pro", "Qwen/Qwen4-35B-A3B":
		return 1048576, "Pi preset"
	case "grok-4.7", "grok-4.6":
		return 500000, "Pi preset"
	case "codestral-latest":
		return 256000, "Pi preset"
	case "openai/gpt-oss-120b", "openai/gpt-oss-20b", "gpt-oss-120b", "qwen-3.8-27b":
		return 131072, "Pi preset"
	}

	return 0, ""
}

func (p Provider) LoginLabel(name string) string {
	prefix := ""
	if status := p.Status(name); status != "" {
		prefix = "● " + status + " · "
	}

	if p.subscription() {
		return prefix + p.DisplayName(name) + " · Sign in with ChatGPT"
	}

	if p.DisplayName(name) == "OpenAI" {
		return prefix + "OpenAI · API key"
	}

	return prefix + "API key · " + p.BaseURL
}

// DisplayName groups the official OpenAI profiles without changing model references.
func (p Provider) DisplayName(name string) string {
	switch {
	case p.Auth == "codex":
		return "OpenAI Codex"
	case p.Auth == "chatgpt", name == "openai-api" && p.BaseURL == auth.OpenAI:
		return "OpenAI"
	default:
		return name
	}
}
