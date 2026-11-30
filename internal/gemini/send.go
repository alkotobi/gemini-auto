package gemini

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-rod/rod"
	rodinput "github.com/go-rod/rod/lib/input"
	"github.com/go-rod/rod/lib/proto"
)

func (s *Session) findElement(selectors []string) (*rod.Element, error) {
	for _, sel := range selectors {
		el, err := s.Page.Timeout(700 * time.Millisecond).Element(sel)
		if err != nil {
			continue
		}
		if visible, err := el.Visible(); err == nil && visible {
			return el, nil
		}
	}
	return nil, newError("notfound", "no visible element for selectors %s", strings.Join(selectors, ", "))
}

func evalBool(page *rod.Page, js string, args ...any) (bool, error) {
	obj, err := page.Timeout(10*time.Second).Eval(js, args...)
	if err != nil {
		return false, err
	}
	return obj.Value.Bool(), nil
}

func (s *Session) SelectModel(model string) error {
	model = strings.TrimSpace(model)
	if model == "" {
		return nil
	}
	button, err := s.findElement(s.Config.Selectors.Model)
	if err != nil {
		return newError("notfound", "--model %q: %v", model, err)
	}
	if err := button.Click(proto.InputMouseButtonLeft, 1); err != nil {
		return newError("browser", "open model selector: %v", err)
	}
	js := `(wantedRaw) => {
      const wanted = wantedRaw.toLowerCase();
      const all = Array.from(document.querySelectorAll("button, [role='option'], [role='menuitem'], li, div"));
      for (const el of all) {
        if (!el || el.children.length > 3) continue;
        const txt = (el.innerText || el.textContent || "").trim();
        if (!txt || !txt.toLowerCase().includes(wanted)) continue;
        const r = el.getBoundingClientRect();
        if (r.width === 0 || r.height === 0) continue;
        el.click();
        return true;
      }
      return false;
    }`
	ok, err := evalBool(s.Page, js, model)
	if err != nil {
		return newError("browser", "choose model: %v", err)
	}
	if !ok {
		return newError("notfound", "--model %q: option not found in menu", model)
	}
	return nil
}

func (s *Session) AttachFiles(paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	abs := make([]string, 0, len(paths))
	for _, p := range paths {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if !filepath.IsAbs(p) {
			if ap, err := filepath.Abs(p); err == nil {
				p = ap
			}
		}
		if st, err := os.Stat(p); err != nil || st.IsDir() {
			return newError("usage", "attach file not found: %s", p)
		}
		abs = append(abs, p)
	}
	if len(abs) == 0 {
		return nil
	}
	// Try common file inputs; Gemini often keeps them hidden.
	js := `() => {
	  const sels = ["input[type='file']", "[data-testid*='file'] input[type='file']"];
	  for (const sel of sels) {
	    for (const el of document.querySelectorAll(sel)) {
	      if (el && el.tagName === 'INPUT') return true;
	    }
	  }
	  return false;
	}`
	_ = js
	// Try to click attach/composer plus button to ensure input exists.
	attachBtns := []string{
		"button[aria-label*='Attach']", "button[aria-label*='Add photos']",
		"button[aria-label*='Upload']", "[data-testid='composer-plus-btn']",
		"button[aria-label*='Plus']", "button[aria-label*='Add files']",
	}
	for _, sel := range attachBtns {
		if el, err := s.Page.Timeout(700 * time.Millisecond).Element(sel); err == nil {
			if v, _ := el.Visible(); v {
				_ = el.Click(proto.InputMouseButtonLeft, 1)
				time.Sleep(300 * time.Millisecond)
				break
			}
		}
	}
	// Prefer file input accepting images/any.
	inputs, err := s.Page.Elements("input[type='file']")
	if err != nil || len(inputs) == 0 {
		return newError("notfound", "no file input found for attachments")
	}
	var target *rod.Element
	for _, in := range inputs {
		acc, _ := in.Attribute("accept")
		if acc != nil && (*acc == "" || strings.Contains(*acc, "image") || strings.Contains(*acc, "*")) {
			target = in
			break
		}
	}
	if target == nil {
		target = inputs[0]
	}
	if err := target.SetFiles(abs); err != nil {
		return newError("browser", "attach files: %v", err)
	}
	// wait for upload/preview to settle
	time.Sleep(1500 * time.Millisecond)
	return nil
}

func (s *Session) Send(prompt string) error {
	s.Logf("send start prompt_bytes=%d", len([]byte(prompt)))
	input, err := s.findElement(s.Config.Selectors.Input)
	if err != nil {
		s.Logf("send input not found: %v", err)
		return err
	}
	s.Logf("send input found")
	input = input.Timeout(s.Config.Timeout)
	_ = input.Focus()
	_ = input.SelectAllText()
	jsSet := `(text) => {
      this.focus();
      document.execCommand("selectAll", false);
      document.execCommand("insertText", false, text);
      this.dispatchEvent(new InputEvent("input", {bubbles: true, data: text, inputType: "insertText"}));
      this.dispatchEvent(new Event("change", {bubbles: true}));
      return true;
    }`
	if _, err := input.Eval(jsSet, prompt); err != nil {
		s.Logf("send execCommand failed: %v", err)
		if ierr := s.Page.Timeout(s.Config.Timeout).InsertText(prompt); ierr != nil {
			s.Logf("send InsertText failed: %v", ierr)
			if ierr2 := input.Input(prompt); ierr2 != nil {
				return newError("browser", "type prompt: %v; insertText: %v; input: %v", err, ierr, ierr2)
			}
		} else {
			s.Logf("send typed via InsertText")
		}
	} else {
		s.Logf("send typed via execCommand")
	}
	// Let React/composer state settle and enable send button.
	time.Sleep(600 * time.Millisecond)
	clickSendJS := `(selectors) => {
      for (const sel of selectors) {
        for (const el of document.querySelectorAll(sel)) {
          const r = el.getBoundingClientRect();
          if (r.width === 0 || r.height === 0) continue;
          if (el.disabled || el.getAttribute("aria-disabled") === "true") continue;
          el.click();
          return true;
        }
      }
      return false;
    }`
	for i := 0; i < 20; i++ {
		if ok, err := evalBool(s.Page, clickSendJS, s.Config.Selectors.Send); err == nil && ok {
			s.Logf("send button clicked attempt=%d", i+1)
			if err := s.verifyPromptPosted(prompt); err == nil {
				s.Logf("send verified by click")
				return nil
			} else {
				s.Logf("send click not verified: %v", err)
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
	s.Logf("send button unavailable; using Enter fallback")
	// Fallback: Enter key. Some composers need keydown events.
	_, _ = s.Page.Eval(`() => {
      const el = document.querySelector("div.gm-cmc-content-editable, div[contenteditable='true'][role='textbox'], div[contenteditable='true']");
      if (!el) return false;
      el.focus();
      el.dispatchEvent(new KeyboardEvent("keydown", {key:"Enter", code:"Enter", bubbles:true}));
      el.dispatchEvent(new KeyboardEvent("keyup", {key:"Enter", code:"Enter", bubbles:true}));
      return true;
    }`)
	_ = s.Page.Keyboard.Press(rodinput.Enter)
	if err := s.verifyPromptPosted(prompt); err != nil {
		s.Logf("send Enter not verified: %v", err)
		return err
	}
	s.Logf("send verified by Enter")
	return nil
}

func (s *Session) verifyPromptPosted(prompt string) error {
	needle := NormalizeText(prompt)
	if len([]rune(needle)) > 120 {
		needle = string([]rune(needle)[:120])
	}
	js := `(needle, selectors) => {
      const norm = (s) => (s || "").replace(/\s+/g, " ").trim();
      for (const sel of selectors) {
        for (const el of document.querySelectorAll(sel)) {
          if (norm(el.innerText).includes(needle)) return true;
        }
      }
      return false;
    }`
	deadline := time.Now().Add(s.Config.Timeout)
	for {
		ok, err := evalBool(s.Page, js, needle, s.Config.Selectors.User)
		if err == nil && ok {
			return nil
		}
		st, serr := s.State()
		if serr == nil && st.State == "blocked" {
			return newError("blocked", "verification required after sending (url %s)", st.URL)
		}
		if serr == nil && st.State == "limit" {
			return newError("limit", "usage limit reached after sending (url %s)", st.URL)
		}
		if time.Now().After(deadline) {
			return newError("timeout", "prompt did not appear as a sent message within %s", s.Config.Timeout)
		}
		time.Sleep(s.Config.Poll)
	}
}
