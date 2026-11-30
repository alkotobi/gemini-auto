package gemini

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gemini-auto/internal/chrome"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"
)

const DefaultURL = "https://gemini.google.com/app"

type Config struct {
	Chrome       chrome.Options
	Selectors    Selectors
	BaseURL      string
	Headless     bool
	LoginTimeout time.Duration
	Timeout      time.Duration
	Poll         time.Duration
	Stable       time.Duration
	ImageWait    time.Duration
	Retry        int
	RetryDelay   time.Duration
	MinImageW    int
	MinImageH    int
	MaxImages    int
	Debug        bool
	Verbose      bool
	LogFile      string
}

func DefaultConfig() Config {
	return Config{
		Selectors:    DefaultSelectors(),
		BaseURL:      DefaultURL,
		LoginTimeout: 10 * time.Minute,
		Timeout:      3 * time.Minute,
		Poll:         500 * time.Millisecond,
		Stable:       1500 * time.Millisecond,
		ImageWait:    20 * time.Second,
		Retry:        1,
		RetryDelay:   2 * time.Second,
		MinImageW:    64,
		MinImageH:    64,
		MaxImages:    20,
	}
}

func (c *Config) Validate() error {
	parsed, err := url.Parse(c.BaseURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return fmt.Errorf("--url must be an http(s) URL")
	}
	if c.Poll <= 0 {
		return fmt.Errorf("--poll must be positive")
	}
	if c.Stable < 0 {
		return fmt.Errorf("--stable cannot be negative")
	}
	if c.ImageWait <= 0 {
		return fmt.Errorf("--image-wait must be positive")
	}
	if c.Timeout <= 0 {
		return fmt.Errorf("--timeout must be positive")
	}
	if c.LoginTimeout <= 0 {
		return fmt.Errorf("--login-timeout must be positive")
	}
	if c.MinImageW < 0 || c.MinImageH < 0 {
		return fmt.Errorf("--min-image-size cannot be negative")
	}
	if c.MaxImages < 0 {
		return fmt.Errorf("--max-images cannot be negative")
	}
	return nil
}

type Error struct {
	Kind    string `json:"kind"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return e.Message }

func newError(kind, format string, args ...any) *Error {
	return &Error{Kind: kind, Message: fmt.Sprintf(format, args...)}
}

type PageState struct {
	State  string `json:"state"`
	URL    string `json:"url"`
	Reason string `json:"reason,omitempty"`
}

type Session struct {
	Browser *rod.Browser
	Page    *rod.Page
	Config  Config
}

func (s *Session) Logf(format string, args ...any) {
	line := fmt.Sprintf("[gemini %s] "+format+"\n", append([]any{time.Now().Format("15:04:05.000")}, args...)...)
	if s.Config.Verbose {
		_, _ = fmt.Fprint(os.Stderr, line)
	}
	if s.Config.LogFile != "" {
		if file, err := os.OpenFile(s.Config.LogFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
			_, _ = file.WriteString(line)
			_ = file.Close()
		}
	}
}

func Open(cfg Config, target string) (*Session, error) {
	s, err := Attach(cfg)
	if err != nil {
		return nil, err
	}
	s.Logf("open target=%s", target)
	if target != "" {
		if err := s.Page.Navigate(target); err != nil {
			s.Logf("navigate error: %v", err)
			return nil, newError("browser", "navigate to %s: %v", target, err)
		}
		s.Logf("navigated")
	}
	if err := s.WaitReady(cfg.Timeout); err != nil {
		s.Logf("ready failed: %v", err)
		s.Debug("ready-failed")
		return nil, err
	}
	if info, err := s.Page.Info(); err == nil && info != nil {
		s.Logf("ready url=%s", info.URL)
	} else {
		s.Logf("ready (url unavailable)")
	}
	return s, nil
}

func Attach(cfg Config) (*Session, error) {
	cfg.Chrome.Normalize()
	if err := cfg.Validate(); err != nil {
		return nil, newError("usage", "%s", err)
	}
	alive := cfg.Chrome.CdpAlive(400 * time.Millisecond)
	if !alive {
		if _, err := cfg.Chrome.Spawn(cfg.Headless, cfg.BaseURL); err != nil {
			return nil, newError("browser", "start Chrome: %v", err)
		}
	}
	port, err := cfg.Chrome.CdpPort()
	if err != nil {
		return nil, newError("browser", "%v", err)
	}
	ws, err := cfg.Chrome.CdpWebSocketURL(port, 3*time.Second)
	if err != nil {
		return nil, newError("browser", "%v", err)
	}
	browser := rod.New().ControlURL(ws)
	if err := browser.Connect(); err != nil {
		return nil, newError("browser", "attach to Chrome: %v", err)
	}
	page, err := findPage(browser, cfg.BaseURL)
	if err != nil {
		return nil, newError("browser", "find Gemini tab: %v", err)
	}
	session := &Session{Browser: browser, Page: page, Config: cfg}
	if alive {
		session.Logf("attached to existing Chrome on port=%d", port)
	} else {
		session.Logf("started Chrome on port=%d headless=%v", port, cfg.Headless)
	}
	if info, err := page.Info(); err == nil && info != nil {
		session.Logf("using tab url=%s", info.URL)
	}
	return session, nil
}

func findPage(browser *rod.Browser, baseURL string) (*rod.Page, error) {
	pages, err := browser.Pages()
	if err != nil {
		return nil, err
	}
	parsed, err := url.Parse(baseURL)
	if err != nil {
		return nil, err
	}
	host := strings.ToLower(parsed.Host)
	for _, page := range pages {
		info, err := page.Info()
		if err != nil || info == nil {
			continue
		}
		if strings.Contains(strings.ToLower(info.URL), host) {
			return page, nil
		}
	}
	return browser.Page(proto.TargetCreateTarget{URL: baseURL})
}

func (s *Session) State() (PageState, error) {
	var out PageState
	err := evalValue(s.Page, s.stateJS(), &out)
	return out, err
}

func (s *Session) stateJS() string {
	js := `() => {
      const inputSels = ` + jsArray(s.Config.Selectors.Input) + `;
      const body = (document.body && document.body.innerText || "");
      const low = body.toLowerCase();
      const url = location.href;
      const visible = (el) => {
        if (!el) return false;
        const r = el.getBoundingClientRect();
        const st = getComputedStyle(el);
        return r.width > 0 && r.height > 0 && st.visibility !== "hidden" && st.display !== "none";
      };
      const pick = (list) => {
        for (const sel of list) {
          try { const el = document.querySelector(sel); if (visible(el)) return el; } catch (e) {}
        }
        return null;
      };
      const hasComposer = !!pick(inputSels);
      if (/accounts\.google\.com|consent\.google\.com|\/(signin|service|consent)/.test(url) ||
          (!hasComposer && /sign in to continue|start using gemini|create a google account|sign in|continue with google|choose a google account/i.test(low))) {
        return {state: "login", url: url, reason: "login required"};
      }
      if (/unusual traffic|unusual activity|are you a robot|captcha|recaptcha|verify you are n.?t a bot|enable javascript and cookies|\/sorry\//i.test(url + " " + low)) {
        return {state: "blocked", url: url, reason: "verification required"};
      }
      if (/usage limit|rate limit|rate.?limited|try again in a minute|too many requests|you.?ve reached the|you may have to wait/i.test(low)) {
        return {state: "limit", url: url, reason: "usage limit reached"};
      }
      if (/something went wrong|failed to load|temporarily unavailable|couldn.?t (generate|load)/i.test(low) && !hasComposer) {
        return {state: "error", url: url, reason: "Gemini UI error"};
      }
      return {state: hasComposer ? "ready" : "loading", url: url, reason: ""};
    }`
	return js
}

func (s *Session) WaitReady(timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	last := ""
	for {
		st, err := s.State()
		if err != nil {
			return newError("browser", "read page state: %v", err)
		}
		if st.State != last {
			s.Logf("page state=%s reason=%q url=%s", st.State, st.Reason, st.URL)
			last = st.State
		}
		switch st.State {
		case "ready":
			return nil
		case "login", "blocked", "limit", "error":
			return newError(st.State, "%s (url %s); run `gemini login --headed` if needed", st.Reason, st.URL)
		}
		if time.Now().After(deadline) {
			return newError("timeout", "Gemini did not become ready within %s (state=%s)", timeout, st.State)
		}
		time.Sleep(s.Config.Poll)
	}
}

func evalValue(page *rod.Page, js string, out any, args ...any) error {
	obj, err := page.Timeout(15*time.Second).Eval(js, args...)
	if err != nil {
		return err
	}
	if err := obj.Value.Unmarshal(out); err != nil {
		return err
	}
	return nil
}

func (s *Session) Debug(label string) {
	if !s.Config.Debug || s.Page == nil {
		return
	}
	dir := filepath.Join("data", "debug")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	stamp := time.Now().Format("20060102-150405")
	base := filepath.Join(dir, stamp+"-"+label)
	if html, err := s.Page.HTML(); err == nil {
		_ = os.WriteFile(base+".html", []byte(html), 0o644)
	}
	if shot, err := s.Page.Screenshot(false, nil); err == nil {
		_ = os.WriteFile(base+".png", shot, 0o644)
	}
	fmt.Fprintf(os.Stderr, "[gemini] debug: %s.html / %s.png\n", base, base)
}
