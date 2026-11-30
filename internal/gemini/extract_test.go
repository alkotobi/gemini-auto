package gemini

import (
	"os"
	"strings"
	"testing"
)

func TestNormalizeText(t *testing.T) {
	got := NormalizeText("  hello\n\tworld   again ")
	want := "hello world again"
	if got != want {
		t.Fatalf("NormalizeText = %q, want %q", got, want)
	}
}

func TestCleanTextFixture(t *testing.T) {
	raw, err := os.ReadFile("testdata/answer.txt")
	if err != nil {
		t.Fatal(err)
	}
	text := CleanText(string(raw))
	for _, want := range []string{"Here are three options:", "1. Alpha", "2. Beta", "3. Gamma"} {
		if !strings.Contains(text, want) {
			t.Fatalf("CleanText lost %q:\n%s", want, text)
		}
	}
	for _, dropped := range []string{"Copy", "Regenerate", "Read aloud", "Good response", "Edit prompt"} {
		if strings.Contains(text, dropped) {
			t.Fatalf("CleanText kept UI label %q:\n%s", dropped, text)
		}
	}
	if strings.Contains(text, "\n\n\n") {
		t.Fatalf("CleanText left blank runs:\n%s", text)
	}
}

func TestConversationID(t *testing.T) {
	cases := map[string]string{
		"https://gemini.google.com/app/full/abc123def456": "abc123def456",
		"https://gemini.google.com/share/xyz987":          "xyz987",
		"1234abcd-56ef-7890-abcd-1234567890ab":            "1234abcd-56ef-7890-abcd-1234567890ab",
		"https://gemini.google.com/app":                   "",
		"":                                                "",
	}
	for input, want := range cases {
		if got := ConversationIDFromURL(input); got != want {
			t.Errorf("ConversationIDFromURL(%q) = %q, want %q", input, got, want)
		}
	}
	if got := ConversationURL("https://gemini.google.com/app/full/abc123"); got != "https://gemini.google.com/app/full/abc123" {
		t.Errorf("ConversationURL accepted full link, got %q", got)
	}
	if got := ConversationURL("1234abcd-56ef-7890-abcd"); got != "" {
		t.Errorf("ConversationURL should reject bare id for Gemini, got %q", got)
	}
	if got := ConversationURL("https://example.com/app/full/abc"); got != "" {
		t.Errorf("ConversationURL accepted foreign host: %q", got)
	}
}

func TestClassifyPage(t *testing.T) {
	cases := map[string]string{
		"Sign in to continue":                            "login",
		"Verify you are not a bot":                       "blocked",
		"You may be rate limited. Try again in a minute": "limit",
		"Something went wrong while generating":          "error",
		"Gemini\nAsk anything":                           "ready",
	}
	for body, want := range cases {
		if got := ClassifyPage(body); got != want {
			t.Errorf("ClassifyPage(%q) = %q, want %q", body, got, want)
		}
	}
}

func TestSourceKindAndDataURL(t *testing.T) {
	if got := SourceKind("data:image/png;base64,AAA"); got != "data" {
		t.Errorf("SourceKind(data) = %q", got)
	}
	if got := SourceKind("blob:https://gemini.google.com/abc"); got != "blob" {
		t.Errorf("SourceKind(blob) = %q", got)
	}
	if got := SourceKind("https://gemini.google.com/x.png"); got != "http" {
		t.Errorf("SourceKind(http) = %q", got)
	}
	data, mimeType, err := decodeDataURL("data:image/png;base64,aGVsbG8=")
	if err != nil || string(data) != "hello" || mimeType != "image/png" {
		t.Fatalf("decodeDataURL = %q %q %v", data, mimeType, err)
	}
	if ext := ExtensionForMIME("image/jpeg"); ext != ".jpg" {
		t.Errorf("ExtensionForMIME(jpeg) = %q", ext)
	}
}
