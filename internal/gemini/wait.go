package gemini

import "time"

type answerSnapshot struct {
	Text       string `json:"text"`
	Images     int    `json:"images"`
	ImageReady int    `json:"imageReady"`
	Stop       bool   `json:"stop"`
	Busy       bool   `json:"busy"`
	TurnState  string `json:"turnState"`
}

func (s *Session) snapshot() (answerSnapshot, error) {
	js := `(assistantSels, stopSels, imageSels) => {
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
      const imageSel = imageSels.join(",");
      const candidates = [];
      const seen = new Set();
      for (const sel of assistantSels) {
        let found = [];
        try { found = Array.from(document.querySelectorAll(sel)); } catch (e) {}
        for (const el of found) {
          if (seen.has(el)) continue;
          const vis = visible(el);
          let hasImage = false;
          try { hasImage = !!(imageSel && el.querySelectorAll(imageSel).length > 0); } catch (e) {}
          const hasText = ((el.innerText || "").trim().length > 0);
          if (!vis && !hasImage) continue;
          seen.add(el);
          if (hasText || hasImage) candidates.push(el);
        }
      }
      let turn = candidates.length ? candidates[candidates.length - 1] : null;
      for (let i = candidates.length - 1; i >= 0; i--) {
        try {
          if (imageSel && candidates[i].querySelectorAll(imageSel).length > 0) { turn = candidates[i]; break; }
        } catch (e) {}
      }
      const roots = [];
      const rootSeen = new Set();
      const addRoot = (el) => { if (el && !rootSeen.has(el)) { rootSeen.add(el); roots.push(el); } };
      addRoot(turn);
      for (const el of candidates) {
        if (!turn || el === turn) continue;
        try { if (turn.contains(el) || el.contains(turn)) addRoot(el); } catch (e) {}
      }
      let text = "";
      for (let i = candidates.length - 1; i >= 0; i--) {
        const t = (candidates[i].innerText || "").trim();
        if (t.length > text.length) text = candidates[i].innerText || "";
      }
      let images = [];
      const imgSeen = new Set();
      for (const root of roots) {
        if (!root || !imageSel) continue;
        let found = [];
        try { found = Array.from(root.querySelectorAll(imageSel)); } catch (e) {}
        for (const img of found) {
          if (imgSeen.has(img)) continue;
          imgSeen.add(img);
          images.push(img);
        }
      }
      images = images.filter((img) => {
        const r = img.getBoundingClientRect();
        if (r.width < 64 || r.height < 64) return false;
        const src = (img.currentSrc || img.src || "").toLowerCase();
        if (!src || src.startsWith("data:image/svg")) return false;
        return true;
      });
      const ready = images.filter((img) => img.complete && img.naturalWidth > 0).length;
      const cls = turn ? String(turn.className || "") : "";
      let turnState = "";
      for (const el of document.querySelectorAll('[data-talvt-turn-state]')) {
        if (visible(el)) turnState = el.getAttribute("data-talvt-turn-state") || turnState;
      }
      const classBusy = !!turn && /(^|\s)(result-streaming|streaming|generating|animate-pulse|loading)(\s|$)/i.test(cls);
      const busy = (turnState !== "" && turnState !== "complete") || classBusy;
      const stop = turnState === "complete" ? false : !!pick(stopSels);
      return {text: text, images: images.length, imageReady: ready, stop: stop, busy: busy, turnState: turnState};
    }`
	var out answerSnapshot
	err := evalValue(s.Page, js, &out, s.Config.Selectors.Assistant, s.Config.Selectors.Stop, s.Config.Selectors.Image)
	return out, err
}

func (s *Session) WaitAnswer() (string, error) {
	deadline := time.Now().Add(s.Config.Timeout)
	var previous answerSnapshot
	var stableSince time.Time
	var firstImage time.Time
	lastProgress := time.Now()
	for {
		snap, err := s.snapshot()
		if err != nil {
			return "", newError("browser", "read answer: %v", err)
		}
		st, stateErr := s.State()
		if stateErr == nil {
			switch st.State {
			case "login", "blocked", "limit", "error":
				return "", newError(st.State, "%s while waiting (url %s)", st.Reason, st.URL)
			}
		}
		content := CleanText(snap.Text)
		hasContent := content != "" || snap.Images > 0
		if snap.Images > 0 && firstImage.IsZero() {
			firstImage = time.Now()
		}
		if snap.Images == 0 {
			firstImage = time.Time{}
		}
		imageTimedOut := !firstImage.IsZero() && time.Since(firstImage) >= s.Config.ImageWait
		inFlight := snap.Stop || snap.Busy || (!imageTimedOut && snap.ImageReady < snap.Images) || !hasContent
		changed := snap.Text != previous.Text || snap.Images != previous.Images
		if inFlight || changed {
			stableSince = time.Time{}
		} else if stableSince.IsZero() {
			stableSince = time.Now()
		}
		if s.Config.Debug {
			s.Logf("snapshot text=%dB images=%d ready=%d stop=%v busy=%v state=%q",
				len(content), snap.Images, snap.ImageReady, snap.Stop, snap.Busy, snap.TurnState)
		}
		if time.Since(lastProgress) >= 10*time.Second {
			s.Logf("waiting text=%dB images=%d/%d stop=%v busy=%v state=%q",
				len(content), snap.ImageReady, snap.Images, snap.Stop, snap.Busy, snap.TurnState)
			lastProgress = time.Now()
		}
		if !stableSince.IsZero() && time.Since(stableSince) >= s.Config.Stable && !inFlight {
			s.Logf("answer settled text=%dB images=%d turnState=%q", len(content), snap.Images, snap.TurnState)
			return snap.Text, nil
		}
		previous = snap
		if time.Now().After(deadline) {
			s.Logf("answer timeout text=%dB images=%d/%d stop=%v busy=%v state=%q",
				len(content), snap.Images, snap.ImageReady, snap.Stop, snap.Busy, snap.TurnState)
			s.Debug("answer-timeout")
			return "", newError("timeout", "answer did not settle within %s (text=%dB images=%d/%d stop=%v busy=%v state=%q)",
				s.Config.Timeout, len(content), snap.Images, snap.ImageReady, snap.Stop, snap.Busy, snap.TurnState)
		}
		time.Sleep(s.Config.Poll)
	}
}
