# Upload Only

A web page where people can upload multi-gigabyte files. There is no download.

## Development

The app is developed in a [devvm](https://github.com/devvmhq/devvm) VM, with Claude Code running inside the VM.
For details, see [docs/devvm.md](docs/devvm.md). If devvm says "Setting up ... failed",
see the known `jq` issue there.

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
go run .                     # start the server at http://localhost:8080
go test ./...                # unit tests

./scripts/vendor.sh          # download the vendored JS/CSS again (after a version change)
```

## License

MIT, see [LICENSE](LICENSE).
