package gemini

import "encoding/json"

// Selectors are best-effort defaults for gemini.google.com. Gemini's markup
// changes often; every group is overridable via --selector-*. Tune them by
// running `gemini ask "hi" --headed --debug` and reading data/debug/*.html.
type Selectors struct {
	Input     []string
	Send      []string
	Stop      []string
	Assistant []string
	User      []string
	Image     []string
	Model     []string
}

func DefaultSelectors() Selectors {
	return Selectors{
		Input: []string{
			"div.ql-editor",
			"div.ql-editor[contenteditable='true']",
			"div[role='textbox'][aria-label*='prompt' i]",
			"div[contenteditable='true'][role='textbox']",
			"div[data-sel][contenteditable='true']",
			"div.gm-cmc-content-editable",
			"div[contenteditable='true']",
			"textarea",
		},
		Send: []string{
			"button[aria-label*='send' i]",
			"button[aria-label='Send prompt']",
			"button[data-sel='send-button' i]",
			"button.gm-cmc-message-input-send-button",
			"button[type='submit']",
		},
		Stop: []string{
			"button[aria-label*='stop generat' i]",
			"button[aria-label*='stop' i]",
			"[class*='stop-animat' i]",
			"button[data-sel='stop-button' i]",
			"button.gm-cmc-message-input-stop-button",
		},
		Assistant: []string{
			"model-response .model-response-text",
			"div.model-response-text",
			"model-response",
			"div.assistant-messages-primary-container",
			"div.visible-primary-message",
			"div[data-sel='model-response-text' i]",
			"div[data-part*='response' i]",
			"div.gm-model-response-text",
			".markdown",
		},
		User: []string{
			"user-query",
			"div.user-query-container",
			"div.query-bubble-anchor",
			"div.query-text",
			"div[data-sel='user-content' i]",
			"div[data-part*='user' i]",
			"div.gm-user-message",
		},
		Image: []string{
			"model-response img[src]",
			"div.model-response-text img[src]",
			"div[data-sel] img[src]",
			"div[data-part*='response' i] img[src]",
			"div[class*='generated-image' i] img[src]",
			"img[src^='data:image/']",
			"img[src^='blob:']",
			"img[src^='http']",
		},
		Model: []string{
			"button[aria-label*='mode picker' i]",
			"button.input-area-switch",
			"button[aria-label*='model' i]",
			"button[icon='model_name']",
			"button[data-sel*='model' i]",
			"button[class*='model' i]",
		},
	}
}

func (s *Selectors) Override(name, value string) bool {
	parts := splitList(value)
	if len(parts) == 0 {
		return false
	}
	switch name {
	case "input":
		s.Input = parts
	case "send":
		s.Send = parts
	case "stop":
		s.Stop = parts
	case "assistant":
		s.Assistant = parts
	case "user":
		s.User = parts
	case "image":
		s.Image = parts
	case "model":
		s.Model = parts
	default:
		return false
	}
	return true
}

func splitList(value string) []string {
	var out []string
	for _, part := range splitComma(value) {
		if p := trimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func jsArray(items []string) string {
	raw, _ := json.Marshal(items)
	return string(raw)
}

func trimSpace(s string) string {
	start, end := 0, len(s)
	for start < end && isSpace(s[start]) {
		start++
	}
	for end > start && isSpace(s[end-1]) {
		end--
	}
	return s[start:end]
}

func splitComma(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == ',' {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}

func isSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r'
}
