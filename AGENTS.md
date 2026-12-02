# Agent instructions

## Tests come with every change

- Every change to code adds or updates tests in the same change, whenever the code can be tested at all. A bug fix comes with a test that fails without the fix; new or changed behavior comes with tests that pin it down.
- If the code can't run in a test as written (it needs hardware, the network or a platform SDK), move the logic that decides things into a function that can (plain inputs, injected dependencies) and test that.
- Tests never call real third-party services; use fakes and local test servers.
- Run the tests below, and the format check, before committing.

## Commands

- `make test`: backend Go tests.
- `make coverage`: backend coverage.
- `cd webapp && npm test`: web UI unit tests (vitest).
- `cd webapp && npm run test:e2e`: Playwright against the real Go backend.
- `make format-check`: gofmt and Prettier.
