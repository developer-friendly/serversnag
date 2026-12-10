# Contributing

Thanks for looking. ServerSnag is a small project with one maintainer, so a little coordination
saves both of us time.

- **Bugs:** open an issue with what you did, what you expected and what happened. A fix is welcome
  as a pull request.
- **Features:** open an issue first. Not every idea fits, and it is better to find out before you
  write the code.
- **Security:** never in a public issue. See [SECURITY.md](SECURITY.md).

## Run it locally

You need Go, [bun](https://bun.sh) and [just](https://just.systems); `nix develop` provides all
three and the linters.

```sh
just deps    # Go modules and web dependencies
just check   # lint and test the Go code
bun run test # test the web code
```

Start the API with your own read-only Hetzner token, then the site. `bun start` talks to
`http://localhost:8080` unless `VITE_API_BASE_URL` says otherwise.
[`contrib/systemd/serversnag.env.example`](contrib/systemd/serversnag.env.example) lists every
setting.

```sh
HCLOUD_TOKEN=... SITE_URL=http://localhost:5173 API_BASE_URL=http://localhost:8080 \
  DATABASE_PATH=./serversnag.db ALTCHA_HMAC_KEY=$(openssl rand -hex 32) \
  TOKEN_HMAC_KEY=$(openssl rand -hex 32) go run . server
bun start
```

## Pull requests

- Keep a pull request to one change, with tests for what it changes.
- Run `just check` and `bun run typecheck && bun run lint && bun run test` before you push.
- Write commit messages as [Conventional Commits](https://www.conventionalcommits.org)
  (`fix: ...`, `feat: ...`): releases and the changelog are generated from them.
- A merge to `main` ships nothing by itself. serversnag.com and the release binaries change
  together when a release is cut, so only a `fix:` or `feat:` commit reaches production.
- Workflows on pull requests from forks wait for a maintainer's approval before they run.

## License

By contributing you agree that your contribution is licensed under the
[GNU Affero General Public License, version 3](LICENSE), the license of this project.
