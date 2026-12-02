# Contributing

Thanks for looking. ServerSnag is a small project with one maintainer, so a little coordination
saves both of us time.

- **Bugs:** open an issue with what you did, what you expected and what happened. A fix is welcome
  as a pull request.
- **Features:** open an issue first. Not every idea fits, and it is better to find out before you
  write the code.
- **Security:** never in a public issue. See [SECURITY.md](SECURITY.md).

## Pull requests

- Keep a pull request to one change, with tests for what it changes.
- Run `just check` and `bun run typecheck && bun run lint && bun run test` before you push.
- Write commit messages as [Conventional Commits](https://www.conventionalcommits.org)
  (`fix: ...`, `feat: ...`): releases and the changelog are generated from them.
- Workflows on pull requests from forks wait for a maintainer's approval before they run.

## License

By contributing you agree that your contribution is licensed under the
[GNU Affero General Public License, version 3](LICENSE), the license of this project.
