# Upload Only

A web page where people can upload multi-gigabyte files. There is no download.

## Development

To set up the development environment, see [docs/devvm.md](docs/devvm.md).

```sh
go generate ./...            # generate the templ code
go run .                     # start the server at http://localhost:8080
go test ./...                # unit tests

./scripts/vendor.sh          # download the vendored JS/CSS again (after a version change)
```

## License

MIT, see [LICENSE](LICENSE).
