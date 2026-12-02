package gemini

import (
	"encoding/base64"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type ImageResult struct {
	Path     string `json:"path,omitempty"`
	DataURL  string `json:"data_url,omitempty"`
	Source   string `json:"source,omitempty"`
	MIMEType string `json:"mime_type,omitempty"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	Bytes    int    `json:"bytes"`
}

type Answer struct {
	Text           string        `json:"text"`
	Images         []ImageResult `json:"images"`
	ConversationID string        `json:"conversation_id,omitempty"`
	Model          string        `json:"model,omitempty"`
	DurationMS     int64         `json:"duration_ms"`
}

type imageInfo struct {
	Src      string `json:"src"`
	Alt      string `json:"alt"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	Complete bool   `json:"complete"`
}

var (
	uuidRE       = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)
	convFullRE   = regexp.MustCompile(`/app/full/([0-9a-zA-Z_-]{4,})`)
	convShareRE  = regexp.MustCompile(`/share/([0-9a-zA-Z_-]{4,})`)
	blankLinesRE = regexp.MustCompile(`\n{3,}`)
	limitRE      = regexp.MustCompile(`usage limit|rate limit|rate.?limited|try again in a minute|too many requests|you.?ve reached the|you may have to wait`)
	blockedRE    = regexp.MustCompile(`unusual traffic|unusual activity|are you a robot|captcha|recaptcha|verify you are n.?t a bot|enable javascript and cookies|/sorry/`)
	loginRE      = regexp.MustCompile(`sign in to continue|start using gemini|create a google account|sign in|continue with google|choose a google account`)
	errorRE      = regexp.MustCompile(`something went wrong|failed to load|temporarily unavailable|couldn.?t (generate|load)`)
)

func NormalizeText(raw string) string {
	return strings.Join(strings.Fields(raw), " ")
}

func CleanText(raw string) string {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	raw = strings.ReplaceAll(raw, "\r", "\n")
	skip := map[string]bool{
		"copy": true, "copy message": true, "copy image": true, "copy code": true,
		"regenerate": true, "regenerate response": true, "try again": true,
		"edit": true, "edit prompt": true,
		"share": true, "share prompt": true, "share response": true, "more options": true,
		"more": true, "more actions": true, "scroll to bottom": true, "read aloud": true, "hide": true,
		"thumbs up": true, "thumbs down": true, "good response": true, "bad response": true,
		"like this image": true, "dislike this image": true, "continue generating": true,
		"new chat":    true,
		"gemini said": true, "you said": true, "model response": true, "user query": true,
		"thinking": true, "think": true, "latest response": true,
		"generated image 1": true, "generated image 2": true,
		"generated image 3": true, "generated image 4": true,
	}
	lines := strings.Split(raw, "\n")
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimRight(line, " \t")
		if skip[strings.ToLower(strings.TrimSpace(line))] {
			continue
		}
		kept = append(kept, line)
	}
	out := blankLinesRE.ReplaceAllString(strings.Join(kept, "\n"), "\n\n")
	return strings.TrimSpace(out)
}

func ConversationIDFromURL(raw string) string {
	if id := uuidRE.FindString(raw); id != "" {
		return id
	}
	if m := convFullRE.FindStringSubmatch(raw); len(m) == 2 {
		return m[1]
	}
	if m := convShareRE.FindStringSubmatch(raw); len(m) == 2 {
		return m[1]
	}
	return ""
}

func ConversationURL(id string) string {
	id = strings.TrimSpace(id)
	// Gemini conversation links (full/share, hash-based) are unstable; only full
	// gemini.google.com or aistudio.google.com links are accepted. Bare ids reject.
	if !strings.HasPrefix(id, "https://") && !strings.HasPrefix(id, "http://") {
		return ""
	}
	host := urlHost(id)
	if !strings.Contains(host, "gemini.google.com") && !strings.Contains(host, "aistudio.google.com") {
		return ""
	}
	return id
}

func urlHost(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(parsed.Hostname())
}

func ClassifyPage(body string) string {
	low := strings.ToLower(body)
	if limitRE.MatchString(low) {
		return "limit"
	}
	if blockedRE.MatchString(low) {
		return "blocked"
	}
	if loginRE.MatchString(low) {
		return "login"
	}
	if errorRE.MatchString(low) {
		return "error"
	}
	return "ready"
}

func SourceKind(src string) string {
	lower := strings.ToLower(src)
	switch {
	case strings.HasPrefix(lower, "data:"):
		return "data"
	case strings.HasPrefix(lower, "blob:"):
		return "blob"
	case strings.HasPrefix(lower, "http://"), strings.HasPrefix(lower, "https://"):
		return "http"
	default:
		return "other"
	}
}

func ExtensionForMIME(mimeType string) string {
	base := strings.Split(mimeType, ";")[0]
	switch base {
	case "image/jpeg":
		return ".jpg"
	case "image/png":
		return ".png"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	case "image/svg+xml":
		return ".svg"
	}
	if ext, err := mime.ExtensionsByType(base); err == nil && len(ext) > 0 {
		return ext[0]
	}
	return ".img"
}

func decodeDataURL(src string) ([]byte, string, error) {
	comma := strings.Index(src, ",")
	if comma < 0 || !strings.HasPrefix(strings.ToLower(src[:comma]), "data:") {
		return nil, "", fmt.Errorf("invalid data URL")
	}
	meta := src[5:comma]
	parts := strings.Split(meta, ";")
	mimeType := parts[0]
	payload := src[comma+1:]
	if len(parts) > 1 && strings.EqualFold(parts[len(parts)-1], "base64") {
		data, err := base64.StdEncoding.DecodeString(payload)
		return data, mimeType, err
	}
	decoded, err := url.PathUnescape(payload)
	return []byte(decoded), mimeType, err
}

func (s *Session) imageInfos() ([]imageInfo, error) {
	js := `async (assistantSels, imageSels) => {
      const visible = (el) => {
        if (!el) return false;
        const r = el.getBoundingClientRect();
        return r.width > 0 && r.height > 0;
      };
      const imgSel = imageSels.join(",");
      const candidates = [];
      const seen = new Set();
      for (const sel of assistantSels) {
        let found = [];
        try { found = Array.from(document.querySelectorAll(sel)); } catch (e) {}
        for (const el of found) {
          if (seen.has(el)) continue;
          const vis = visible(el);
          let hasImage = false;
          try { hasImage = !!(imgSel && el.querySelectorAll(imgSel).length > 0); } catch (e) {}
          const hasText = ((el.innerText || "").trim().length > 0);
          if (!vis && !hasImage) continue;
          seen.add(el);
          if (hasText || hasImage) candidates.push(el);
        }
      }
      if (!candidates.length || !imageSels.length) return [];
      const score = (el) => {
        let imgs = [];
        try { imgs = imgSel ? Array.from(el.querySelectorAll(imgSel)) : []; } catch (e) {}
        let s = 0;
        for (const img of imgs) {
          const w = img.naturalWidth || parseInt(img.getAttribute("width") || "0", 10) || 0;
          const h = img.naturalHeight || parseInt(img.getAttribute("height") || "0", 10) || 0;
          const alt = (img.getAttribute("alt") || "").toLowerCase();
          const src = (img.currentSrc || img.src || "").toLowerCase();
          if (alt.includes("generated")) s += 100000;
          if (src.startsWith("blob:") || src.startsWith("data:image/")) s += 50000;
          s += Math.min(w * h, 4000000);
        }
        if (((el.innerText || "").trim().length > 0)) s += 10;
        if (visible(el)) s += 1;
        return s;
      };
      let turn = candidates[candidates.length - 1];
      let bestScore = -1;
      for (let i = candidates.length - 1; i >= 0; i--) {
        const s = score(candidates[i]);
        if (s > bestScore) { bestScore = s; turn = candidates[i]; }
      }
      const roots = [turn];
      for (const el of candidates) {
        if (el === turn) continue;
        try {
          if (turn.contains(el) || el.contains(turn)) roots.push(el);
        } catch (e) {}
      }
      const out = [];
      const outSeen = new Set();
      for (const root of roots) {
        for (const img of root.querySelectorAll(imgSel)) {
          let src = img.currentSrc || img.src || "";
          if (!src) continue;
          if (src.startsWith("blob:")) {
            try {
              const canvas = document.createElement("canvas");
              canvas.width = img.naturalWidth;
              canvas.height = img.naturalHeight;
              if (canvas.width > 0 && canvas.height > 0) {
                canvas.getContext("2d").drawImage(img, 0, 0);
                src = canvas.toDataURL("image/png");
              }
            } catch (e) {}
            if (!src.startsWith("data:")) {
              try {
                const blob = await (await fetch(src)).blob();
                src = await new Promise((resolve) => {
                  const reader = new FileReader();
                  reader.onload = () => resolve(String(reader.result || ""));
                  reader.onerror = () => resolve("");
                  reader.readAsDataURL(blob);
                });
              } catch (e) { src = ""; }
            }
          }
          if (!src) continue;
          const key = src.slice(0, 200) + "|" + (img.naturalWidth||0) + "x" + (img.naturalHeight||0);
          if (outSeen.has(key)) continue;
          outSeen.add(key);
          out.push({
            src: src,
            alt: img.getAttribute("alt") || "",
            width: img.naturalWidth || parseInt(img.getAttribute("width") || "0", 10) || 0,
            height: img.naturalHeight || parseInt(img.getAttribute("height") || "0", 10) || 0,
            complete: !!img.complete
          });
        }
      }
      return out;
    }`
	var infos []imageInfo
	err := evalValue(s.Page, js, &infos, s.Config.Selectors.Assistant, s.Config.Selectors.Image)
	return infos, err
}

func (s *Session) fetchImageDataURL(src string) ([]byte, string, error) {
	js := `async (src) => {
      try {
        const response = await fetch(src, {credentials: "include"});
        if (!response.ok) return "";
        const blob = await response.blob();
        return await new Promise((resolve) => {
          const reader = new FileReader();
          reader.onload = () => resolve(String(reader.result || ""));
          reader.onerror = () => resolve("");
          reader.readAsDataURL(blob);
        });
      } catch (e) { return ""; }
    }`
	var dataURL string
	if err := evalValue(s.Page, js, &dataURL, src); err != nil {
		return nil, "", err
	}
	if dataURL == "" {
		return nil, "", fmt.Errorf("fetch returned no image data")
	}
	return decodeDataURL(dataURL)
}

func (s *Session) ExtractImages(mode, dir string) ([]ImageResult, error) {
	if mode == "none" {
		return nil, nil
	}
	infos, err := s.imageInfos()
	if err != nil {
		s.Logf("extract images failed: %v", err)
		return nil, newError("browser", "read images: %v", err)
	}
	s.Logf("extract images mode=%s dir=%s candidates=%d", mode, dir, len(infos))
	if dir == "" {
		dir = filepath.Join("data", "out")
	}
	stamp := time.Now().Format("20060102-150405")
	results := make([]ImageResult, 0, len(infos))
	seen := map[string]bool{}
	for _, info := range infos {
		if s.Config.MaxImages > 0 && len(results) >= s.Config.MaxImages {
			break
		}
		if info.Width > 0 && info.Width < s.Config.MinImageW {
			s.Logf("skip image width=%d below min=%d", info.Width, s.Config.MinImageW)
			continue
		}
		if info.Height > 0 && info.Height < s.Config.MinImageH {
			s.Logf("skip image height=%d below min=%d", info.Height, s.Config.MinImageH)
			continue
		}
		key := info.Src
		if len(key) > 128 {
			key = key[:128]
		}
		if seen[key] {
			s.Logf("skip duplicate image")
			continue
		}
		seen[key] = true
		var data []byte
		var mimeType string
		switch SourceKind(info.Src) {
		case "data":
			data, mimeType, err = decodeDataURL(info.Src)
			if err != nil {
				s.Logf("skip image data decode failed: %v", err)
				continue
			}
		case "http":
			data, err = s.Page.GetResource(info.Src)
			if err != nil || len(data) == 0 {
				data, mimeType, err = s.fetchImageDataURL(info.Src)
				if err != nil || len(data) == 0 {
					continue
				}
			} else {
				mimeType = http.DetectContentType(data)
			}
		case "blob":
			s.Logf("image still blob; trying fetch fallback")
			data, mimeType, err = s.fetchImageDataURL(info.Src)
			if err != nil || len(data) == 0 {
				s.Logf("skip blob image fetch failed: %v bytes=%d", err, len(data))
				continue
			}
		default:
			s.Logf("skip image source kind=%s", SourceKind(info.Src))
			continue
		}
		if len(data) == 0 {
			s.Logf("skip image with zero bytes")
			continue
		}
		if mimeType == "" {
			mimeType = http.DetectContentType(data)
		}
		item := ImageResult{
			Source:   SourceKind(info.Src),
			MIMEType: mimeType,
			Width:    info.Width,
			Height:   info.Height,
			Bytes:    len(data),
		}
		if mode == "base64" || mode == "both" {
			item.DataURL = "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(data)
		}
		if mode == "save" || mode == "both" {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, newError("io", "create image dir: %v", err)
			}
			name := fmt.Sprintf("%s-%02d%s", stamp, len(results)+1, ExtensionForMIME(mimeType))
			path := filepath.Join(dir, name)
			if err := os.WriteFile(path, data, 0o644); err != nil {
				return nil, newError("io", "write image %s: %v", path, err)
			}
			if abs, err := filepath.Abs(path); err == nil {
				path = abs
			}
			item.Path = path
		}
		results = append(results, item)
		s.Logf("image %d source=%s mime=%s bytes=%d size=%dx%d path=%s",
			len(results), item.Source, mimeType, len(data), info.Width, info.Height, item.Path)
	}
	s.Logf("extract images done count=%d", len(results))
	return results, nil
}

func (s *Session) DebugImageInfos() ([]imageInfo, error) {
	return s.imageInfos()
}
