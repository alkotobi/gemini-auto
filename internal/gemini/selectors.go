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
			"div[contenteditable='true'][role='textbox']",
			"div[role='textbox'][contenteditable='true']",
			"div[data-sel][contenteditable='true']",
			"div.gm-cmc-content-editable",
			"div[contenteditable='true']",
			"textarea",
		},
		Send: []string{
			"button[aria-label='Send prompt']",
			"button[aria-label*='Send']",
			"button[data-sel='send-button']",
			"button.gm-cmc-message-input-send-button",
			"button[type='submit']",
		},
		Stop: []string{
			"button[aria-label*='Stop']",
			"button[data-sel='stop-button']",
			"button.gm-cmc-message-input-stop-button",
			"button[aria-label*='Cancel']",
		},
		Assistant: []string{
			"div[data-sel='model-content']",
			"div[data-part*='response']",
			"div.gm-model-response-text",
			"div[data-sel*='response']",
			"div[data-part='response'] .markdown",
			".markdown",
		},
		User: []string{
			"div[data-sel='user-content']",
			"div[data-part*='user']",
			"div.gm-user-message",
		},
		Image: []string{
			"div[data-sel] img[src]",
			"div[data-part*='response'] img[src]",
			"img[src^='http']",
			"img[src^='blob:']",
			"img[src^='data:image/']",
		},
		Model: []string{
			"button[aria-label*='model' i]",
			"button[data-sel*='model']",
			"button[icon='model_name']",
			"button[class*='model']",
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
