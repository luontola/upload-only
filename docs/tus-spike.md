# Spike: the tus protocol

Date: 2026-12-31. Recommendation: keep the custom protocol ("Not tus" in `CLAUDE.md`).

The spike is on the branch `spike/tus`, together with this document. It is not merged.

## What the spike did

The spike changed the file endpoints to tus 1.0 core + the termination extension. It used no
new Go modules. Most of the code is in `web/tus.go`.

- `PATCH` replaces `PUT`. It needs the `Tus-Resumable: 1.0.0` and
  `Content-Type: application/offset+octet-stream` headers, and gives `204` with `Upload-Offset`.
- `HEAD` replaces `GET`. It gives `Upload-Offset` and `Upload-Length`. A cancelled file gives
  `410`, and an unknown file gives `404`.
- `OPTIONS` gives the discovery headers. `DELETE` is the termination extension.
- The JSON API still makes the sets, so the tus "creation" extension is not used.
- `Upload-MD5` is an addition to tus. The error bodies are still JSON with our error codes.
- The store did not change. The change was about 260 lines added and 110 lines removed.

`go vet` and `go test ./...` passed, and the e2e tests passed in Chrome and Firefox.
The Safari e2e tests and `scripts/test-deploy.sh` (nginx) were not run.

## Findings

1. **The switch is cheap, because the custom protocol is already like tus.** The resume
   logic, the store and the edge cases stay the same. Only the HTTP surface changes.
2. **Usual tus clients cannot use it.** A test with `curl` as the client showed this:
   - The CSRF check (`web/csrf.go`) refuses each `PATCH`, `DELETE` and `OPTIONS` without an
     `Origin` header (403). Non-browser tus clients do not send `Origin`.
   - A client also needs the session cookie, and an upload URL from our JSON API. A usual
     tus client does not know these.
   - Interop with other clients thus needs more work: a token for each upload or set instead
     of the cookie, a CSRF exemption for the requests with the token, and probably the
     creation extension. That is a security design task, not a protocol task.
3. **`HEAD` has no response body, so errors have less detail.** Only `PATCH` can give the JSON
   errors such as "busy" and "closed". The client makes the `HEAD` error messages from the
   status code.
4. **`PATCH` is less safe than `PUT` behind some corporate proxies and WAFs.** The tests cannot
   show this. For this reason, `tus-js-client` has an `X-HTTP-Method-Override` option.
5. **No real third-party client was tested.** The VM had no `venv` or `pip`, and PyPI was not
   on the allowlist. With `curl` as the client, `OPTIONS`, `HEAD` and `PATCH` (with `Origin`)
   worked, and the MD5 was correct.

## The benefits of tus, and if they apply to us

### The benefits of tus in general

1. **Clients that we do not write or maintain:** tus-js-client, Uppy, tuspy, and clients for
   Java, .NET, iOS and Android. This is the largest benefit. Finding 2 shows that we do not get
   it without upload tokens and a CSRF exemption.
2. **A spec that other people have examined.** Many people have found its edge cases. But we
   have found and tested our own edge cases: interrupted chunks, busy files, stalled clients,
   and a state file that is ahead of the data.
3. **Server software that we do not write.** tusd has S3, GCS and Azure storage, hooks and
   locking. We cannot use it without new modules, and we must then add sets, sessions and MD5
   again with hooks.
4. **Extensions that are ready to use:**
   - *Checksum*: the server checks a hash for each request. This is useful, but we already
     calculate the MD5 of the whole file.
   - *Concatenation*: parallel uploads of parts of one file. We upload 2 files in parallel,
     not 2 parts of one file.
   - *Expiration*: we already have `IncompleteSetTimeout`.
   - *Deferred length*: for streams of unknown size. Browser files always have a known size.
5. **Documentation without cost.** A developer who knows tus understands the API immediately.
   Our API is documented only in the code.
6. **Proxy and CDN support.** Some hosts and CDNs (for example Cloudflare Stream and Vimeo)
   accept tus directly. This does not apply to a self-hosted app.

### What tus does not give us

- **More speed or reliability.** The bytes on the network are almost the same. The two
  protocols both use one request for each chunk, and resume from the offset.
- **Less code in the browser.** Most of `upload.js` is UI and set logic. tus-js-client would
  replace only `putChunk` and the retry loop (about 100 lines), and it would add a vendored
  file of about 4000 lines.
- **Sets, the form, the session ownership or `MAX_FILES_PER_SET`.** tus does not have these.

## Recommendation

The only real benefit for us is interop with other clients (benefit 1), and we get it only
with a design for upload tokens. If the upload page in the browser is the only client, tus is
only a change of name, with small costs (`PATCH` behind proxies, less error detail from
`HEAD`).

Rejected options:

- **Merge the spike as it is.** It gives a standard name, but no interop.
- **Use tusd as a Go library.** It breaks the dependency rule and adds many modules, and we
  must add sets, sessions and MD5 again with hooks.
- **Use tus-js-client in the browser.** It has no unminified ES module build to vendor, and its
  resume system (fingerprints in localStorage) conflicts with the set logic in `upload.js`.

Examine tus again if the app must accept uploads from clients other than the upload page.
Then the `spike/tus` branch is a good start.
