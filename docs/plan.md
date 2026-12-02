# Upload Only: implementation plan

This file is the source of truth for the work. Update the "Status" section when you finish a step.
The original spec is at the end of this file. Where this plan and the spec differ, the plan wins,
because it contains later decisions.

## Status

- [x] Phase 0: Development environment (devvm, Go/templ skeleton, vendored htmx + Simple.css,
      WebDriver client, e2e smoke test in Chrome, Firefox and Safari)
- [x] Phase 1: Config, front page, upload pages, session
- [x] Phase 2: Packaging (Dockerfile, GitHub Action) (image tested in the VM; the first CI run needs a push)
- [x] Phase 3: Upload backend (upload sets, chunked PUT, MD5, meta.json)
- [x] Phase 4: Upload UI (drag and drop, progress, resume, set list, copy ID)
- [ ] Phase 5: Daily notification email (Mailgun) — after the first production deployment (Phase 6 first)
- [ ] Phase 6: Hardening and docs (reverse proxy notes, review)

## Working rules

- Make logical, atomic commits as you go. One concern for each commit. Do not push unless asked.
- Use TDD where you can. Unit-test the backend logic thoroughly; it has many edge cases.
- Write docs and UI text in Simplified Technical English.
- Dependencies: Go standard library, templ, and `golang.org/x/net/html` (only in tests).
  Ask before you add any other Go module.
  No npm, no JS build tools. JS/CSS dependencies are vendored with `scripts/vendor.sh`
  (pinned version + SHA-256), not minified.
- Minimal vanilla JS. The browser code is ES modules in `web/static/`.
- Keep memory use low: stream request bodies to disk with `io.Copy`. Never use
  `ParseMultipartForm` and never buffer a whole chunk in memory.
- Before you finish a step, run: `go generate ./... && go vet ./... && go test ./...`
  In the VM, the e2e tests run in Chrome and Firefox. Safari runs only on the macOS host;
  when a change affects the browser code, ask the user to run
  `E2E_BROWSERS=safari go test -count=1 ./e2e/` on the host (the project folder is the same path there).

## Decisions

These were decided with the user. Do not change them without asking.

| Topic | Decision |
|---|---|
| Upload protocol | Custom chunked, resumable upload: `PUT` with an offset. Not tus. |
| Disk space | Refuse uploads when free space would go below 10 GB (configurable). |
| Limits | No per-set or per-IP size limits. |
| Upload set | Files that the user adds go to the same set while the set is **open**: during the upload and for 1 hour after the last activity. After that the set is **closed**, and new files go to a new set. A changed form also starts a new set. See "Set lifecycle" in Phase 3. (This changes the original spec, which said that later files go to a new set.) |
| Upload ID | `<yyyy-mm-dd>_<HHMMSS>_<name>_<rand4>`, e.g. `2026-12-01_153012_John_Doe_k3f9`. The ID is also the folder name. |
| Time zone | Server time zone (`time.Local`). Production sets `TZ` in the container. Embed `time/tzdata` so `TZ` works in a distroless image. |
| Abandoned uploads | A set with incomplete files and no activity for 6 hours is closed (incomplete files are marked as incomplete). |
| Page config | JSON file. Go's `encoding/json` reads it, so no new dependency. |
| Name sanitizing | Allowlist (see Phase 3). |
| E2E tests | Own minimal W3C WebDriver client (`internal/webdriver`). Server runs in-process in the test. Safari tests run on the macOS host. |
| Asset caching | `/assets/<content-hash>/...` with `immutable`; dynamic pages `no-store`. (Done.) |
| Base images | `golang:1-trixie` and `gcr.io/distroless/static-debian13:nonroot` by tag, not by digest, so that each build gets the security updates. |
| GitHub Actions pinning | [Workflow dependency lockfile](https://docs.github.com/en/actions/concepts/security/workflow-dependency-lockfiles) `.github/workflows/actions.lock`, made with `gh actions-lock` (on the host: the VM has no `gh` login). Workflows use full version tags (`@v7.0.1`), not SHAs. Never edit the lockfile by hand; run `gh actions-lock` again after you change a `uses:` line. Dependabot (`.github/dependabot.yml`, weekly, 7-day cooldown) updates the actions and the lockfile together, and the Go modules. |
| Generated code | `*_templ.go` is in `.gitignore`; run `go generate ./...`. |
| Page tests | Check the page content with one equality comparison of `htmltest.Visualize(html)` (a port of [html-utils](https://github.com/luontola/html-utils) `html-testing2.ts`). Write `want` like the page's visual structure: one string for each block, no indentation (the `#` and `*` markers show the structure), wrapped in `htmltest.NormalizeWhitespace(...)`. `Visualize` shows headings as `# `, `## ` …, list items as `* `, and text fields and text areas as `[value]`. Other elements without text (e.g. a file input) get a `data-test-icon` attribute. In e2e tests, `pageContent` copies the live field values into the HTML first. An occasional separate unit test for attributes is OK. |

## Configuration (environment variables)

| Variable | Default | Meaning |
|---|---|---|
| `LISTEN_ADDR` | `:8080` | HTTP listen address |
| `DATA_DIR` | `./tmp/data` | Where upload sets are stored |
| `CONFIG_FILE` | `./config.json` | Page config (see Phase 1) |
| `MIN_FREE_BYTES` | `10000000000` | Refuse uploads below this free space |
| `CHUNK_SIZE` | `16777216` (16 MiB) | Upload chunk size that the server tells the client. Tests use a small value. |
| `SET_OPEN_DURATION` | `1h` | How long a complete set accepts more files after the last activity |
| `INCOMPLETE_SET_TIMEOUT` | `6h` | A set with incomplete files closes after this much inactivity |
| `TRUSTED_PROXIES` | (empty) | Comma-separated CIDRs. Read `X-Forwarded-For` / `X-Forwarded-Proto` only from these. |
| `MAILGUN_API_BASE` | `https://api.eu.mailgun.net` | `https://api.mailgun.net` for the US region |
| `MAILGUN_DOMAIN`, `MAILGUN_API_KEY` | (empty) | If empty, notifications are disabled (log a warning at startup) |
| `NOTIFY_FROM`, `NOTIFY_TO` | (empty) | Email addresses |
| `NOTIFY_TIME` | `08:00` | Daily summary time, server time zone |
| `TZ` | (system) | Time zone |

Read all config in one place (`internal/config` or `main.go`) and pass it down. No globals.

README.md documents the variables with the Docker image's defaults. `internal/config/docs_test.go`
checks that the README table, `config.FromEnv` and the Dockerfile's `ENV` lines (one variable on each
line) agree. Add each new variable to the README table.

## Phase 1: Config, front page, upload pages, session

1. Page config file. Example `config.example.json` in the repo; `config.json` in `.gitignore`.
   ```json
   {
     "pages": [
       {
         "path": "me",
         "title": "Upload to Me",
         "fields": [
           {"name": "name", "label": "Your name", "type": "text", "required": true, "folderName": true},
           {"name": "comments", "label": "Comments", "type": "textarea", "required": false}
         ]
       },
       {
         "path": "tdd",
         "title": "Upload to TDD MOOC",
         "fields": [
           {"name": "studentNumber", "label": "Student number", "type": "text", "required": true},
           {"name": "githubUsername", "label": "GitHub username", "type": "text", "required": true, "folderName": true}
         ]
       }
     ]
   }
   ```
   Validate at startup: unique paths (`^[a-z0-9-]+$`), unique field names, at most one `folderName`
   field for each page, known types (`text`, `textarea`). Fail fast with a clear error.
2. Front page `/`: the app name "Upload Only", a link to https://github.com/luontola/upload-only,
   and a list of all pages (title + link).
3. Upload page `/{path}`: title, the form fields, a file drop zone / file input (no behavior yet),
   and an empty "Your uploads" section. Unknown path → 404 page.
4. Session: on the first request, set cookie `upload_only_session` = 128-bit random (crypto/rand,
   base64url). `HttpOnly`, `SameSite=Lax`, `Path=/`, `Secure` when the request is HTTPS (direct TLS,
   or `X-Forwarded-Proto: https` from a trusted proxy). Session cookie (no expiry) is fine.
   **Changed in Phase 4:** `Max-Age` 7 days, renewed on each page load, so that the user can
   continue after a browser restart.
   Store only the SHA-256 of the session ID on disk (in meta.json), never the raw ID.
5. Client IP helper: `RemoteAddr`, or the right-most untrusted address in `X-Forwarded-For` when
   the request comes from a trusted proxy.
6. CSRF: for every non-GET request, require the `Origin` header to match the request host
   (scheme + host, considering trusted-proxy headers). Reject otherwise with 403.
7. Tests: unit tests for config validation, session cookie, client IP, Origin check;
   e2e test: front page lists the pages, upload page shows the fields.

Done. Notes for later phases:
- Code: `internal/config` (env + page config), `internal/proxy` (`ClientIP`, `IsHTTPS`, `Origin`),
  `web/session.go` (`SessionID(ctx)`, `SessionHash`), `web/csrf.go`.
- Page config validation also requires: a non-empty title and label, field names that match
  `^[A-Za-z0-9_-]+$` (they are used in HTML ids), and no unknown JSON keys.
  The paths `api` and `assets` are reserved for the app's own routes.
- Form fields have `maxlength="1000"` (`web.MaxFieldLength`). The server must check it in Phase 3.
- Only the page routes set the session cookie, not the assets. The API routes in Phase 3 must
  require an existing session (no cookie → no sets).
- A missing `config.json` stops the server with a hint to copy `config.example.json`.

## Phase 2: Packaging

Do this early, so that each later change can be deployed.

1. `Dockerfile`, multi-stage:
   - Build: `golang:1-trixie` (see "Base images" in Decisions). `go generate ./...`,
     `CGO_ENABLED=0 go build -trimpath -ldflags="-s -w"`.
   - Run: `gcr.io/distroless/static-debian13:nonroot`. Copy the binary only.
   - `EXPOSE 8080`, `VOLUME /data`, `ENV DATA_DIR=/data CONFIG_FILE=/data/config.json`.
   - The app imports `time/tzdata`, so `TZ=Europe/Helsinki` works.
2. `.dockerignore`: `.git`, `tmp`, `.idea`, `*_templ.go`.
3. `.github/workflows/docker.yml`: on push to `main`, every Monday (base image security updates),
   and manually ("Run workflow" button; publishes only from `main`). Run `go vet` and the unit tests first
   (no e2e in CI for now). Build and push to `ghcr.io/luontola/upload-only` with tags
   `<yyyy-mm-dd>.<github.run_number>` (date in UTC) and `latest`. `permissions: contents: read,
   packages: write`. Lock the actions with
   `gh actions-lock` (see "GitHub Actions pinning" in Decisions).
4. Building the image locally needs the devvm `docker` layer. It is in `devcontainer.json`
   (see `docs/devvm.md`), so the user must run `devvm update`, which remakes the VM and loses
   non-home state such as the browsers: run `./scripts/setup-vm.sh` again afterwards.
5. README: how to run the image (volume, env vars, `TZ`).

Done. Tested in the VM: the image is about 4 MB, amd64 and arm64 both build (amd64 cross-compiled
without emulation), `TZ=Europe/Helsinki` works, and the README steps (`docker create`, `docker cp`
config.json, `docker start`) give a `/data` owned by 65532 that the app can write to.

## Phase 3: Upload backend

### Storage layout

```
$DATA_DIR/
  2026-12-01_153012_John_Doe_k3f9/
    meta.json
    video1.mp4
    video1 (1).mp4
    .partial/             # while uploading; removed when empty
      2.part              # file id 2: the data received so far
      2.state             # file id 2: offset + MD5 state
  .upload-only/
    state.json            # app state, e.g. the date of the last summary email
```

Partial files use the file id, not the file name, so they never collide with uploaded names.
`meta.json` is the only reserved name: an uploaded `meta.json` becomes `meta (1).json`.
Sanitizing trims leading dots, so an uploaded name can never be `.partial` or another hidden name.

### Name sanitizing (folder names and file names)

- NFC-normalize (macOS gives NFD names, so "ä" can arrive as "a" + combining mark).
  The stdlib has no NFC; it needs `golang.org/x/text/unicode/norm`.
  **Open decision: ask the user** before you add that module.
- Allow Unicode letters and digits, space, and `. - _ ( )`. Replace every other character with `_`.
- Collapse runs of `_`; trim spaces, dots and underscores at both ends.
- Reject an empty result: use `file` (for files) or omit the name part (for folders).
- Windows reserved base names (`CON`, `PRN`, `AUX`, `NUL`, `COM1`–`COM9`, `LPT1`–`LPT9`): add `_`.
- Limit to 200 bytes of UTF-8, cutting at a rune boundary, and keep the extension.
- Same-named files in one set: `name.ext`, `name (1).ext`, `name (2).ext`, … Compare names
  case-insensitively, because the files may be copied to a case-insensitive file system.
- Table-driven unit tests with many cases (path traversal `../`, `/`, `\`, NUL, emoji, NFD input,
  very long names, only dots, reserved names).

### Upload ID

`<yyyy-mm-dd>_<HHMMSS>_<sanitized folderName field>_<rand4>` in server time. `rand4` = 4 chars
from `[a-z0-9]` (crypto/rand). If the page has no `folderName` field or it is empty, omit that
part. Create the folder with `os.Mkdir` (not `MkdirAll`) and retry with a new random part
if it exists.

### meta.json

Write atomically (temp file in the same folder + `fsync` + rename). One mutex for each set.

```json
{
  "uploadId": "2026-12-01_153012_John_Doe_k3f9",
  "page": "me",
  "form": {"name": "John Doe", "comments": "..."},
  "createdAt": "2026-12-01T15:30:12+02:00",
  "lastActivityAt": "...",
  "client": {"ip": "...", "userAgent": "...", "acceptLanguage": "...", "sessionHash": "sha256 hex"},
  "files": [
    {"originalName": "video1.mp4", "name": "video1.mp4", "size": 123, "lastModified": "...",
     "status": "uploading|complete|incomplete", "md5": "", "startedAt": "...", "completedAt": "..."}
  ],
  "notification": {"sentAt": "..."}
}
```

### Set lifecycle

A set has one of these states. Calculate the state from meta.json and the clock; do not store it.

| State | When | Accepts more files? |
|---|---|---|
| `uploading` | Some file is not complete, and the last activity was less than 6 h ago | Yes |
| `open` | All files are complete, and the last activity was less than 1 h ago | Yes |
| `closed` | All files are complete and the last activity was 1 h or more ago, **or** some file is not complete and the last activity was 6 h or more ago | No |

- "Activity" = set created, files added, or a chunk received (`lastActivityAt`).
- Make both durations configurable for tests (`SET_OPEN_DURATION` = 1h, `INCOMPLETE_SET_TIMEOUT` = 6h),
  and inject the clock.
- When the user adds files, the client uses the newest set of the session on the same page if
  the set is not closed **and** the form values are the same. Otherwise it creates a new set.
  The server checks the same rules again (the set can close between the check and the request).
- Resume after a page reload: a browser cannot keep `File` objects over a reload, so the user
  must select the files again. When added files match an incomplete file in the set
  (same original name, size and lastModified), the server returns that file's id and offset,
  and the client continues from there instead of making a "name (1).ext" copy.

### API (JSON; all endpoints check that the session owns the set, and check `Origin`)

- `POST /api/sets` body `{"page": "me", "form": {...}, "files": [{"name", "size", "lastModified"}]}`
  - Validate the form against the page config (required fields, max lengths, e.g. 1000 chars).
  - Check free space: `free - sum(sizes) >= MIN_FREE_BYTES`, else 507 with a clear message.
  - Create the folder, decide the final file names, write meta.json.
  - Response: `{"uploadId", "chunkSize", "files": [{"id": 0, "name": "video1.mp4", "offset": 0}]}`.
- `POST /api/sets/{uploadId}/files` body `{"form": {...}, "files": [...]}`: add files to a set.
  - 409 `{"error": "closed"}` if the set is closed or the form values differ; the client then
    creates a new set with `POST /api/sets`.
  - Same free-space check and same response format as above. Matching incomplete files are
    resumed (see "Set lifecycle").
- `PUT /api/sets/{uploadId}/files/{id}` with header `Upload-Offset: N`, body = one chunk.
  - If `N` != the current offset: 409 with `{"offset": current}`. The client continues from there.
  - Check free space ≥ `MIN_FREE_BYTES` before writing; else 507.
  - Limit the body to `chunkSize` bytes (`http.MaxBytesReader`).
  - Append to `.partial/<id>.part`, feed the bytes to the MD5 hash as they stream, then save
    `{offset, md5State}` atomically to `.partial/<id>.state`. `crypto/md5` implements
    `encoding.BinaryMarshaler`, so the hash state survives restarts.
  - On restart / resume: if the `.part` file is longer than the saved offset, truncate it to the offset.
  - When offset == size: rename the `.part` file to the final name, remove the `.state` file, set status
    `complete` and `md5` in meta.json.
  - Response: `{"offset": N, "complete": bool, "md5": "..."}`.
  - Update `lastActivityAt` (not on every chunk to disk: at most every ~10 s, and at completion).
- `GET /api/sets/{uploadId}/files/{id}` → `{"offset", "size", "complete", "md5"}` (for resume).
- At startup, scan `DATA_DIR` and build the in-memory index (session hash → sets). Sets are not
  lost on restart, and uploads can resume after a deploy.
- Do not hold a lock while you stream a chunk to disk. Allow only one PUT at a time for each
  file (return 409 if a PUT for the same file is in progress).

### Tests

Unit tests with a temp `DATA_DIR`: create set, upload in chunks, wrong offset, resume after a
simulated restart (new server instance on the same dir), truncation of a too-long `.part`,
MD5 of the full file, name collisions, reserved names, free-space refusal (inject the
free-space function), session ownership (another session gets 404), missing/foreign Origin → 403,
set states with a fake clock (uploading → open → closed; 6 h idle → closed), adding files to an
open set, 409 for a closed set or a changed form, resume of a matching incomplete file.

### Done

Notes for later phases:
- Code: `internal/names` (sanitizing, `names.Set` for " (1)" names), `internal/store` (sets, chunks,
  meta.json, index, `CloseIdleSets`), `web/api.go` (HTTP API).
- Name sanitizing also keeps Unicode marks (`unicode.IsMark`), so scripts such as Devanagari
  keep their vowel signs. In folder names, spaces become `_`.
- Every file in meta.json has an `id` (its index), which the plan's example did not show.
- Errors are JSON: `{"error": "<code>", "message": "<text for the user>"}`. Codes: `invalid` (400),
  `no session` (403), `not found` (404), `closed`, `offset` (with `"offset": N`), `busy` (409),
  `too large` (413), `no space` (507), `internal` (500), and `incomplete chunk` (400) when the
  request body was cut. The data before the cut is kept, so the client must ask the offset with GET.
- `PUT` to a complete file at `offset == size` returns the complete result; other offsets give 409.
- A zero-size file is complete when it is added.
- `POST .../files` compares the form exactly, so the client must send all fields (as at create).
- When a set closes with incomplete files (`CloseIdleSets`, every minute and at startup), their
  status becomes `incomplete`, but the partial data stays in `.partial/`. The app never deletes
  it; the daily email lists it (Phase 5).
- The free-space check is not atomic with the writes: parallel uploads can go a little below
  `MIN_FREE_BYTES`. Each chunk is checked again, so it stops soon.

## Phase 4: Upload UI

1. `web/static/upload.js` (ES module):
   - Drop zone and `<input type="file" multiple>` ("add files"). Added files are listed, but
     the transfer does not start yet.
   - An "Upload" button. It is enabled when all required fields are filled and at least one
     file is added. Pressing it starts the transfer (`POST /api/sets`) and disables the form
     fields. The "add files" button and the drop zone stay enabled: files that are added after
     that go to the same set (`POST /api/sets/{id}/files`) and start at once.
   - `POST /api/sets` with `fetch`, then upload the chunks with `XMLHttpRequest`, because
     `fetch` has no upload progress in Firefox and Safari. `file.slice(offset, offset + chunkSize)`.
   - Upload 2 files in parallel (HTTP/1.1 has about 6 connections for each host).
   - On a network error or 5xx: retry with backoff (1, 2, 4 … max 30 s), first ask the
     server for the offset (`GET`). On 409, continue from the returned offset. On 507, stop
     and show the message.
   - Warn with `beforeunload` while uploads are in progress.
   - Cancelling needs a new backend endpoint: `DELETE /api/sets/{uploadId}/files/{id}`. The file
     gets the status `cancelled`, and its `.partial/` data is deleted. A cancelled file does not
     keep the set in the `uploading` state, and it is not resumed when the same file is added again.
     "Your uploads" shows a cancelled file in grey as "Cancelled". The daily email shows only
     the number of cancelled files of each set. A complete file cannot be cancelled (409). If a `PUT` of the file is in progress, the result
     is 409 `busy`; the client aborts its own request first.
2. UI for each file: name, size, `<progress>`, %, speed, remaining time. Plus one row for the
   totals. Speed = moving average over the last ~10 s. Update the DOM at most a few times a second.
3. "Your uploads": a list of the session's sets (newest first), each with the Upload ID, a
   "Copy upload ID" button (`navigator.clipboard.writeText("Upload ID: " + id)`), and the files
   with size, status and MD5. Render it on the server with templ (`GET /{path}/sets` fragment)
   and refresh it with htmx when a file completes (e.g. dispatch an event that htmx listens to).
   Show the command to check MD5 yourself: `md5sum FILE` (Linux), `md5 FILE` (macOS),
   `certutil -hashfile FILE MD5` (Windows).
4. While the set accepts files (see "Set lifecycle" in Phase 3), the "add files" button and the
   drop zone are visible. When the set closes, hide them. Do not show a "until 16:42" time.
   (This replaces the earlier idea that a changed form starts a new set: the form is disabled
   while a set is in use.)
   A "New upload" button is always visible. It starts a new set: the form fields become enabled
   (with their values kept, so that they are easy to change) and the list of added files is
   emptied. The transfers of the earlier set continue.
   Each file that is not complete can be removed: before the transfer it is only taken off the
   list, and during or after an interrupted transfer it is cancelled (see `DELETE` below).
   After a page reload, the user continues where they were: the page shows the newest set of the
   session on this page with its form values (disabled), its files and their progress. If the
   set is not closed, the user can add more files or resume incomplete files.
5. E2E tests (all browsers): upload 2–3 generated files (a few MB, with a small `CHUNK_SIZE`)
   through `<input type=file>` (`SendKeys` with newline-separated paths; files under the
   project's `tmp/` so that the paths also work on the host for Safari). Check the files on
   disk, the MD5s on the page, meta.json, and the copy button (read `navigator.clipboard` may
   need permissions — if it is not testable in all browsers, test the text that it would copy).
   Test drop with a synthetic `DataTransfer` event in JS. Test resume: make the server fail
   one chunk (test hook) and check that the upload completes.

### Done

Notes for later phases:
- Code: `web/static/upload.js` (the form, uploads, retries, progress), `web/upload_page.go` (the
  page's view model and the JSON state for upload.js), the `yourUploads` templ component
  (`GET /{page}/sets`, refreshed by htmx on the `uploads-changed` event).
- E2E tests (`e2e/upload_test.go`) use `testApp.setIntercept` to fail or hold requests. A
  connection that is closed before the response does not test the client's retry: Chrome and
  Firefox send the PUT again by themselves. A cut response (headers, then close) does.
- A PUT response with status 200 but no valid JSON is treated as a network error (Firefox can
  accept a cut response as complete).
- `htmltest.Visualize` does not show elements with the `hidden` attribute.
- A chunk upload with no progress for 2 minutes is aborted and retried (a dead connection).
- The e2e tests check content, not layout. After a UI change, take screenshots with
  `webdriver.Session.Screenshot` (e.g. in a temporary test) and look at them. Use
  `scrollIntoView({behavior: "instant"})`, because Simple.css scrolls smoothly.
- Simple.css sets `display` on buttons, so `app.css` has `[hidden] { display: none !important }`.
  The e2e `pageContent` checks that no element with the hidden attribute is shown.
- safaridriver does not always scroll an element into view before a click ("element not
  interactable"). The e2e `click` helper scrolls it with JavaScript and tries again.

## Phase 5: Daily notification email

1. Only **closed** sets go into the email (see "Set lifecycle" in Phase 3). A set that is
   `uploading` or `open` is **active**.
2. Scheduler goroutine, checks every minute (inject the clock for tests):
   send when all of these are true:
   - the time is at or after `NOTIFY_TIME` today (server time zone),
   - no summary was sent today (`.upload-only/state.json` → `lastSummaryDate`),
   - there is at least one closed set without `notification.sentAt`,
   - **no set is active** (the spec says: wait until all uploads have completed).
   If the server was down at `NOTIFY_TIME`, it sends at the next check after startup.
3. Email content (plain text is enough; HTML optional). Near the top, before the details:
   - free disk space on `DATA_DIR` (`store.DiskFree`),
   - the total size of all upload sets on disk,
   - the total size of the sets in this mail,
   - the incomplete data: each set that has `.partial/` data, with its upload ID and the size
     of that data, so that the owner can delete it. The app never deletes it automatically.

   Then for each set in the mail: Upload ID, page title, form fields, files with size, status
   and MD5, created time. No IP addresses (they stay in meta.json).
4. Mailgun: `POST {MAILGUN_API_BASE}/v3/{domain}/messages`, basic auth `api:{key}`, form fields
   `from`, `to`, `subject`, `text`. Plain `net/http`, timeout 30 s.
5. Only after a 2xx response: set `notification.sentAt` in each meta.json and
   `lastSummaryDate` in state.json. On failure: log, and try again at the next check
   (back off, e.g. at most once per 15 min).
6. Tests with a fake Mailgun (`httptest.Server`) and a fake clock: sends once a day, waits for
   active (uploading or open) sets, failed send is retried, sent sets are not repeated.

## Phase 6: Hardening and docs

1. **Done:** `deploy/compose.yaml`, `deploy/nginx.conf`, tested by `scripts/test-deploy.sh`, and
   "Running behind nginx" in the README. The user runs nginx with docker compose.
   (Found while testing: nginx needs `proxy_set_header Host $host` for the Origin check, and
   `resolver 127.0.0.11` + a variable in `proxy_pass` to follow the app container's address.)
   The original plan: README section for the reverse proxy. nginx example:
   `client_max_body_size` ≥ chunk size (e.g. `64m`), `proxy_request_buffering off`,
   `proxy_read_timeout` / `proxy_send_timeout` ≥ 300s, set `X-Forwarded-For` and
   `X-Forwarded-Proto`. Mention Cloudflare's 100 MB request limit (16 MiB chunks are OK).
2. **Done** (`IdleTimeout` 2 min, `web.Options.BodyReadTimeout` 1 min for each read of a body).
   `http.Server` timeouts: `ReadHeaderTimeout` (done), `IdleTimeout`; no global `ReadTimeout`
   because chunk uploads can be slow — use a per-request deadline for the PUT body instead
   (e.g. `http.ResponseController.SetReadDeadline`, extended as data arrives).
3. Review: path traversal in every path parameter, Origin checks, cookie flags, CSP still
   `default-src 'self'` (no inline scripts or styles), no secrets in logs, file permissions
   (folders 0750, files 0640).
4. Run `/code-review` or a security review before the first production deploy.

## Development environment notes

- See `docs/devvm.md` and the README. Known devvm 0.1.0 issue: the base image loses `jq`;
  the workaround is in `docs/devvm.md`.
- The VM's network is an allowlist. If a download fails, the user must run
  `devvm network allow <host>` on the host (you cannot do it from inside the VM).
- Port 8080 is forwarded to the host's `localhost:8080`.

## Original spec

> Web page where you can upload multi-gigabyte files. No file download. When a user comes to the site, there is no login, but the site will give them a random temporary user ID. Can upload multiple files in the same session (e.g. select 10 large video files and drop them to the upload field), and they will all be stored in one directory (name: timestamp plus optionally user's name). Show live the file upload speed, progress %, and remaining time (one html progress element per file, plus totals). The user can see all files he uploaded, their sizes and md5 hashes (for self verification), and an Upload ID (same as the folder name, for the site owner to locate the files easily). A button to copy the upload id to clipboard (format "Upload ID: <id>").
>
> Frontpage mentions the app "Upload Only" and its github page (https://github.com/luontola/upload-only), and lists all the sub-pages. Configurable sub-pages with varying form fields for meta data: /me for a generic upload (form: "Your name" [1], "Comments" (optional); page title "Upload to Me"), /tdd for the TDD MOOC course (form: "Student number", "GitHub username" [1]; page title "Upload to TDD MOOC"). Use [1] in the folder name as the user's name. Sanitize all folder and file names (replace dangerous chars with underscore). If uploading same-named files, append " (1)", " (2)" etc. to filename to avoid overwriting. Save the form fields in meta.json (under "form" key) in the upload folder. Also save uploader IP, timestamp, user agent and similar information.
>
> Technology: Low memory use, minimal supply chain and security risks. Golang, Templ, htmx 4, minimal amount of vanilla JS (e.g. file upload, drag and drop). e2e browser tests using Chrome, Firefox and Safari. https://simplecss.org/ No npm deps, no JS build tools. Vendor JS/CSS deps. Cache headers for assets (immutable, using url prefixing, random string on startup); no cache for dynamic pages. Package as docker image. Reverse proxy will handle https. GitHub action for building the docker image (main branch) and publishing it to github's docker repo, automatic tag name: "yyyy-mm-dd.build". Start by setting up https://github.com/devvmhq/devvm for developing the app.
>
> Notify about completed file uploads by sending a message with Mailgun. One summary mail per day, which lists all upload file sets and their forms. Save in meta.json that notification email was completed. Show available disk space in email. Wait until all uploads have completed before sending the notification. If the user still has a session open, and uploads more, they will go into a new upload set. The user will see then multiple upload sets, each with their own upload id.
