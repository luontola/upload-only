# Upload Only

A web page where people can upload multi-gigabyte files. There is no download.

## Running

The Docker image is `ghcr.io/luontola/upload-only`. The tags are `latest` and `<yyyy-mm-dd>.<build number>`.
The app stores the uploads in `/data`, and reads the page config from `/data/config.json`.
Make a `config.json` from [config.example.json](config.example.json), and copy it to the volume
before you start the container:

```sh
docker create --name upload-only \
  -p 8080:8080 \
  -v upload-only-data:/data \
  -e TZ=Europe/Helsinki \
  ghcr.io/luontola/upload-only:latest
docker cp config.json upload-only:/data/config.json
docker start upload-only
```

The app runs as user 65532 (`nonroot`). A new named volume gets the correct owner automatically.
If you use a bind mount (`-v /srv/upload-only:/data`) instead, make the folder writable for that user:
`sudo chown 65532:65532 /srv/upload-only`.

Environment variables (with the defaults of the Docker image):

| Variable | Default | Meaning |
|---|---|---|
| `LISTEN_ADDR` | `:8080` | HTTP listen address |
| `DATA_DIR` | `/data` | Where the uploads are stored |
| `CONFIG_FILE` | `/data/config.json` | The page config |
| `MIN_FREE_BYTES` | `10000000000` (10 GB) | Refuse uploads when the free disk space would go below this |
| `CHUNK_SIZE` | `16777216` (16 MiB) | Upload chunk size. A reverse proxy must allow request bodies of this size. |
| `MAX_FILES_PER_SET` | `1000` | The maximum number of files in one upload set. It protects the server and the notification email from a set with very many files. |
| `SET_OPEN_DURATION` | `1h` | How long an upload set accepts more files after its last activity |
| `INCOMPLETE_SET_TIMEOUT` | `6h` | An upload set with incomplete files closes after this much inactivity |
| `TRUSTED_PROXIES` | (empty) | Comma-separated CIDRs or IP addresses of the reverse proxies, e.g. `172.17.0.1,10.0.0.0/8,fd00::/8`. The app reads `X-Forwarded-For` and `X-Forwarded-Proto` only from these. |
| `MAILGUN_API_BASE` | `https://api.eu.mailgun.net` | Mailgun API address. Use `https://api.mailgun.net` for a domain in the US region. |
| `MAILGUN_DOMAIN` | (empty) | Mailgun sending domain, e.g. `mg.example.com`. Set this, `MAILGUN_API_KEY`, `NOTIFY_FROM` and `NOTIFY_TO`, or none of them: then the app sends no email. |
| `MAILGUN_API_KEY` | (empty) | Mailgun API key |
| `NOTIFY_FROM` | (empty) | Sender of the notification email, e.g. `Upload Only <uploads@mg.example.com>` |
| `NOTIFY_TO` | (empty) | Recipient of the notification email. Separate many addresses with commas. |
| `NOTIFY_MIN_INTERVAL` | `12h` | The shortest time from one email to the next. An email lists the upload sets that closed since the last email. |
| `TZ` | UTC | Time zone for the upload IDs and the notification email, e.g. `Europe/Helsinki` |

The app does not use HTTPS itself. Put it behind a reverse proxy that handles HTTPS,
and set `TRUSTED_PROXIES` to the proxy's address. For example, if nginx runs on the Docker host and
connects to the published port, the app sees the address of the Docker bridge, which is usually
`172.17.0.1` (check it with `docker network inspect bridge`).

To build the image locally: `docker build --pull -t upload-only .`

### Page config

The page config is a JSON file (`CONFIG_FILE`). It defines the upload pages and their form fields.
For an example, see [config.example.json](config.example.json).
The app reads the file only when it starts. Restart the app after you change the file.
If the file has an error or an unknown key, the app does not start.

Each page is at `/<path>`. The home page at `/` shows links to the pages that are not unlisted.

The keys of a page:

| Key | Meaning |
|---|---|
| `path` | The address of the page: `/<path>`. Use only `a-z`, `0-9` and `-`. Each page must have a different path. `api` and `assets` are reserved. |
| `title` | The title of the page, and the text of its link on the home page. Required. |
| `fields` | The form fields that the user fills in for each upload set. Optional. |
| `unlisted` | `true`: the home page does not show the page, and the page asks search engines not to index it. Default `false`. |

An unlisted page is not access control. Anybody who knows the path can open the page and upload
files. Short paths are easy to guess. If you want a page that is difficult to find, give it a path
that is difficult to guess, e.g. `private-7f3k9q2x`. If all pages are unlisted, the home page shows no links.

The keys of a field:

| Key | Meaning |
|---|---|
| `name` | The key of the value in the `meta.json` file of the upload set. Use only `A-Z`, `a-z`, `0-9`, `_` and `-`. Each field of a page must have a different name. |
| `label` | The text that the user sees next to the field, and in the notification email. Required. |
| `type` | `text` (one line) or `textarea` (many lines). |
| `required` | `true`: the user must fill in the field. Default `false`: the label shows "(optional)". |
| `folderName` | `true`: the value is a part of the name of the upload set's folder, e.g. `2026-12-01_153012_John_Doe_jf7c`. Only one field of a page can have it. Default `false`. |

A value can have at most 1000 characters.

### Running behind nginx

[deploy/compose.yaml](deploy/compose.yaml) and [deploy/nginx.conf](deploy/nginx.conf) are an
example of the app behind nginx with docker compose. `./scripts/test-deploy.sh` tests them
(with plain HTTP, without the TLS lines). The important settings:

- `proxy_set_header Host $host` is required. The app checks that the `Origin` of each upload
  matches the `Host`, and by default nginx sends the upstream's name as the `Host`.
  If nginx is not on port 443 or 80, use `$http_host`, which has the port.
- `client_max_body_size` must be larger than `CHUNK_SIZE` (16 MiB), because each chunk is one request.
- `proxy_request_buffering off` sends each chunk to the app while it arrives, so the
  progress bar shows the real progress, and nginx needs no disk space for temporary files.
- `proxy_send_timeout` and `proxy_read_timeout`: a chunk can take minutes on a slow network.
- `X-Forwarded-For` and `X-Forwarded-Proto`, and `TRUSTED_PROXIES` set to nginx's address only.
  The example gives nginx a fixed address in its own network. Do not trust the whole subnet:
  it contains the Docker gateway, and a request through it could fake `X-Forwarded-For`.
- `resolver 127.0.0.11` and `proxy_pass` with a variable make nginx find the app's address
  with Docker's DNS on each request. Without them, nginx keeps the address from its start, and
  gives 502 after the app's container is made again with a new address, e.g. after an update.

The example also limits the size of the logs of both containers.

To copy the page config to the volume before the first start:

```sh
docker compose create
docker compose cp config.json upload-only:/data/config.json
docker compose up -d
```

## Development

The app is developed in a [devvm](https://github.com/devvmhq/devvm) VM, with Claude Code running inside the VM.
For details, see [docs/devvm.md](docs/devvm.md).

### Getting started

On the macOS host, in the project folder:

```sh
brew install devvmhq/tap/devvm      # once: install devvm (and Lima)
devvm --agents claude               # once: create the VM with Go and Claude Code; then type 'exit'
devvm agent login claude            # once: log Claude Code in; all devvm VMs share this login
devvm network allow packages.mozilla.org github.com '*.githubusercontent.com' storage.googleapis.com
```

`devvm agent login claude` shows a URL. Open it in a browser and paste the code back.
To use the Claude settings and login of your host instead, run `devvm agent import claude`.

Then open a shell in the VM, install the e2e test browsers, and start Claude:

```sh
devvm                               # open a shell in the VM, in the same folder
./scripts/setup-vm.sh               # once: install Chrome, Firefox and their drivers
claude
```

After this, `devvm` and `claude` are all you need. The VM sees only the project folder,
and its network is limited to an allowlist. Logins and tokens stay on the host; the VM has only placeholders.

### Commands

```sh
cp config.example.json config.json   # once: the page config (upload pages and their form fields)
go generate ./...            # generate the templ code
go run .                     # start the server at http://localhost:8080 (data in ./tmp/data)
./scripts/dev-server.sh      # the same, but restart the server and reload the page when a file changes
go test ./...                # unit tests

./scripts/vendor.sh          # download the vendored JS/CSS again (after a version change)
./scripts/test-deploy.sh     # test deploy/compose.yaml and deploy/nginx.conf (needs Docker and port 80)
```

## License

MIT, see [LICENSE](LICENSE).
