package main

import (
	"fmt"
	"os"
	"time"

	"gemini-auto/internal/gemini"
)

const loginHelp = `gemini login - open Gemini in a visible Chrome and save the Google sign-in

Usage:
  gemini login [flags]

Flags:
  --url URL            app URL (default https://gemini.google.com/app)
  --profile DIR        Chrome profile directory (default data/gemini-profile)
  --chrome-path PATH   Chrome binary override
  --cdp-port N         force CDP port
  --login-timeout DUR  how long to wait for the composer (default 10m)
  --headless           use headless Chrome (not recommended for login)
  --verbose            progress on stderr
`

func cmdLogin(argv []string) error {
	a, err := parseArgs(argv,
		[]string{"url", "profile", "chrome-path", "cdp-port", "login-timeout"},
		[]string{"headless", "verbose", "help"})
	if err != nil {
		return geminiError("usage", "%v", err)
	}
	if a.boolFlag("help", false) {
		fmt.Print(loginHelp)
		return nil
	}
	cfg := gemini.DefaultConfig()
	cfg.Headless = a.boolFlag("headless", false)
	cfg.Verbose = a.boolFlag("verbose", false)
	cfg.BaseURL = a.stringFlag("url", gemini.DefaultURL)
	cfg.Chrome.ProfileDir = a.stringFlag("profile", "data/gemini-profile")
	cfg.Chrome.ChromeBin = a.stringFlag("chrome-path", "")
	if cfg.Chrome.CDPPort, err = a.intFlag("cdp-port", 0); err != nil {
		return geminiError("usage", "%v", err)
	}
	if cfg.LoginTimeout, err = a.durationFlag("login-timeout", cfg.LoginTimeout); err != nil {
		return geminiError("usage", "%v", err)
	}
	if err := cfg.Validate(); err != nil {
		return geminiError("usage", "%v", err)
	}
	if !cfg.Headless {
		if st := cfg.Chrome.ReadState(); st != nil && st.Headless && cfg.Chrome.CdpAliveOn(st.Port, 500*time.Millisecond) {
			fmt.Fprintln(os.Stderr, "[gemini] restarting headless Chrome in headed mode")
			if _, _, _, err := cfg.Chrome.Stop(); err != nil {
				return geminiError("browser", "%v", err)
			}
		}
	}
	fmt.Fprintf(os.Stderr, "[gemini] opening gemini.google.com; sign in to Google in the Chrome window (timeout %s)\n", cfg.LoginTimeout)
	session, err := gemini.Attach(cfg)
	if err != nil {
		return err
	}
	state, err := session.Page.Info()
	if err == nil && (state == nil || state.URL == "about:blank") {
		if err := session.Page.Navigate(cfg.BaseURL); err != nil {
			return geminiError("browser", "navigate: %v", err)
		}
	}
	deadline := time.Now().Add(cfg.LoginTimeout)
	last := ""
	for {
		st, err := session.State()
		if err != nil {
			return geminiError("browser", "read login state: %v", err)
		}
		if st.State == "ready" {
			fmt.Fprintf(os.Stderr, "[gemini] signed in; profile saved at %s\n", cfg.Chrome.ProfileDir)
			return nil
		}
		if st.State != last && cfg.Verbose {
			fmt.Fprintf(os.Stderr, "[gemini] state=%s reason=%s\n", st.State, st.Reason)
		}
		last = st.State
		if time.Now().After(deadline) {
			session.Debug("login-timeout")
			return geminiError("timeout", "sign-in was not completed within %s", cfg.LoginTimeout)
		}
		time.Sleep(cfg.Poll)
	}
}
