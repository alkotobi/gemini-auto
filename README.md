# gemini

CLI automation for the free Gemini web app at https://gemini.google.com/app
(no API key; signs in with your Google account).
Go 1.27.2 + go-rod, driving a persistent Google Chrome profile over CDP.
Structure mirrors `../chatGpt_auto` — same commands, same design.

## Build

```bash
cd /Users/merhab/dev/ai_tools/gemini_auto
make build          # bin/gemini
make check          # gofmt + vet + tests + build
```

## First-time login

```bash
./bin/gemini login                     # visible Chrome; sign in to Google, then wait for "signed in"
./bin/gemini browser status            # profile path, pid, CDP port, lock state
```

The session lives in `data/gemini-profile`; Chrome stays running between calls.
Never delete that directory unless you mean to sign out. Use `browser kill` to stop Chrome.

## Ask

```bash
./bin/gemini ask "Explain TCP in 3 bullets"

./bin/gemini ask "Draw a red bicycle" --images save --image-dir data/out

./bin/gemini ask "continue" --conversation "https://gemini.google.com/app/full/abc123"

./bin/gemini ask "Summarize this" --model "gemini-2.5-pro" --format text --headed

./bin/gemini ask "hi" --images both --format json --out answer.json
```

Default output is JSON:

```json
{
  "text": "...",
  "images": [{"path": "/.../data/out/20260101-120000-01.png", "mime_type": "image/png", "width": 1024, "height": 1024, "bytes": 12345}],
  "conversation_id": "abc123",
  "duration_ms": 8150
}
```

`--format text` prints only the reply text; image paths go to stderr.

## Flags

Run `./bin/gemini ask --help`, `./bin/gemini login --help`, or `./bin/gemini browser --help`.
Everything is flag-driven: app URL (`--url`, useful for share links or local mocks), profile,
Chrome binary, CDP port, headed/headless, prompt, conversation URL, model, timeout/poll/stable/
image-wait timing, retries, image mode/dir/size/count, output format/file, verbosity/debug, and
every DOM selector used to find composer, send/stop buttons, assistant/user turns, images, and the
model menu.

## Gemini markup note

Selector and page-classification defaults are **best-effort** — Gemini's DOM changes often.
If Gemini changes its markup or a run stalls, tune it:

```bash
./bin/gemini ask "hi" --headed --debug     # logs in, dumps data/debug/*.html + *.png on the answer
```

Then read the HTML and override just the selectors that moved:

```bash
./bin/gemini ask "hi" \
  --selector-input "div[contenteditable='true'][role='textbox']" \
  --selector-assistant "div[data-sel='model-content']" \
  --selector-stop "button[aria-label*='Stop']" \
  --selector-image "div[data-part*='response'] img"
```

Gemini conversation links are hash/full-based and can be unstable, so `--conversation`
only accepts a **full `gemini.google.com` share link**; for a fresh thread use `--new-chat`.

## Exit codes

`0` success, `1` other error, `2` usage, `3` login required, `4` blocked/rate-limited, `5` timeout.

## Notes

- This drives your **real Google account**. Free-account limits and Google's
  "unusual traffic" / reCAPTCHA / consent screens cannot be bypassed programmatically;
  run `login --headed` or `ask --headed` when Gemini asks for verification, then retry.
- Generated images are downloaded from `data:` / `blob:` / `https:` sources to `--image-dir`;
  `--images base64` embeds them in JSON instead.
- `data/` (profile + generated images) is gitignored. One Chrome profile at a time.
- `--debug` writes HTML + screenshot to `debug/` on failure. Logs go to stderr only.
