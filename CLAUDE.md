# IANN – notes for contributors

IANN (I Am Not Nagios) is a Go monitoring system. See README.md for the layout.

## Keep the documentation up to date

The in-app documentation (**Documentation** in the sidebar, route `#/docs`) lives in
`internal/web/static/docs.js`. It describes how IANN *actually* behaves, using
hand-written SVG diagrams. It must evolve with the product:

- **Any change to user-visible behaviour updates the docs in the same change.** That
  includes config fields, defaults, builtins and their args, macros, run_on rules, the
  SOFT/HARD state logic, SSH and host-key handling, notification matching and roll-ups,
  roles and permissions, error kinds and hints, and CLI commands and flags.
- Update the matching **diagram** as well as the prose and tables. A stale diagram is worse
  than none.
- Bump `DOCS_UPDATED` at the top of `docs.js`.
- Keep `README.md`, the commented starter config in `internal/scaffold/files/` and
  `docs.js` consistent with each other.
- Examples in the docs must work. `internal/config/docs_example_test.go` checks the
  macro example; add a test when you add an example that could silently go wrong.
- New feature without a home in the docs? Add a section to the `sections` array.

Diagram helpers (`box`, `node`, `arrow`, `line`, `label`, `group`, `dot`) are at the top
of `docs.js` and use theme CSS variables (`.d-*` classes in `app.css`), so diagrams work in
light and dark mode. To preview without logging in, load `app.css` and `docs.js` into a
blank page and render `window.IANN_DOCS.sections`.

## Checks before finishing

```bash
gofmt -l . && go vet ./... && go test ./...
iann init /tmp/x && iann validate -c /tmp/x/iann.yaml   # starter config must stay valid
```

When you change a host builtin, a profile or SSH execution, also run the end-to-end lab
against real VMs: `make e2e` (or `IANN_E2E_HOSTS=ubuntu make e2e` for a quick pass). It
needs Vagrant; see `test/e2e/README.md`. Add a fault to `test/e2e/e2e_test.go` when you
add a check that can fail in a way the lab can reproduce.
