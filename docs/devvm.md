# Development environment (devvm)

The app is developed in a [devvm](https://github.com/devvmhq/devvm) VM (Ubuntu on Lima).
The project folder is mounted in the VM at the same path as on the host.

devvm keeps the network rules outside the repo, so a new VM needs the steps below once.

## Create the VM

On the macOS host, in the project folder:

```sh
devvm --agents claude
```

This gives a VM with the Go toolchain (from `go.mod`), Docker (devvm's `docker` layer, from the
`docker-in-docker` feature in `.devcontainer/devcontainer.json`) and port 8080 forwarded to the
host's `localhost:8080`.

When `devcontainer.json` changes, devvm makes the VM again with `devvm update`. That keeps the
home folder and the project folder, but loses everything else, such as the e2e browsers: run
`./scripts/setup-vm.sh` again afterwards.

### Known issue: devvm 0.1.0 removes jq

If devvm says "Setting up devvm-upload-only-... failed" and its log shows
`sync.sh: jq: command not found`, the base image build removed `jq` (its package cleanup
autoremoves it). Install it in the VM through Lima, and then devvm works again:

```sh
devvm limactl list   # the VM's name, e.g. devvm-upload-only-308f451a5a1d7a
devvm limactl shell --workdir / <vm-name> -- bash -c 'sudo apt-get update -qq && sudo apt-get install -y jq && sudo apt-mark manual jq'
```

## Allow the browser download hosts

New VMs use the `allowlist` network tier. On the host, allow the hosts that
`scripts/setup-vm.sh` downloads from:

```sh
devvm network allow packages.mozilla.org github.com '*.githubusercontent.com' storage.googleapis.com
devvm network allow gcr.io   # the distroless base image of the Dockerfile
```

The `docker` layer has its own allowlist for Docker Hub and ghcr.io.

If a download fails, see what the proxy blocked with `devvm network log --blocked`.

## Install the e2e test browsers

In the VM:

```sh
./scripts/setup-vm.sh
```

This installs Firefox (Mozilla's apt repo), geckodriver, Chrome for Testing and chromedriver,
at pinned versions with checked SHA-256 sums. You can run it again; it skips what is installed.
To upgrade a browser, change its version and checksums in the script.

## Safari (on the host)

Safari runs only on macOS, so the Safari e2e tests run on the host, not in the VM.
Do this once:

1. Run `sudo safaridriver --enable`.
2. In Safari, open Settings → Advanced, and select "Show features for web developers".
3. In the Develop menu, select "Allow Remote Automation".

Safari allows only one WebDriver session at a time, so the Safari tests run serially.
