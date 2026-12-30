# Upload Only: implementation plan

This file is the source of truth for the work. Update the "Status" section when you finish a step.
The original spec is at the end of this file. Where this plan and the spec differ, the plan wins,
because it contains later decisions.

## Status

- [x] Phase 0: Development environment (devvm, Go/templ skeleton, vendored htmx + Simple.css,
      WebDriver client, e2e smoke test in Chrome, Firefox and Safari)
- [x] Phase 1: Config, front page, upload pages, session
- [x] Phase 2: Packaging (Dockerfile, GitHub Action)
- [x] Phase 3: Upload backend (upload sets, chunked PUT, MD5, meta.json)
- [x] Phase 4: Upload UI (drag and drop, progress, resume, set list, copy ID)
- [x] Phase 4b: Upload page redesign (one card for each upload set)
- [x] Phase 5: Notification email (Mailgun)
- [x] Phase 6: Hardening and docs (reverse proxy notes, review)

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
| Limits | No per-set or per-IP size limits. A set can have at most `MAX_FILES_PER_SET` (1000) files, so that one request cannot use much CPU, memory or inodes, or make the email too large (security review, 2026-12-30). |
| Upload set | Each set has its own card on the upload page. Files that the user adds to a card go to its set while the set is **open**: during the upload and for 1 hour after the last activity. After that the set is **closed**, and the user adds a new card ("Upload another set of files"). The form of a started set cannot change. See "Set lifecycle" in Phase 3 and Phase 4b. (This changes the original spec, which said that later files go to a new set.) |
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
| `MAX_FILES_PER_SET` | `1000` | The maximum number of files in a set (cancelled files included) |
| `SET_OPEN_DURATION` | `1h` | How long a complete set accepts more files after the last activity |
| `INCOMPLETE_SET_TIMEOUT` | `6h` | A set with incomplete files closes after this much inactivity |
| `TRUSTED_PROXIES` | (empty) | Comma-separated CIDRs. Read `X-Forwarded-For` / `X-Forwarded-Proto` only from these. |
| `MAILGUN_API_BASE` | `https://api.eu.mailgun.net` | `https://api.mailgun.net` for the US region |
| `MAILGUN_DOMAIN`, `MAILGUN_API_KEY` | (empty) | If empty, notifications are disabled (log a warning at startup). Set these and `NOTIFY_FROM`, `NOTIFY_TO` all, or none. |
| `NOTIFY_FROM`, `NOTIFY_TO` | (empty) | Email addresses |
| `NOTIFY_MIN_INTERVAL` | `12h` | The shortest time from one email to the next (changed from `NOTIFY_TIME`, see Phase 5) |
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
3. `.github/workflows/docker.yml`: on push to `main`, and manually ("Run workflow" button; publishes only from `main`). Run `go vet` and the unit tests first
   (no e2e in CI for now). Build and push to `ghcr.io/luontola/upload-only` with tags
   `<yyyy-mm-dd>.<github.run_number>` (date in UTC) and `latest`. `permissions: contents: read,
   packages: write`. Lock the actions with
   `gh actions-lock` (see "GitHub Actions pinning" in Decisions).
4. Building the image locally needs the devvm `docker` layer. It is in `devcontainer.json`
   (see `docs/devvm.md`), so the user must run `devvm update`, which remakes the VM and loses
   non-home state such as the browsers: run `./scripts/setup-vm.sh` again afterwards.
5. README: how to run the image (volume, env vars, `TZ`).
6. (Added later.) `.github/workflows/vulncheck.yml`: every day, `govulncheck -mode=binary` on the
   binary of the published `latest` image (Go and the modules). It fails when the deployed image
   is vulnerable, and GitHub sends an email. Then run `docker.yml` by hand. (This replaced the
   weekly build of `docker.yml`.) The tests in `docker.yml` use `go-version: stable`,
   the same newest Go as `golang:1-trixie`. Not covered: the vendored htmx and Simple.css.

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
  `too many files` (400, more than `MAX_FILES_PER_SET`),
  `no session` (403), `not found` (404), `closed`, `offset` (with `"offset": N`), `busy` (409),
  `too large` (413), `no space` (507), `internal` (500), and `incomplete chunk` (400) when the
  request body was cut. The data before the cut is kept, so the client must ask the offset with GET.
- `PUT` to a complete file at `offset == size` returns the complete result; other offsets give 409.
- A zero-size file is complete when it is added.
- `POST .../files` compares the form exactly, so the client must send all fields (as at create).
- When a set closes with incomplete files (`CloseIdleSets`, every minute and at startup), their
  status becomes `incomplete`, but the partial data stays in `.partial/`. The app never deletes
  it; the notification email lists it (Phase 5).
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
     (Changed in Phase 4b: the button is "Start uploading", it is enabled also when the
     required fields are not filled, and added files never start at once.)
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
     "Your uploads" shows a cancelled file in grey as "Cancelled". The notification email lists
     the cancelled files with the other files (changed in Phase 5: the plan said only their number). A complete file cannot be cancelled (409). If a `PUT` of the file is in progress, the result
     is 409 `busy`; the client aborts its own request first.
2. UI for each file: name, size, `<progress>`, %, speed, remaining time. Plus one row for the
   totals. Speed = moving average over the last ~10 s. Update the DOM at most a few times a second.
3. (Replaced by Phase 4b.) "Your uploads": a list of the session's sets (newest first), each with the Upload ID, a
   "Copy upload ID" button (`navigator.clipboard.writeText("Upload ID: " + id)`), and the files
   with size, status and MD5. Render it on the server with templ (`GET /{path}/sets` fragment)
   and refresh it with htmx when a file completes (e.g. dispatch an event that htmx listens to).
   Show the command to check MD5 yourself: `md5sum FILE` (Linux), `md5 FILE` (macOS),
   `certutil -hashfile FILE MD5` (Windows).
4. (Replaced by Phase 4b.) While the set accepts files (see "Set lifecycle" in Phase 3), the "add files" button and the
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
  `webdriver.Session.Screenshot` (e.g. in a temporary test) and look at them.
- Simple.css sets `display` on buttons, so `app.css` has `[hidden] { display: none !important }`.
  The e2e `pageContent` checks that no element with the hidden attribute is shown.
- Simple.css scrolls smoothly (also when the user asks for reduced motion), so `app.css` turns
  it off, and upload.js does not scroll smoothly either. With smooth scrolling, the drivers clicked before the scroll ended ("element click
  intercepted" in Chrome, "element not interactable" in safaridriver), and the e2e `click`
  helper had to scroll with JavaScript and try again.

## Phase 4b: Upload page redesign

The design was made as a static prototype, `docs/prototypes/upload-page.html`. The implementation
replaced it, and the prototype was deleted. To see it: `git show 646b900:docs/prototypes/upload-page.html`.
The page must look like the prototype, at desktop width and at phone width (400px).

### What changes for the user

- Each upload set is a card that is independent of the other cards. There is no separate
  "current upload" form and "Your uploads" list anymore. The cards are in time order: oldest at
  the top. Under the cards, the button "Upload another set of files" adds a new card.
- A card has a heading ("Upload set N", N = the position on the page) and a badge:
  - **New**: the form is editable, files can be added and removed, and the "Start uploading"
    button is shown.
  - **Uploading**: a file of the set is uploading, waiting or retrying.
  - **Complete**: all files that are not cancelled are complete.
  - **Incomplete**: the other cases: the set closed with incomplete files, a file failed, or
    after a page reload, files that must be added again.
- After the set is made ("Start uploading"), the card shows: the upload ID with "Copy upload ID",
  the form values as text (`<dl>`, empty values are not shown), the file cards, a total row, and
  while the set is not closed, a small drop zone "Add more files to this set:".
  The MD5 help text ("To check the MD5…", smaller font) is in each card that has a complete file,
  at the end of the card, below the drop zone.
- Many sets can be open at the same time, each in its own card. Files that are added to a card
  go to that card's set. The "New upload" button is removed.
- Added files are shown right above the drop zone (newest last), with the status "Ready",
  under the heading "Draft" (shown only when there are "Ready" files). They never start at
  once: they wait until the user clicks "Start uploading". This is also true for files that
  are added while the set is being made, and for a file that is added again after a page
  reload (after "Start uploading", the server finds the earlier upload of the file, and the
  upload continues in the earlier file card).
- "Start uploading" is between the "Ready" files and the drop zone, at the right. It is shown
  only when there are "Ready" files. It is disabled only while a request is in progress: when
  a required field is empty, the browser's form validation focuses the field and tells the
  user to fill it. After files are added, the button gets the focus. The card's error messages
  are right above the button.
- A drop zone has an "Add files" button (centered, as wide as its text) in place of the
  browser's own file input. The button is a `<label class="button">` (Simple.css), and the file
  input in it is transparent and covers it: a click on the button is a click on the input, so
  no JavaScript is needed, and the e2e tests select files with the same element as the user.
- "Upload another set of files" is as wide as its text, and centered.
- Password managers (1Password, LastPass, Bitwarden) do not offer to fill in the form fields
  (`data-1p-ignore`, `data-lpignore="true"`, `data-bwignore`).
- Each file is a card (`<li>`) with two rows:
  - Row 1: the file name (only it can wrap) and, at the right, the progress bar (10rem) and the
    percent. When the name wraps, the progress stays at the first line. A complete file shows the
    text "Complete" in place of the progress bar. A file that is not in a set yet ("Ready") has
    no progress bar.
  - Row 2: the status at the left, with a link-style button after it: "Remove" (before the
    upload) or "Cancel" (during the upload). At the right: "speed, time left" in one cell
    (e.g. "38.4 MB/s, 40 s left"), and the size in the last column ("2.5 / 4.0 GB" during the
    upload, "4.0 GB" when complete). A complete file shows the MD5 at the left of row 2.
  - A complete file has a green border and a very light green background (also a dark mode
    color). A cancelled file is grey with the name struck through, and it stays in the list
    (now it is removed from the upload list and shown only in "Your uploads").
  - On wide screens, row 2 of all the file cards and the total row of a set use the same columns
    (CSS subgrid): status | speed and time left | size. The MD5 uses the first two columns.
    On narrow screens (40rem or less) there are no columns: the items wrap, the progress bar uses
    the full width, and the MD5 has its own line.
- The total row ("Total: N files") has the same two rows as a file card. It does not count
  cancelled files.
- One font size for the text in the cards. Bold only for the set headings and the file names.

### Implementation

1. **htmltest**: do not show the content of `<template>` elements (add `template` to the hidden
   tags). Unit test.
2. **Format helpers** in Go and JS (the same output, as with `formatBytes`):
   `formatBytesOf(loaded, size)` → "2.5 / 4.0 GB" (both in the unit of the size), and the
   "speed, time left" text. Go unit tests. (There is no JS test runner; the e2e tests cover the JS.)
3. **Who renders what.** The server renders all saved state. JS renders only what the server
   cannot know: the state of this browser tab, and the values that change many times a second.

   | Kind | Fields | Rendered by |
   |---|---|---|
   | Saved state | saved file name, size, Complete, MD5, Cancelled, Incomplete (closed set), the complete and cancelled styles, badge for a set that this tab does not upload, upload ID, form values, "Total: N files", the MD5 help, drop zone shown or not | server (templ) |
   | State of this tab (changes at events) | Ready, Waiting, Uploading, "Connection problem. Trying again…", Cancelling…, error messages, Cancel/Remove buttons, badge "Uploading", the card's message line | JS, as an overlay on the server's markup |
   | High frequency (4 times a second) | progress bar, percent, "38.4 MB/s, 40 s left", "2.5 / 4.0 GB", and the same in the total row | JS |

   The server cannot know the middle row: it sees only "not complete, set open", and it cannot
   tell if this tab uploads the file, has it in its queue, or does not have the `File` (after a
   reload, or in another tab). "Connection problem" is shown when the server cannot be reached.
   So for a file that is not complete in an open set, the server renders "Add this file again to
   continue the upload." (correct after a reload and in other tabs), and JS replaces it for the
   files that this tab has. In a closed set, the server renders "Incomplete".
4. **Server** (`web/pages.templ`, `web/upload_page.go`):
   - templ components: `setCard(setView)`, `newSetCard(...)`, `fileCard(fileView)`. The page shows
     a card for each set of the session on the page (oldest first), and a new card (see "Decided"). The view model calculates the badge, status texts, sizes and percents, so that
     templ has no logic.
   - `GET /{page}/sets/{uploadId}` returns one set card (the session must own the set; else 404).
     `GET /{page}/new-set?number=N` returns a new card (with the form values of the newest set). Remove `GET /{page}/sets`, the `yourUploads` component and `fileStatusText`.
   - Elements that JS owns have `hx-morph-skip`, so that a refresh does not reset them to the
     server's older values: the progress bar and percent, the rate, the loaded size, and the live
     status. When the saved state changes, the server renders a different element, not the
     skipped one: "Complete" in row 1 in place of the progress, and the final status ("Cancelled",
     "Incomplete") in its own element. So the skip never keeps an old value.
   - A `<template id="file-card-template">` holds an empty `fileCard`. JS clones it only for the
     "Ready" files, which the server does not know yet, and sets their name and size.
   - The form fields are inside their labels (`<label>Your name <input …></label>`), so that many
     cards on the page need no unique ids.
   - Each card that is not closed has its state for upload.js in a `data-set` attribute (JSON):
     upload ID, chunk size, form values, `closesInMs`, and the files (id, name, size,
     lastModified, offset, status). The page-level `upload-state` script keeps only the page path
     and the two durations.
5. **Refresh with htmx.** JS asks for a card refresh only when the saved state changes: set made,
   files added, file complete, file cancelled, set closed.
   - `htmx.ajax("GET", "/{page}/sets/{uploadId}", {target: card, swap: "outerMorph"})`. htmx 4.0.2
     has morph built in (`innerMorph`, `outerMorph`, `hx-morph-skip`). Morph keeps the DOM nodes
     that stay the same, so buttons and focus survive a refresh (the old outerHTML swap of "Your
     uploads" made the e2e tests retry clicks). Check morph and `hx-morph-skip` in all three
     browsers early.
   - After each swap, JS applies its overlay again in the swap event handler (check the event
     name, e.g. `htmx:after:swap`), so that the server's default text does not show. JS finds the
     files with `li[data-file-id]`.
   - Merge refreshes: at most 1 for each card each second, so that many small files do not cause
     a refresh for each file.
   - If a refresh fails (no network), try again at the next event or with backoff. Until then the
     overlay shows the last state of this tab.
   - Measure the size of a card with many files (500 files ≈ 300 kB of HTML). If it is too much,
     return only the changed file card and the card header (`hx-swap-oob`, also in htmx 4.0.2).
   - "Upload another set of files" also uses htmx: it adds the `new-set` card before the button,
     and upload.js starts the card in the swap event handler.
6. **upload.js**: one controller for each card, and one shared uploader.
   - Keep the transfer code as it is (chunks, retries, stall timeout, offsets, cancel with
     `DELETE`): move it, do not rewrite it. The limit of 2 parallel files is for the whole page.
   - The card controller has: its entries, its set (`uploadId`, `chunkSize`, `form`, `closesAt`,
     `closed`), its message line, its drop zone and file input, its Upload button, and its
     refresh requests. It renders only the overlay and the high-frequency values of its own card.
   - When a card's set closes (the timer), hide its drop zone and ask for a refresh. If the server
     says 409 `closed` when files are added, show in that card: "This upload set is closed. To
     upload these files, use “Upload another set of files”."
   - `beforeunload` and the render timer are for the whole page.
7. **CSS**: move the prototype's styles to `web/static/app.css`. Scope them to the upload page
   (e.g. `.upload-set`), so that the front page does not change. The page width becomes
   50rem as in the prototype.
8. **Tests**:
   - `web/upload_page_test.go`: the page with no sets, with a closed set, with an open set (no new
     card, the `data-set` JSON), and with complete, cancelled and incomplete files; the
     `sets/{uploadId}` card (also 404 for another session's set) and the `new-set` card;
     404 for an unknown page.
   - E2E: change all tests in `e2e/upload_test.go` to the new markup. Use selectors in the card,
     e.g. `.upload-set:nth-of-type(2) input[type=file]`. Replace `TestNewUpload` with
     `TestUploadAnotherSet`: upload in card 1, add card 2 and upload there, then add one more file
     to card 1 while it is open. Keep the tests for drag and drop, errors, cancel, resume after
     reload and the drop zone that is hidden when the set closes.
   - E2E: after an upload completes, reload the page and check that the page content is the same
     as before the reload (the server's render and the client's overlay agree).
   - E2E: a refresh does not reset the progress of a file that is still uploading in the same
     card (`hx-morph-skip`), and a click on Cancel works during refreshes.
   - Take screenshots at 1200px and 400px, in light and dark mode, and compare them with the
     prototype. Ask the user to run the Safari e2e tests on the host.
9. **Docs**: update the "Upload set" row in Decisions (each card has its own set; a changed form
   does not start a new set, because the form of a started set cannot change), Phase 4 item 3–4
   (replaced by this phase), and this Status line.

Commits: (1) htmltest `<template>`, (2) format helpers, (3) the redesign (server, JS, CSS and the
changed tests together, so that each commit passes the tests), (4) the new e2e test,
(5) docs, and (6) delete the prototype when the user accepts the result.

### Done

Notes for later phases:
- Code: `web/upload_page.go` (view models, `GET /{page}/sets/{uploadId}`, `GET /{page}/new-set`),
  `web/pages.templ` (`setCard`, `fileCard`, `totalRow`, `newSetCard`, `readyFileCard`),
  `web/static/upload.js` (`Card` for each card, the shared uploader).
- upload.js does not use `htmx.ajax`: it fetches the HTML itself (so that it can see errors and
  try again) and calls `htmx.swap({target, swap: "outerMorph", text})`.
- upload.js writes only to elements that have `hx-morph-skip`. Each of them has an id, and morph
  matches an element with an id only to the same id. So the server makes morph replace such an
  element by rendering a different element, or a different id: e.g. the badge's id contains its
  text (`badge-<uploadId>-complete`).
- A refresh comes at most 1 s after the event. Until then, a complete file shows "Complete" with a
  full progress bar, and gets its green style and MD5 from the server after the refresh.
- A card with 500 files that are not complete is about 480 kB of HTML (mostly the file cards and
  the `data-set` JSON), and it is fetched at most once a second. Decided: no change. The use case
  is big files (few refreshes), and nginx has gzip. With `MAX_FILES_PER_SET` (1000, added in
  Phase 6) a card can be about 1 MB. The decision is the same.
- The "Ready" files of a card are in `<ul class="files pending">`, in a wrapper that upload.js
  owns (`id="pending-<uploadId>"`, `hx-morph-skip`). Each "Ready" file card has its own id, so that
  morph does not change it into the card of another file. After "Start uploading", the file card
  stays in that list until a refresh brings the server's card of the file.
- Screenshots: a temporary e2e test saved the page's HTML (with the asset paths changed to
  `file://` paths of `web/static/`), and `chrome --headless --screenshot --window-size=W,H`
  rendered it at 1200px and 400px, and with `--force-dark-mode`.

### Decided

- htmx: the server renders the saved state, and htmx refreshes the cards with a morph swap.
  JS renders only the state of the tab and the high-frequency values (see item 3).
- Cards at page load: all sets of the session on this page, and a new card at the bottom only
  when no set accepts files (no sets, or all closed).
- A new card has the form values of the newest set (as before), so that the same person does
  not type their name again.
- Page width: 50rem, as in the prototype (before: 70rem).
- Many sets: no change now. Later, closed sets could be collapsed.


## Phase 5: Notification email

**Changed after the first version:** the email is not sent at a time of day (`NOTIFY_TIME`), but
when a set is closed and at least `NOTIFY_MIN_INTERVAL` (default 12 h) has gone since the
last email. The spec says "one summary mail per day"; the user chose 12 h. With a time of day,
the email came the next morning; now the first email after a quiet time comes soon.

**Changed also:** the email does not wait until no set is active. With new uploads all the time,
or an abandoned upload (active for 6 h), the email could wait for a long time or forever. Each set
closes on its own, and the email has only closed sets, so the spec's reason to wait (a set that
can still change) does not apply. The email tells the number of active sets, which are in a later email.

1. Only **closed** sets go into the email (see "Set lifecycle" in Phase 3). A set that is
   `uploading` or `open` is **active**.
2. Scheduler goroutine, checks every minute (inject the clock for tests):
   send when all of these are true:
   - the last email was `NOTIFY_MIN_INTERVAL` ago or more (`.upload-only/state.json` → `lastSentAt`),
   - there is at least one closed set without `notification.sentAt`.
   It also checks at startup.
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
   `lastSentAt` in state.json. On failure: log, and try again at the next check
   (back off, e.g. at most once per 15 min).
6. Tests with a fake Mailgun (`httptest.Server`) and a fake clock: waits for the interval, does not wait for
   active (uploading or open) sets, failed send is retried, sent sets are not repeated.

### Done

Notes for later phases:
- Code: `internal/notify` (`Notifier` with the schedule, `Mailgun`, the email text in `summary.go`),
  `internal/store/notify.go` (`Unnotified`, `MarkNotified`, `DiskUsage`, `FreeBytes`, the app state),
  `internal/bytesize` (the same sizes as the upload page). `main.go` starts it if `MAILGUN_DOMAIN` is set.
- `config.Secret` hides the API key in `%v` output.
- The sizes on disk come from the folders on disk, not from meta.json, so they include meta.json
  and the `.partial` state files. The incomplete data is listed for all sets on disk, also the
  sets of earlier emails, until the owner deletes it.
- A set whose folder the owner deleted is not in the email, and it is not counted as active.
  (The store still has it in memory until a restart.)
- After a send, the sent time is saved in each meta.json and in state.json. If saving fails, the
  error is logged, and the time is kept in memory, so the email is not sent again before the
  interval. Sets that were not marked can be in the next email again.
- The first email after the deployment of Phase 5 has all the closed sets on disk, because none of
  them has `notification.sentAt`.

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
3. **Done** (security review, 2026-12-30). Review: path traversal in every path parameter, Origin checks, cookie flags, CSP still
   `default-src 'self'` (no inline scripts or styles), no secrets in logs, file permissions
   (folders 0750, files 0640). All were OK. The review found ways for one anonymous request to
   use much work, and fixed them: `names.Set.Add` was quadratic for same-named files (28 000 files
   in one 1 MB request took about a minute of CPU); a set can have at most `MAX_FILES_PER_SET`
   files; a file name from the client can be at most 1024 bytes; the email shows at most 100 files
   of each set and stops after 1 MB of text (else Mailgun refuses it and no email is sent).
   Not fixed (low risk): a client can send 1 byte a minute and keep a connection open for a long
   time. Decided: the nginx example has no `Strict-Transport-Security` header.
4. **Done** (step 3). Run `/code-review` or a security review before the first production deploy.

## Development environment notes

- See `docs/devvm.md` and the README.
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
