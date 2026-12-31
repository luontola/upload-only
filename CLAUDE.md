# Upload Only

Go + templ + htmx 4 web app for uploading multi-gigabyte files.

- Dev environment: `docs/devvm.md`. Commands: `README.md`.
- Check before you finish: `go generate ./... && go vet ./... && go test ./...`
- Make logical, atomic commits as you go. One concern for each commit. Do not push unless asked.
- Use TDD where you can. Unit-test the backend logic thoroughly; it has many edge cases.
- Write docs and UI text in Simplified Technical English.

## Rules

- Go dependencies: the standard library, templ, and in tests only `golang.org/x/net/html` and
  testify (`assert` and `require`; no `suite` or `mock`). Ask before you add any other Go module.
- Test assertions: use `require` for setup and preconditions (the test cannot continue after it
  fails), and `assert` for the checks. The argument order is `(t, expected, actual)`. Name the
  variables `expected` and `actual`, not `want` and `got`. Do not call `require` in a goroutine
  that the test started.
- No npm, no JS build tools. Minimal vanilla JS, as ES modules in `web/static/`. JS/CSS
  dependencies are vendored with `scripts/vendor.sh` (pinned version + SHA-256), not minified.
- Keep memory use low: stream request bodies to disk with `io.Copy`. Never use
  `ParseMultipartForm`, and never buffer a whole chunk in memory.
- In the VM, the e2e tests run in Chrome and Firefox. When a change affects the browser code,
  ask the user to run `E2E_BROWSERS=safari go test -count=1 ./e2e/` on the macOS host
  (the project folder is the same path there).
- Page tests: compare the page content with one equality check of `htmltest.Visualize(html)`.
  Write `expected` like the page's visual structure: one string for each block, no indentation,
  wrapped in `htmltest.NormalizeWhitespace(...)`. An occasional separate unit test for HTML
  attributes (which `Visualize` cannot show) is OK.
- `.github/workflows/actions.lock` is made with `gh actions-lock` on the host (the VM has no `gh`
  login). Never edit it by hand. Run it again after you change a `uses:` line.

## Decisions

These were decided with the user. Do not change them without asking.

- Upload protocol: custom chunked, resumable `PUT` with an offset. Not tus.
- Limits: no per-set or per-IP size limits. Only `MAX_FILES_PER_SET` limits a set.
- Base images by tag, not by digest, so that each build gets the security updates.
- The nginx example has no `Strict-Transport-Security` header.
